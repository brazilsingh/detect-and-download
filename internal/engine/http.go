package engine

import (
	"compress/gzip"
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	bufSize  = 128 << 10
	minSplit = 1 << 20 // a range is only split while both halves stay useful
	stall    = 30 * time.Second
)

// permanent marks an error that trying again will not fix.
type permanent struct{ error }

func (p permanent) Unwrap() error { return p.error }

// busyServer means that the server refuses more connections.
var busyServer = errors.New("the server is limiting connections")

// fileJob downloads one file with dynamic segmentation: every connection takes
// a range, and one that runs out of work takes half of the largest range left.
type fileJob struct {
	m      *Manager
	d      *Download
	f      *os.File
	limit  *Limiter
	mu     sync.Mutex // guards segs, active and soft
	segs   []*Segment // the live ranges; d.Segments is the last safe copy
	active int        // connections still working
	soft   error      // why an extra connection was given up
	bytes  atomic.Int64
}

func (j *fileJob) request(ctx context.Context, from, to int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", j.d.URL, nil)
	if err != nil {
		return nil, permanent{err}
	}
	j.m.setHeaders(req, j.d)
	if to > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to-1))
	} else {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", from))
	}
	return j.m.client().Do(req)
}

// refusal is an HTTP status that says no, unlike a disk or content problem.
type refusal struct{ error }

func refuse(format string, a ...any) error { return permanent{refusal{fmt.Errorf(format, a...)}} }

func statusError(r *http.Response) error {
	switch r.StatusCode {
	case 429, 503:
		return busyServer
	case 401, 407:
		return refuse("the server asks for a user name and password (HTTP %d)", r.StatusCode)
	case 403:
		return refuse("the server refused access (HTTP 403). The link may have expired, or it needs you to be signed in")
	case 404, 410:
		return refuse("the file is not there any more (HTTP %d)", r.StatusCode)
	}
	if r.StatusCode >= 400 && r.StatusCode < 500 && r.StatusCode != 408 {
		return refuse("the server answered %s", r.Status)
	}
	return fmt.Errorf("the server answered %s", r.Status)
}

