package engine

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type running struct {
	job    *fileJob
	cancel context.CancelFunc
	done   chan struct{}
	last   int64
	speed  float64
	why    string // status after a stop that somebody asked for
}

type Manager struct {
	mu    sync.Mutex // lock order: fileJob.mu, then Manager.mu
	file  string
	set   Settings
	list  []*Download
	runs  map[string]*running
	limit Limiter
	http  *http.Client
	dirty bool
	live  map[string][]*Segment
	hist  []int64 // total speed, twice a second

	wasBusy bool
	PowerAt time.Time // when the computer will sleep or shut down

	Tools    func() (ytdlp, ffmpeg, deno string)
	OnFinish func(Download)
	Power    func(kind string)
}

type state struct {
	Settings  Settings    `json:"settings"`
	Downloads []*Download `json:"downloads"`
}

func New(file, dir string) (*Manager, error) {
	m := &Manager{file: file, set: DefaultSettings(dir), runs: map[string]*running{}, live: map[string][]*Segment{},
		Tools: func() (string, string, string) { return "", "", "" }, OnFinish: func(Download) {}, Power: func(string) {}}
	b, err := os.ReadFile(file)
	if err == nil {
		st := state{Settings: m.set}
		if err := json.Unmarshal(b, &st); err != nil {
			// Keep the damaged file for repair and start clean.
			os.Rename(file, file+".damaged")
		} else {
			m.set, m.list = st.Settings, st.Downloads
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	for _, d := range m.list {
		if d.Status == Running || d.Status == Processing {
			d.Status = Queued
		}
	}
	m.apply()
	return m, nil
}

func (m *Manager) Settings() Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.set
	s.Queues = slices.Clone(s.Queues)
	return s
}

func (m *Manager) SetSettings(s Settings) error {
	if !filepath.IsAbs(s.Dir) {
		return errors.New("the download folder must be a full path")
	}
	if s.Proxy != "" && s.Proxy != "none" {
		u, err := url.Parse(s.Proxy)
		if err != nil || u.Host == "" || !slices.Contains([]string{"http", "https", "socks5"}, u.Scheme) {
			return errors.New("the proxy must look like http://host:port or socks5://host:port")
		}
	}
	if len(s.Queues) == 0 {
		return errors.New("keep at least one queue")
	}
	names := map[string]bool{}
	for i, q := range s.Queues {
		q.Name = strings.TrimSpace(q.Name)
		if q.Name == "" || names[q.Name] {
			return errors.New("each queue needs its own name")
		}
		names[q.Name] = true
		if q.Scheduled {
			_, e1 := time.Parse("15:04", q.Start)
			_, e2 := time.Parse("15:04", q.Stop)
			if e1 != nil || e2 != nil {
				return errors.New("schedule times must look like 23:00")
			}
		}
		q.MaxConcurrent = max(1, min(q.MaxConcurrent, 50))
		s.Queues[i] = q
	}
	s.Connections = max(1, min(s.Connections, 32))
	s.Retries = max(0, min(s.Retries, 100))
	s.QuotaHours = max(1, s.QuotaHours)
	s.SpeedLimit, s.QuotaMB = max(0, s.SpeedLimit), max(0, s.QuotaMB)
	m.mu.Lock()
	defer m.mu.Unlock()
	s.Unlocked = m.set.Unlocked // only Unlock changes this
	if s.WhenDone == "" {
		m.PowerAt = time.Time{}
	}
	m.set = s
	for _, d := range m.list {
		if !names[d.Queue] {
			d.Queue = s.Queues[0].Name
		}
	}
	m.apply()
	return m.save()
}

func (m *Manager) Unlock() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.set.Unlocked = true
	return m.save()
}

