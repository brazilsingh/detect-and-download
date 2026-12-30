package engine

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Variant struct {
	URL       string `json:"url"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Bandwidth int64  `json:"bandwidth"`
	audio     string
}

type piece struct {
	url      string
	from, n  int64 // byte range; n = 0 means all
	key      string
	iv       []byte
	initPart bool
}

var attrRE = regexp.MustCompile(`([A-Z0-9-]+)=("[^"]*"|[^,]*)`)

func attrs(s string) map[string]string {
	out := map[string]string{}
	for _, m := range attrRE.FindAllStringSubmatch(s, -1) {
		out[m[1]] = strings.Trim(m[2], `"`)
	}
	return out
}

func resolve(base *url.URL, ref string) string {
	u, err := base.Parse(ref)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return u.String()
}

// parseMaster lists the qualities of a master playlist and its audio tracks.
func parseMaster(text string, base *url.URL) (vs []Variant, audio map[string]string) {
	audio = map[string]string{}
	var cur *Variant
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if a, ok := strings.CutPrefix(l, "#EXT-X-MEDIA:"); ok {
			m := attrs(a)
			if m["TYPE"] == "AUDIO" && m["URI"] != "" && (audio[m["GROUP-ID"]] == "" || m["DEFAULT"] == "YES") {
				audio[m["GROUP-ID"]] = resolve(base, m["URI"])
			}
		} else if a, ok := strings.CutPrefix(l, "#EXT-X-STREAM-INF:"); ok {
			m := attrs(a)
			cur = &Variant{audio: m["AUDIO"]}
			cur.Bandwidth, _ = strconv.ParseInt(m["BANDWIDTH"], 10, 64)
			w, h, _ := strings.Cut(m["RESOLUTION"], "x")
			cur.Width, _ = strconv.Atoi(w)
			cur.Height, _ = strconv.Atoi(h)
		} else if l != "" && l[0] != '#' && cur != nil {
			cur.URL = resolve(base, l)
			vs = append(vs, *cur)
			cur = nil
		}
	}
	return vs, audio
}

// pick returns the best variant, or the best one not above height.
func pick(vs []Variant, height int) Variant {
	better := func(a, b Variant) bool {
		if a.Height != b.Height {
			return a.Height > b.Height
		}
		return a.Bandwidth > b.Bandwidth
	}
	var best, low Variant
	for i, v := range vs {
		if i == 0 || better(low, v) {
			low = v
		}
		if (height == 0 || v.Height <= height) && (best.URL == "" || better(v, best)) {
			best = v
		}
	}
	if best.URL == "" {
		return low
	}
	return best
}

func parseMedia(text string, base *url.URL) ([]piece, error) {
	if !strings.Contains(text, "#EXT-X-ENDLIST") && !strings.Contains(text, "PLAYLIST-TYPE:VOD") {
		return nil, permanent{errors.New("this is a live stream. It can be downloaded when the broadcast is over")}
	}
	var out []piece
	var key string
	var iv []byte
	var seq, rFrom, rLen, next int64
	rng := func(s string) (n, from int64) {
		a, b, ok := strings.Cut(s, "@")
		n, _ = strconv.ParseInt(a, 10, 64)
		if from = next; ok {
			from, _ = strconv.ParseInt(b, 10, 64)
		}
		return n, from
	}
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if a, ok := strings.CutPrefix(l, "#EXT-X-MEDIA-SEQUENCE:"); ok {
			seq, _ = strconv.ParseInt(a, 10, 64)
		} else if a, ok := strings.CutPrefix(l, "#EXT-X-KEY:"); ok {
			m := attrs(a)
			key, iv = "", nil
			switch m["METHOD"] {
			case "NONE":
			case "AES-128":
				if f := m["KEYFORMAT"]; f != "" && f != "identity" {
					return nil, permanent{ErrDRM}
				}
				key = resolve(base, m["URI"])
				if key == "" {
					return nil, permanent{ErrDRM}
				}
				if h := strings.TrimPrefix(strings.ToLower(m["IV"]), "0x"); h != "" {
					b, err := hex.DecodeString(h)
					if err != nil || len(b) != 16 {
						return nil, permanent{errors.New("the playlist holds a broken key")}
					}
					iv = b
				}
			default: // SAMPLE-AES is used by FairPlay and Widevine
				return nil, permanent{ErrDRM}
			}
		} else if a, ok := strings.CutPrefix(l, "#EXT-X-BYTERANGE:"); ok {
			rLen, rFrom = rng(a)
			next = rFrom + rLen
		} else if a, ok := strings.CutPrefix(l, "#EXT-X-MAP:"); ok {
			m := attrs(a)
			p := piece{url: resolve(base, m["URI"]), key: key, iv: iv, initPart: true}
			if m["BYTERANGE"] != "" {
				p.n, p.from = rng(m["BYTERANGE"])
			}
			out = append(out, p)
		} else if l != "" && l[0] != '#' {
			p := piece{url: resolve(base, l), from: rFrom, n: rLen, key: key, iv: iv}
			if key != "" && iv == nil {
				p.iv = make([]byte, 16)
				binary.BigEndian.PutUint64(p.iv[8:], uint64(seq))
			}
			if p.url == "" {
				return nil, permanent{errors.New("the playlist holds an address that can't be used")}
			}
			out = append(out, p)
			seq++
			rLen, rFrom = 0, 0
		}
	}
	if len(out) == 0 {
		return nil, permanent{errors.New("the playlist is empty")}
	}
	return out, nil
}