// contentRange reads "bytes 0-99/1234". The total is -1 when it is unknown.
func contentRange(s string) (start, total int64, ok bool) {
	s, found := strings.CutPrefix(s, "bytes ")
	rng, tot, ok2 := strings.Cut(s, "/")
	a, _, ok3 := strings.Cut(rng, "-")
	if !found || !ok2 || !ok3 {
		return 0, 0, false
	}
	start, err := strconv.ParseInt(a, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	total, err = strconv.ParseInt(tot, 10, 64)
	if err != nil {
		total = -1
	}
	return start, total, true
}

func (j *fileJob) run(ctx context.Context) error {
	d, m := j.d, j.m
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var first *http.Response
	fresh := len(d.Segments) == 0 || d.Part == "" || !exists(d.Part) || !d.Resumable
	if fresh {
		// The first request asks for the whole file as a range. Its answer says
		// if the server can resume, and its body is already the first connection.
		var err error
		for try := 0; ; try++ {
			first, err = j.request(ctx, 0, 0)
			if err == nil && first.StatusCode == 416 { // an empty file has no range
				first.Body.Close()
				req, _ := http.NewRequestWithContext(ctx, "GET", d.URL, nil)
				m.setHeaders(req, d)
				first, err = m.client().Do(req)
			}
			if err == nil && first.StatusCode >= 300 {
				err = statusError(first)
				first.Body.Close()
			}
			if err == nil {
				break
			}
			var p permanent
			if errors.As(err, &p) || try >= m.retries() || ctx.Err() != nil {
				return err
			}
			if !pause(ctx, try) {
				return ctx.Err()
			}
		}
		if err := j.prepare(first); err != nil {
			first.Body.Close()
			return err
		}
	}
	f, err := os.OpenFile(d.Part, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		if first != nil {
			first.Body.Close()
		}
		return permanent{err}
	}
	j.f = f
	defer f.Close()
	if fresh && d.Size > 0 {
		makeSparse(f)
		if err := f.Truncate(d.Size); err != nil {
			first.Body.Close()
			return permanent{fmt.Errorf("can't make room for the file: %w", err)}
		}
	}

	target := 1
	if d.Resumable && d.Size > 0 {
		target = max(1, min(d.Connections, 32))
	}
	j.mu.Lock()
	j.segs = nil
	for _, s := range d.Segments {
		c := *s
		c.busy = false
		j.segs = append(j.segs, &c)
	}
	j.active = target
	j.mu.Unlock()
	// The open response starts at byte 0, so its worker must own that range
	// before any other worker looks for one.
	var firstSeg *Segment
	if first != nil {
		firstSeg = j.take()
		if firstSeg == nil {
			first.Body.Close()
			first = nil
		}
	}
	notes := make(chan error, target)
	go func() { notes <- j.worker(ctx, first, firstSeg) }()
	for i := 1; i < target; i++ {
		go func() { notes <- j.worker(ctx, nil, nil) }()
	}

	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	var last error
	for left := target; left > 0; {
		select {
		case <-tick.C:
			j.checkpoint()
		case err := <-notes:
			left--
			if err != nil && ctx.Err() == nil {
				last = err
				var p permanent
				if errors.As(err, &p) {
					cancel()
				}
			}
		}
	}
	j.checkpoint()
	if j.complete() {
		if err := f.Sync(); err != nil {
			return permanent{err}
		}
		return f.Close()
	}
	if last != nil {
		return last
	}
	if j.soft != nil {
		return j.soft
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.New("the connection closed before the file was complete")
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// pause waits a little longer after each failure.
func pause(ctx context.Context, try int) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(min(time.Duration(1<<max(0, min(try, 5)))*500*time.Millisecond, 15*time.Second)):
		return true
	}
}

// prepare learns name, size and abilities from the first response.
func (j *fileJob) prepare(r *http.Response) error {
	d, m := j.d, j.m
	size, resumable := r.ContentLength, false
	if r.StatusCode == http.StatusPartialContent {
		start, total, ok := contentRange(r.Header.Get("Content-Range"))
		if !ok || start != 0 {
			return errors.New("the server sent a range nobody asked for")
		}
		size, resumable = total, total > 0
	}
	if r.Header.Get("Content-Encoding") == "gzip" {
		z, err := gzip.NewReader(r.Body)
		if err != nil {
			return err
		}
		r.Body = struct {
			io.Reader
			io.Closer
		}{z, r.Body}
		size, resumable = -1, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d.Size, d.Resumable, d.Done, d.Verified = size, resumable, 0, false
	d.ETag, d.Modified = r.Header.Get("ETag"), r.Header.Get("Last-Modified")
	d.Segments = []*Segment{{End: size}}
	if !d.Named {
		d.Name = NameFrom(r.Header, r.Request.URL)
	}
	return m.place(d)
}

func (j *fileJob) complete() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, s := range j.segs {
		if s.End < 0 || s.Pos < s.End {
			return false
		}
	}
	return true
}

// take gives a worker a range to fetch, or nil when all ranges are handled.
func (j *fileJob) take() *Segment {
	j.mu.Lock()
	defer j.mu.Unlock()
	var big *Segment
	for _, s := range j.segs {
		if !s.busy && (s.End < 0 || s.Pos < s.End) {
			s.busy = true
			return s
		}
		if s.busy && s.End > 0 && (big == nil || s.End-s.Pos > big.End-big.Pos) {
			big = s
		}
	}
	if big == nil || !j.d.Resumable || big.End-big.Pos < 2*minSplit {
		return nil
	}
	// The owner of big checks End under this lock before each write, and never
	// writes more than bufSize past Pos, so the new half is untouched.
	mid := big.Pos + (big.End-big.Pos)/2
	s := &Segment{Start: mid, Pos: mid, End: big.End, busy: true}
	big.End = mid
	for i, x := range j.segs {
		if x == big {
			j.segs = append(j.segs[:i+1], append([]*Segment{s}, j.segs[i+1:]...)...)
			break
		}
	}
	return s
}

// leave ends one connection while others go on. An untouched range goes back to
// the connection before it: that one may still be reading past the split, which
// matters for links that work only once.
func (j *fileJob) leave(s *Segment, why error) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.active < 2 {
		return false
	}
	j.active--
	j.soft = why
	for i, x := range j.segs {
		if x == s && i > 0 && s.Pos == s.Start {
			if p := j.segs[i-1]; p.busy && p.End == s.Start && p.Pos < p.End {
				p.End = s.End
				j.segs = append(j.segs[:i], j.segs[i+1:]...)
			}
			break
		}
	}
	return true
}