// apply puts the settings to work. The caller holds the lock.
func (m *Manager) apply() {
	m.limit.SetRate(m.set.SpeedLimit)
	m.limit.SetQuota(m.set.QuotaMB<<20, time.Duration(m.set.QuotaHours)*time.Hour)
	proxy := http.ProxyFromEnvironment
	if m.set.Proxy == "none" {
		proxy = nil
	} else if u, err := url.Parse(m.set.Proxy); err == nil && m.set.Proxy != "" {
		proxy = http.ProxyURL(u)
	}
	// HTTP/1.1 only: over HTTP/2 all ranges would share one connection, and
	// many connections are where the speed comes from.
	p := new(http.Protocols)
	p.SetHTTP1(true)
	m.http = &http.Client{Transport: &http.Transport{Proxy: proxy, Protocols: p,
		DialContext:         (&net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout: 20 * time.Second, ResponseHeaderTimeout: 60 * time.Second,
		MaxIdleConnsPerHost: 32, IdleConnTimeout: 60 * time.Second,
		DisableCompression: true, ReadBufferSize: bufSize, ForceAttemptHTTP2: false}}
}

func (m *Manager) client() *http.Client { m.mu.Lock(); defer m.mu.Unlock(); return m.http }
func (m *Manager) retries() int         { m.mu.Lock(); defer m.mu.Unlock(); return m.set.Retries }

func (m *Manager) siteLimit(d *Download) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, b := d.SpeedLimit, m.set.SpeedLimit
	if a == 0 || (b > 0 && b < a) {
		return b
	}
	return a
}

func (m *Manager) setHeaders(r *http.Request, d *Download) {
	m.mu.Lock()
	r.Header.Set("User-Agent", m.set.UserAgent)
	m.mu.Unlock()
	r.Header.Set("Accept", "*/*")
	r.Header.Set("Accept-Encoding", "identity")
	if strings.HasPrefix(d.PageURL, "http") {
		r.Header.Set("Referer", d.PageURL)
	}
	src, _ := url.Parse(d.URL)
	for k, v := range d.Headers {
		// Sign-in details go only to the host they were meant for: a playlist
		// can point to pieces on other hosts.
		if k = http.CanonicalHeaderKey(k); (k == "Authorization" || k == "Cookie") && (src == nil || src.Host != r.URL.Host) {
			continue
		}
		r.Header.Set(k, v)
	}
	if r.Header.Get("Cookie") == "" {
		now := float64(time.Now().Unix())
		for _, c := range d.Cookies {
			host, dom := r.URL.Hostname(), strings.TrimPrefix(c.Domain, ".")
			if (host == dom || (!c.HostOnly && strings.HasSuffix(host, "."+dom))) && (!c.Secure || r.URL.Scheme == "https") &&
				pathMatch(r.URL.Path, c.Path) && (c.Expires == 0 || c.Expires > now) {
				r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
			}
		}
	}
}

func pathMatch(p, c string) bool {
	return c == "" || c == "/" || p == c || strings.HasPrefix(p, strings.TrimSuffix(c, "/")+"/")
}