// get reads a small resource (a playlist, a key or a piece) with retries.
func (m *Manager) get(ctx context.Context, d *Download, p piece, max int64, count func(int) error) ([]byte, *url.URL, error) {
	var last error
	for try := 0; try <= m.retries(); try++ {
		b, u, err := func() ([]byte, *url.URL, error) {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			dog := time.AfterFunc(stall, cancel)
			defer dog.Stop()
			req, err := http.NewRequestWithContext(ctx, "GET", p.url, nil)
			if err != nil {
				return nil, nil, permanent{err}
			}
			m.setHeaders(req, d)
			if p.n > 0 {
				req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", p.from, p.from+p.n-1))
			}
			r, err := m.client().Do(req)
			if err != nil {
				return nil, nil, err
			}
			defer r.Body.Close()
			if r.StatusCode >= 300 {
				return nil, nil, statusError(r)
			}
			var out bytes.Buffer
			buf := make([]byte, 64<<10)
			for {
				n, err := r.Body.Read(buf)
				out.Write(buf[:n])
				if int64(out.Len()) > max {
					return nil, nil, permanent{errors.New("the server sent too much data")}
				}
				if n > 0 && count != nil {
					dog.Stop()
					if e := count(n); e != nil {
						return nil, nil, e
					}
				}
				dog.Reset(stall)
				if err == io.EOF {
					break
				}
				if err != nil {
					return nil, nil, err
				}
			}
			b := out.Bytes()
			if p.n > 0 && r.StatusCode == 200 { // the server ignored the range
				if int64(len(b)) < p.from+p.n {
					return nil, nil, io.ErrUnexpectedEOF
				}
				b = b[p.from : p.from+p.n]
			}
			return b, r.Request.URL, nil
		}()
		if err == nil {
			return b, u, nil
		}
		last = err
		var perm permanent
		if errors.As(err, &perm) || ctx.Err() != nil {
			break
		}
		pause(ctx, try)
	}
	return nil, nil, last
}

// Variants lists the qualities of a stream for the quality menu.
func (m *Manager) Variants(ctx context.Context, d *Download) ([]Variant, error) {
	b, u, err := m.get(ctx, d, piece{url: d.URL}, 8<<20, nil)
	if err != nil {
		return nil, err
	}
	vs, _ := parseMaster(string(b), u)
	return vs, nil
}