func (j *fileJob) worker(ctx context.Context, r *http.Response, s *Segment) error {
	try := 0
	for ctx.Err() == nil {
		if s == nil {
			s = j.take()
		}
		if s == nil {
			j.mu.Lock()
			j.active--
			j.mu.Unlock()
			return nil
		}
		j.mu.Lock()
		before := s.Pos
		j.mu.Unlock()
		err := j.fetch(ctx, s, r)
		r = nil
		j.mu.Lock()
		s.busy = false
		moved := s.Pos > before
		if err != nil && !j.d.Resumable && s.Pos > 0 {
			// This server can't continue: the next try starts at zero.
			j.bytes.Add(-s.Pos)
			s.Pos = 0
		}
		j.mu.Unlock()
		var p permanent
		refused := errors.Is(err, busyServer) || (errors.As(err, &p) && errors.As(err, new(refusal)))
		if refused && !moved && j.leave(s, err) {
			return nil // go on with the connections that the server accepts
		}
		s = nil
		if err == nil || moved {
			try = 0
		}
		if err == nil {
			continue
		}
		if errors.As(err, &p) || ctx.Err() != nil {
			return err
		}
		if try++; try > j.m.retries() {
			return err
		}
		pause(ctx, try-1)
	}
	return ctx.Err()
}

func (j *fileJob) fetch(ctx context.Context, s *Segment, r *http.Response) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if r == nil {
		// If the server stalls, cancel the request; the caller tries again.
		dog := time.AfterFunc(stall, cancel)
		j.mu.Lock()
		from, to := s.Pos, s.End
		j.mu.Unlock()
		var err error
		r, err = j.request(ctx, from, to)
		dog.Stop()
		if err != nil {
			return err
		}
		defer r.Body.Close()
		if r.StatusCode >= 300 {
			return statusError(r)
		}
		if j.d.Resumable {
			start, total, ok := contentRange(r.Header.Get("Content-Range"))
			if r.StatusCode != http.StatusPartialContent || !ok || start != from || total != j.d.Size {
				return permanent{ErrChanged}
			}
			if e := r.Header.Get("ETag"); j.d.ETag != "" && e != "" && e != j.d.ETag && !strings.HasPrefix(e, "W/") && !strings.HasPrefix(j.d.ETag, "W/") {
				return permanent{ErrChanged}
			}
		}
	} else {
		defer r.Body.Close()
	}
	body := r.Body
	dog := time.AfterFunc(stall, func() { cancel(); body.Close() })
	defer dog.Stop()
	buf := make([]byte, bufSize)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			j.mu.Lock()
			at, room := s.Pos, int64(n)
			if s.End >= 0 {
				room = min(room, s.End-s.Pos)
			}
			j.mu.Unlock()
			if _, werr := j.f.WriteAt(buf[:room], at); werr != nil {
				return permanent{fmt.Errorf("can't write to the disk: %w", werr)}
			}
			j.mu.Lock()
			s.Pos += room
			done := s.End >= 0 && s.Pos >= s.End
			j.mu.Unlock()
			j.bytes.Add(room)
			if done {
				return nil
			}
			dog.Stop() // waiting for the speed limit is not a stall
			if e := j.limit.Wait(ctx, n); e != nil {
				return e
			}
			if e := j.m.limit.Wait(ctx, n); e != nil {
				return e
			}
			dog.Reset(stall)
		}
		if err == io.EOF {
			j.mu.Lock()
			defer j.mu.Unlock()
			if s.End < 0 { // now the size is known
				s.End = s.Pos
				j.m.mu.Lock()
				j.d.Size = s.Pos
				j.m.mu.Unlock()
				return nil
			}
			if s.Pos >= s.End {
				return nil
			}
			return io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
	}
}

// checkpoint makes the bytes safe on disk before their positions are saved, so
// a power cut never leaves a hole behind a position that says "done".
func (j *fileJob) checkpoint() {
	segs := j.snapshot()
	if j.f.Sync() == nil {
		j.m.saveSegments(j.d, segs)
	}
}

func (j *fileJob) snapshot() []*Segment {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]*Segment, len(j.segs))
	for i, s := range j.segs {
		c := *s
		out[i] = &c
	}
	return out
}

// verify compares a file with "sha256:abc..." or a bare digest.
func verify(path, want string) error {
	want = strings.ToLower(strings.TrimSpace(want))
	if _, v, ok := strings.Cut(want, ":"); ok {
		want = strings.TrimSpace(v)
	}
	var h hash.Hash
	switch len(want) {
	case 32:
		h = md5.New()
	case 40:
		h = sha1.New()
	case 64:
		h = sha256.New()
	case 128:
		h = sha512.New()
	default:
		return errors.New("the checksum must be MD5, SHA-1, SHA-256 or SHA-512")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("the checksum does not match: the file is damaged or was changed. Expected %s, got %s", want, got)
	}
	return nil
}