// Draft turns a request into a download without adding it.
func (m *Manager) Draft(q Request) (*Download, error) {
	q.URL = strings.TrimSpace(q.URL)
	u, err := url.Parse(q.URL)
	if err != nil || u.Host == "" || !slices.Contains([]string{"http", "https", "ftp"}, u.Scheme) {
		return nil, errors.New("enter an address that starts with http://, https:// or ftp://")
	}
	if q.Kind == "" {
		switch strings.ToLower(filepath.Ext(u.Path)) {
		case ".m3u8":
			q.Kind = KindHLS
		case ".mpd":
			q.Kind = KindSite
		default:
			q.Kind = KindFile
		}
	}
	if !slices.Contains([]string{KindFile, KindHLS, KindSite}, q.Kind) {
		return nil, errors.New("unknown kind of download")
	}
	if q.Dir != "" && !filepath.IsAbs(q.Dir) {
		return nil, errors.New("the folder must be a full path")
	}
	s := m.Settings()
	d := &Download{ID: newID(), URL: q.URL, Kind: q.Kind, Dir: q.Dir, AutoDir: q.Dir == "", PageURL: q.PageURL, Cookies: q.Cookies,
		Headers: map[string]string{}, Status: Queued, Size: -1, Connections: cmp.Or(q.Connections, s.Connections), SpeedLimit: max(0, q.SpeedLimit),
		Checksum: strings.TrimSpace(q.Checksum), Queue: cmp.Or(q.Queue, s.Queues[0].Name), Height: q.Height, AudioOnly: q.AudioOnly,
		Subtitles: q.Subtitles, Created: time.Now()}
	if !slices.ContainsFunc(s.Queues, func(x Queue) bool { return x.Name == d.Queue }) {
		return nil, fmt.Errorf("there is no queue named %q", d.Queue)
	}
	for k, v := range q.Headers {
		if k = strings.TrimSpace(k); k != "" && !strings.ContainsAny(k+v, "\r\n") && !slices.Contains([]string{"host", "range", "content-length"}, strings.ToLower(k)) {
			d.Headers[k] = v
		}
	}
	if q.User != "" {
		if u.Scheme == "ftp" {
			u.User = url.UserPassword(q.User, q.Password)
			d.URL = u.String()
		} else {
			d.Headers["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(q.User+":"+q.Password))
		}
	}
	if q.Name != "" {
		d.Name, d.Named = CleanName(q.Name), true
	} else {
		d.Name = NameFrom(http.Header{}, u)
	}
	if q.Paused {
		d.Status = Paused
	}
	if d.Checksum != "" {
		v := d.Checksum
		if _, x, ok := strings.Cut(v, ":"); ok {
			v = x
		}
		if _, err := hex.DecodeString(strings.TrimSpace(v)); err != nil || !slices.Contains([]int{32, 40, 64, 128}, len(strings.TrimSpace(v))) {
			return nil, errors.New("the checksum must be MD5, SHA-1, SHA-256 or SHA-512")
		}
	}
	d.Category = Category(d.Name)
	if d.Kind != KindFile {
		d.Category = "Video"
		if d.AudioOnly {
			d.Category = "Music"
		}
	}
	return d, nil
}

var ErrDuplicate = errors.New("this address is already in your list")

func (m *Manager) Add(q Request) (string, error) {
	d, err := m.Draft(q)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.set.Unlocked {
		return "", ErrLocked
	}
	for _, x := range m.list {
		if !q.AllowDup && x.URL == d.URL && x.Height == d.Height && x.AudioOnly == d.AudioOnly && (x.Status != Completed || exists(x.Path)) {
			return x.ID, ErrDuplicate
		}
		d.Order = max(d.Order, x.Order+1)
	}
	m.list = append(m.list, d)
	m.schedule()
	return d.ID, m.save()
}

func newID() string { b := make([]byte, 8); rand.Read(b); return hex.EncodeToString(b) }

// place fixes the folder and the partial file. The caller holds the lock.
func (m *Manager) place(d *Download) error {
	d.Category = Category(d.Name)
	if d.Kind != KindFile && d.Category == "Other" {
		d.Category = "Video"
	}
	if d.AutoDir {
		d.Dir = m.set.Dir
		if m.set.ByCategory {
			d.Dir = filepath.Join(d.Dir, d.Category)
		}
	}
	if err := os.MkdirAll(d.Dir, 0o755); err != nil {
		return permanent{fmt.Errorf("can't use the download folder: %w", err)}
	}
	if d.Part != "" {
		os.Remove(d.Part)
	}
	d.Part = filepath.Join(d.Dir, d.Name+"."+d.ID[:6]+".dndpart")
	m.dirty = true
	return nil
}

func (m *Manager) saveSegments(d *Download, s []*Segment) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(s) > 0 {
		d.Segments, m.dirty = s, true
	}
}

func (m *Manager) setStatus(d *Download, s string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d.Status, m.dirty = s, true
}

// open says if a queue may start downloads now.
func (q Queue) open(now time.Time) bool {
	if !q.Scheduled {
		return true
	}
	hm := now.Format("15:04")
	day := now.Weekday()
	in := hm >= q.Start && hm < q.Stop
	if q.Start >= q.Stop { // over midnight: the early part belongs to yesterday
		in = hm >= q.Start || hm < q.Stop
		if hm < q.Stop {
			day = (day + 6) % 7
		}
	}
	return in && (len(q.Days) == 0 || slices.Contains(q.Days, int(day)))
}

// schedule starts what may start. The caller holds the lock.
func (m *Manager) schedule() {
	now := time.Now()
	for _, q := range m.set.Queues {
		n := 0
		var wait []*Download
		open := q.open(now)
		for _, d := range m.list {
			if d.Queue != q.Name {
				continue
			}
			r := m.runs[d.ID]
			switch {
			case r != nil && !open && !d.Force && r.why == "":
				r.why = Queued
				r.cancel()
			case r != nil:
				n++
			case d.Status == Queued && (open || d.Force):
				wait = append(wait, d)
			}
		}
		slices.SortFunc(wait, func(a, b *Download) int { return cmp.Compare(a.Order, b.Order) })
		for _, d := range wait {
			if n >= q.MaxConcurrent && !d.Force {
				continue
			}
			m.start(d)
			n++
		}
	}
}