func (j *fileJob) runHLS(ctx context.Context) error {
	d, m := j.d, j.m
	b, u, err := m.get(ctx, d, piece{url: d.URL}, 8<<20, nil)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(bytes.TrimPrefix(bytes.TrimSpace(b), []byte("\xef\xbb\xbf")), []byte("#EXTM3U")) {
		return permanent{ErrChanged}
	}
	tracks := []string{}
	texts := map[string]string{}
	bases := map[string]*url.URL{}
	if vs, audio := parseMaster(string(b), u); len(vs) > 0 {
		v := pick(vs, d.Height)
		tracks = append(tracks, v.URL)
		if a := audio[v.audio]; a != "" {
			if d.AudioOnly {
				tracks = nil
			}
			tracks = append(tracks, a)
		}
		m.mu.Lock()
		if v.Height > 0 {
			d.Note = fmt.Sprintf("%dp", v.Height)
		}
		m.mu.Unlock()
	} else {
		tracks, texts[d.URL], bases[d.URL] = []string{d.URL}, string(b), u
	}
	_, ffmpeg, _ := m.Tools()
	if ffmpeg == "" && (len(tracks) > 1 || d.AudioOnly) {
		return permanent{errors.New("sound and picture are separate in this video. Open Settings, install the video tools, then resume")}
	}
	type work struct {
		piece
		path string
	}
	var all []work
	m.mu.Lock()
	if !d.Named && filepath.Ext(d.Name) != ".mp4" {
		d.Name = CleanName(strings.TrimSuffix(NameFrom(http.Header{}, u), filepath.Ext(u.Path))) + ".mp4"
	}
	if d.Part == "" {
		err = m.place(d)
	}
	dir := d.Part + ".pieces"
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return permanent{err}
	}
	joined := make([][]string, len(tracks))
	fmp4 := false
	for t, tu := range tracks {
		if texts[tu] == "" {
			b, u, err := m.get(ctx, d, piece{url: tu}, 32<<20, nil)
			if err != nil {
				return err
			}
			texts[tu], bases[tu] = string(b), u
		}
		ps, err := parseMedia(texts[tu], bases[tu])
		if err != nil {
			return err
		}
		for i, p := range ps {
			fmp4 = fmp4 || p.initPart
			w := work{p, filepath.Join(dir, fmt.Sprintf("%d-%06d", t, i))}
			joined[t] = append(joined[t], w.path)
			all = append(all, w)
		}
	}

	var mu sync.Mutex
	var next, done int
	var have int64
	keys := map[string][]byte{}
	var keyMu sync.Mutex
	todo := all[:0:0]
	for _, w := range all {
		if st, err := os.Stat(w.path); err == nil {
			done++
			have += st.Size()
		} else {
			todo = append(todo, w)
		}
	}
	j.bytes.Store(have)
	report := func() {
		m.mu.Lock()
		if done > 0 {
			d.Size = have / int64(done) * int64(len(all))
		}
		d.Resumable = true
		m.mu.Unlock()
	}
	report()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	count := func(n int) error {
		j.bytes.Add(int64(n))
		if e := j.limit.Wait(ctx, n); e != nil {
			return e
		}
		return m.limit.Wait(ctx, n)
	}
	fetch := func(w work) error {
		b, _, err := m.get(ctx, d, w.piece, 512<<20, count)
		if err != nil {
			return err
		}
		if w.key != "" {
			keyMu.Lock()
			k := keys[w.key]
			if k == nil {
				k, _, err = m.get(ctx, d, piece{url: w.key}, 1024, nil)
				keys[w.key] = k
			}
			keyMu.Unlock()
			if err != nil {
				return err
			}
			if b, err = decrypt(b, k, w.iv); err != nil {
				return permanent{err}
			}
		}
		if err := os.WriteFile(w.path+".tmp", b, 0o644); err != nil {
			return permanent{err}
		}
		if err := os.Rename(w.path+".tmp", w.path); err != nil {
			return permanent{err}
		}
		mu.Lock()
		done++
		have += int64(len(b))
		report()
		mu.Unlock()
		return nil
	}
	var wg sync.WaitGroup
	var first error
	workers := min(max(1, d.Connections), 32, max(1, len(todo)))
	j.mu.Lock()
	j.active = workers
	j.mu.Unlock()
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				mu.Lock()
				i := next
				next++
				mu.Unlock()
				if i >= len(todo) {
					break
				}
				if err := fetch(todo[i]); err != nil {
					mu.Lock()
					if first == nil {
						first = err
					}
					mu.Unlock()
					cancel()
				}
			}
			j.mu.Lock()
			j.active--
			j.mu.Unlock()
		}()
	}
	wg.Wait()
	if first != nil {
		return first
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	m.setStatus(d, Processing)
	ext := ".ts"
	if fmp4 {
		ext = ".mp4"
	}
	files := make([]string, len(tracks))
	for t := range tracks {
		files[t] = filepath.Join(dir, fmt.Sprintf("track%d%s", t, ext))
		if err := join(files[t], joined[t]); err != nil {
			return permanent{err}
		}
	}
	out := files[0]
	if ffmpeg != "" {
		want := ".mp4"
		if d.AudioOnly {
			want = ".m4a"
		}
		made := filepath.Join(dir, "out"+want)
		args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
		for _, f := range files {
			args = append(args, "-i", f)
		}
		if d.AudioOnly {
			args = append(args, "-vn")
		} else {
			args = append(args, "-map", "0")
			if len(files) > 1 {
				args = append(args, "-map", "1:a")
			}
			args = append(args, "-dn", "-ignore_unknown")
		}
		args = append(args, "-c", "copy", "-movflags", "+faststart", made)
		cmd := exec.CommandContext(ctx, ffmpeg, args...)
		quiet(cmd)
		if msg, err := cmd.CombinedOutput(); err == nil {
			out, ext = made, want
		} else if len(files) > 1 || d.AudioOnly {
			return permanent{fmt.Errorf("could not join sound and picture: %s", lastLine(msg))}
		}
	}
	st, err := os.Stat(out)
	if err != nil {
		return permanent{err}
	}
	if err := os.Rename(out, d.Part); err != nil {
		return permanent{err}
	}
	m.mu.Lock()
	d.Name = strings.TrimSuffix(d.Name, filepath.Ext(d.Name)) + ext
	d.Size = st.Size()
	m.mu.Unlock()
	j.bytes.Store(st.Size())
	os.RemoveAll(dir)
	return nil
}

func lastLine(b []byte) string {
	l := strings.Split(strings.TrimSpace(string(b)), "\n")
	return strings.TrimSpace(l[len(l)-1])
}

func decrypt(b, key, iv []byte) ([]byte, error) {
	c, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("the server sent a broken key. You may need to be signed in")
	}
	if len(b) == 0 || len(b)%16 != 0 {
		return nil, errors.New("a piece of the video is damaged")
	}
	cipher.NewCBCDecrypter(c, iv).CryptBlocks(b, b)
	pad := int(b[len(b)-1])
	if pad == 0 || pad > 16 {
		return nil, errors.New("a piece of the video could not be decoded")
	}
	return b[:len(b)-pad], nil
}

func join(out string, parts []string) error {
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	for _, p := range parts {
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, in)
		in.Close()
		if err != nil {
			return err
		}
	}
	return f.Close()
}