func (m *Manager) start(d *Download) {
	ctx, cancel := context.WithCancel(context.Background())
	j := &fileJob{m: m, d: d, limit: &Limiter{}}
	j.limit.SetRate(d.SpeedLimit)
	for _, s := range d.Segments {
		j.bytes.Add(s.Pos - s.Start)
	}
	if !d.Resumable {
		j.bytes.Store(0)
	}
	r := &running{job: j, cancel: cancel, done: make(chan struct{}), last: j.bytes.Load()}
	m.runs[d.ID] = r
	d.Status, d.Error, m.dirty = Running, "", true
	ftp := strings.HasPrefix(d.URL, "ftp:")
	go func() {
		defer cancel()
		var err error
		switch {
		case d.Kind == KindHLS:
			err = j.runHLS(ctx)
		case d.Kind == KindSite:
			err = j.runSite(ctx)
		case ftp:
			for try := 0; ; try++ {
				err = j.runFTP(ctx)
				var p permanent
				if err == nil || errors.As(err, &p) || ctx.Err() != nil || try >= m.retries() {
					break
				}
				pause(ctx, try)
			}
		default:
			err = j.run(ctx)
		}
		if err == nil {
			err = m.finish(d)
		}
		m.mu.Lock()
		delete(m.runs, d.ID)
		delete(m.live, d.ID)
		d.Speed, d.Active, d.ETA = 0, 0, -1
		m.dirty = true
		switch {
		case err == nil:
			d.Status, d.Finished, d.Done, d.Force = Completed, time.Now(), d.Size, false
			d.Segments, d.Headers, d.Cookies = nil, nil, nil // sign-in details are not kept
		case r.why != "":
			d.Status = r.why
		default:
			d.Status, d.Error = Failed, friendly(err)
		}
		m.save()
		c := *d
		stopped := r.why != ""
		m.schedule()
		m.mu.Unlock()
		close(r.done)
		if !stopped {
			m.OnFinish(c)
		}
	}()
}

func friendly(err error) string {
	var dns *net.DNSError
	var op *net.OpError
	switch {
	case errors.As(err, &dns):
		return "can't find the server " + dns.Name + ". Check your internet connection and the address"
	case errors.As(err, &op) && op.Op == "dial":
		return "can't connect to the server. Check your internet connection"
	case errors.Is(err, context.Canceled):
		return "the server stopped answering"
	}
	return err.Error()
}

// finish checks the file and gives it its real name.
func (m *Manager) finish(d *Download) error {
	m.mu.Lock()
	part, dir, name, sum, from := d.Part, d.Dir, d.Name, d.Checksum, d.URL
	d.Status = Processing
	m.mu.Unlock()
	if sum != "" {
		if err := verify(part, sum); err != nil {
			return permanent{err}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	p := freePath(dir, name)
	if err := os.Rename(part, p); err != nil {
		return permanent{fmt.Errorf("can't save the file: %w", err)}
	}
	if t, err := http.ParseTime(d.Modified); err == nil {
		os.Chtimes(p, time.Now(), t)
	}
	markWeb(p, from)
	d.Path, d.Name, d.Part, d.Verified = p, filepath.Base(p), "", sum != ""
	return nil
}

func (m *Manager) find(id string) *Download {
	for _, d := range m.list {
		if d.ID == id {
			return d
		}
	}
	return nil
}

func (m *Manager) stop(id, why string) {
	m.mu.Lock()
	r := m.runs[id]
	if r != nil {
		r.why = why
		r.cancel()
	}
	m.mu.Unlock()
	if r != nil {
		<-r.done
	}
}

// Do runs an action on one download.
func (m *Manager) Do(id, action string, arg json.RawMessage) error {
	m.mu.Lock()
	d := m.find(id)
	if d == nil {
		m.mu.Unlock()
		return errors.New("this download is not in the list any more")
	}
	status := d.Status
	m.mu.Unlock()
	switch action {
	case "pause":
		m.stop(id, Paused)
		m.mu.Lock()
		if d.Status == Queued || d.Status == Failed {
			d.Status = Paused
		}
		d.Force = false
	case "resume", "start":
		m.mu.Lock()
		if m.runs[id] == nil && d.Status != Completed {
			d.Status, d.Error = Queued, ""
			d.Force = action == "start"
		}
	case "restart":
		m.stop(id, Paused)
		m.mu.Lock()
		m.clear(d)
		d.Segments, d.Done, d.Size, d.Status, d.Error, d.Path, d.Verified = nil, 0, -1, Queued, "", "", false
	case "remove", "delete":
		m.stop(id, Paused)
		m.mu.Lock()
		m.clear(d)
		if action == "delete" && d.Path != "" {
			if err := os.Remove(d.Path); err != nil && !os.IsNotExist(err) {
				m.mu.Unlock()
				return fmt.Errorf("can't delete the file: %w", err)
			}
		}
		m.list = slices.DeleteFunc(m.list, func(x *Download) bool { return x == d })
	case "up", "down":
		m.mu.Lock()
		var o *Download
		for _, x := range m.list {
			if x.Queue == d.Queue && x.Status != Completed && x != d &&
				((action == "up" && x.Order < d.Order && (o == nil || x.Order > o.Order)) ||
					(action == "down" && x.Order > d.Order && (o == nil || x.Order < o.Order))) {
				o = x
			}
		}
		if o != nil {
			o.Order, d.Order = d.Order, o.Order
		}
	case "url": // a fresh link for the same file
		var s string
		if json.Unmarshal(arg, &s) != nil || !(strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "ftp://")) {
			return errors.New("enter an address that starts with http:// or https://")
		}
		m.stop(id, Paused)
		m.mu.Lock()
		d.URL, d.ETag, d.Status, d.Error = s, "", Queued, ""
	case "edit":
		var e struct {
			SpeedLimit  *int64  `json:"speedLimit"`
			Connections *int    `json:"connections"`
			Queue       *string `json:"queue"`
			Checksum    *string `json:"checksum"`
		}
		if err := json.Unmarshal(arg, &e); err != nil {
			return err
		}
		if e.Checksum != nil && status == Completed {
			m.mu.Lock()
			p := d.Path
			m.mu.Unlock()
			if err := verify(p, *e.Checksum); err != nil {
				return err
			}
			m.mu.Lock()
			d.Checksum, d.Verified = *e.Checksum, true
			break
		}
		m.mu.Lock()
		if e.SpeedLimit != nil {
			d.SpeedLimit = max(0, *e.SpeedLimit)
			if r := m.runs[id]; r != nil {
				r.job.limit.SetRate(d.SpeedLimit)
			}
		}
		if e.Connections != nil {
			d.Connections = max(1, min(32, *e.Connections))
		}
		if e.Queue != nil && slices.ContainsFunc(m.set.Queues, func(q Queue) bool { return q.Name == *e.Queue }) {
			d.Queue = *e.Queue
		}
		if e.Checksum != nil {
			d.Checksum = *e.Checksum
		}
	default:
		return fmt.Errorf("unknown action %q", action)
	}
	defer m.mu.Unlock()
	m.schedule()
	return m.save()
}

// clear removes partial files. The caller holds the lock.
func (m *Manager) clear(d *Download) {
	if d.Part != "" {
		os.Remove(d.Part)
		os.RemoveAll(d.Part + ".pieces")
		d.Part = ""
	}
}

func (m *Manager) All(action string) error {
	m.mu.Lock()
	var ids []string
	for _, d := range m.list {
		if (action == "pause" && (d.Status == Queued || m.runs[d.ID] != nil)) || (action == "resume" && (d.Status == Paused || d.Status == Failed)) ||
			(action == "remove" && d.Status == Completed) {
			ids = append(ids, d.ID)
		}
	}
	m.mu.Unlock()
	if action != "pause" && action != "resume" && action != "remove" {
		return errors.New("unknown action")
	}
	if action == "pause" { // the waiting ones first, so they don't take a free place
		m.mu.Lock()
		for _, d := range m.list {
			if d.Status == Queued && m.runs[d.ID] == nil {
				d.Status = Paused
			}
		}
		m.mu.Unlock()
	}
	for _, id := range ids {
		if err := m.Do(id, action, nil); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) Get(id string) (Download, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d := m.find(id); d != nil {
		return *d, true
	}
	return Download{}, false
}

type View struct {
	Download
	Live []*Segment `json:"live,omitempty"`
}

type Snapshot struct {
	Downloads []View  `json:"downloads"`
	Speed     int64   `json:"speed"`
	History   []int64 `json:"history"`
	PowerAt   int64   `json:"powerAt,omitempty"` // Unix seconds
	WhenDone  string  `json:"whenDone"`
	Unlocked  bool    `json:"unlocked"`
}

func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := Snapshot{Downloads: []View{}, History: slices.Clone(m.hist), WhenDone: m.set.WhenDone, Unlocked: m.set.Unlocked}
	if !m.PowerAt.IsZero() {
		s.PowerAt = m.PowerAt.Unix()
	}
	for _, d := range m.list {
		v := View{Download: *d, Live: m.live[d.ID]}
		v.Headers, v.Cookies, v.Segments = nil, nil, nil // the window has no use for secrets
		if u, err := url.Parse(v.URL); err == nil && u.User != nil {
			v.URL = u.Redacted()
		}
		s.Speed += d.Speed
		s.Downloads = append(s.Downloads, v)
	}
	return s
}

// Run measures speed, keeps the schedule and saves, until ctx ends.
func (m *Manager) Run(ctx context.Context) {
	const step = 500 * time.Millisecond
	t := time.NewTicker(step)
	defer t.Stop()
	m.mu.Lock()
	m.schedule()
	m.mu.Unlock()
	for i := 0; ; i++ {
		select {
		case <-ctx.Done():
			m.shutdown()
			return
		case <-t.C:
		}
		m.tick(step, i)
	}
}

func (m *Manager) tick(step time.Duration, i int) {
	m.mu.Lock()
	runs := make(map[string]*running, len(m.runs))
	for k, r := range m.runs {
		runs[k] = r
	}
	m.mu.Unlock()
	live, active := map[string][]*Segment{}, map[string]int{}
	for k, r := range runs { // needs each job's lock, so not under ours
		live[k] = r.job.snapshot()
		r.job.mu.Lock()
		active[k] = r.job.active
		r.job.mu.Unlock()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var total int64
	for k, r := range runs {
		d := m.find(k)
		if d == nil || m.runs[k] != r {
			continue
		}
		b := r.job.bytes.Load()
		now := max(0, float64(b-r.last)/step.Seconds())
		r.last = b
		if r.speed == 0 {
			r.speed = now
		} else {
			r.speed = r.speed*0.75 + now*0.25
		}
		d.Done, d.Speed, d.Active, d.ETA = b, int64(r.speed), active[k], -1
		if d.Size > b && d.Speed > 0 {
			d.ETA = (d.Size - b) / d.Speed
		}
		total += d.Speed
		m.live[k] = live[k]
	}
	m.hist = append(m.hist, total)
	if len(m.hist) > 120 {
		m.hist = m.hist[len(m.hist)-120:]
	}
	if i%4 == 0 {
		m.schedule()
		if m.dirty {
			m.save()
		}
	}
	m.power()
}

// power puts the computer to sleep or off a minute after the last download.
func (m *Manager) power() {
	busy := len(m.runs) > 0
	switch {
	case busy:
		m.wasBusy, m.PowerAt = true, time.Time{}
	case m.set.WhenDone == "":
		m.wasBusy, m.PowerAt = false, time.Time{}
	case m.wasBusy && m.PowerAt.IsZero():
		m.PowerAt = time.Now().Add(time.Minute)
	case !m.PowerAt.IsZero() && time.Now().After(m.PowerAt):
		kind := m.set.WhenDone
		m.set.WhenDone, m.wasBusy, m.PowerAt = "", false, time.Time{}
		m.save()
		go m.Power(kind)
	}
}

// shutdown stops all work so that the next start continues it.
func (m *Manager) shutdown() {
	m.mu.Lock()
	var wait []chan struct{}
	for _, r := range m.runs {
		if r.why == "" {
			r.why = Queued
		}
		r.cancel()
		wait = append(wait, r.done)
	}
	m.set.Queues = slices.Clone(m.set.Queues)
	keep := m.set.Queues
	m.set.Queues = nil // nothing new may start
	m.mu.Unlock()
	for _, c := range wait {
		select {
		case <-c:
		case <-time.After(5 * time.Second):
		}
	}
	m.mu.Lock()
	m.set.Queues = keep
	m.save()
	m.mu.Unlock()
}

// save writes the state in one step, so a crash never leaves half a file. The
// caller holds the lock.
func (m *Manager) save() error {
	if len(m.set.Queues) == 0 {
		return nil // stopping; shutdown saves at the end
	}
	b, err := json.Marshal(state{m.set, m.list})
	if err != nil {
		return err
	}
	tmp := m.file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	m.dirty = false
	return os.Rename(tmp, m.file)
}
