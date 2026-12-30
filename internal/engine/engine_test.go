package engine

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func blob(n int) []byte { b := make([]byte, n); rand.New(rand.NewSource(1)).Read(b); return b }

func newManager(t *testing.T) *Manager {
	t.Helper()
	dir := t.TempDir()
	m, err := New(filepath.Join(dir, "state.json"), filepath.Join(dir, "dl"))
	if err != nil {
		t.Fatal(err)
	}
	m.set.Unlocked, m.set.Proxy = true, "none"
	m.apply()
	run(t, m)
	return m
}

func run(t *testing.T, m *Manager) context.CancelFunc {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	stop := func() { cancel(); <-done }
	t.Cleanup(stop)
	return stop
}

func add(t *testing.T, m *Manager, q Request) string {
	t.Helper()
	id, err := m.Add(q)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func wait(t *testing.T, m *Manager, id string, want string) Download {
	t.Helper()
	end := time.Now().Add(25 * time.Second)
	for time.Now().Before(end) {
		d, _ := m.Get(id)
		if d.Status == want {
			return d
		}
		if d.Status == Failed {
			t.Fatalf("failed: %s", d.Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
	d, _ := m.Get(id)
	t.Fatalf("still %s, wanted %s", d.Status, want)
	return d
}

func same(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("content differs: %d bytes, want %d (%v)", len(got), len(want), err)
	}
}

func serve(data []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		http.ServeContent(w, r, "", time.Unix(1e9, 0), bytes.NewReader(data))
	}
}

// slow sends the body in steps, so tests can act in the middle.
type slow struct{ http.ResponseWriter }

func (s slow) Write(b []byte) (int, error) {
	n := 0
	for len(b) > 0 {
		k := min(len(b), 64<<10)
		m, err := s.ResponseWriter.Write(b[:k])
		n += m
		if err != nil {
			return n, err
		}
		b = b[k:]
		time.Sleep(4 * time.Millisecond)
	}
	return n, nil
}

func TestManyConnections(t *testing.T) {
	data := blob(24 << 20)
	var ranges sync.Map
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ranges.Store(r.Header.Get("Range"), true)
		serve(data)(slow{w}, r)
	}))
	defer s.Close()
	m := newManager(t)
	sum := sha256.Sum256(data)
	id := add(t, m, Request{URL: s.URL + "/big%20file.zip?x=1", Checksum: "sha256:" + hex.EncodeToString(sum[:])})
	d := wait(t, m, id, Completed)
	same(t, d.Path, data)
	n := 0
	ranges.Range(func(any, any) bool { n++; return true })
	if n < 8 || d.Name != "big file.zip" || d.Category != "Compressed" || !d.Verified {
		t.Fatalf("ranges=%d %+v", n, d)
	}
	if exists(d.Path + "." + id[:6] + ".dndpart") {
		t.Fatal("partial file left behind")
	}
}

func TestDroppedConnections(t *testing.T) {
	data := blob(12 << 20)
	var n atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1)%2 == 1 {
			w = &cut{ResponseWriter: w, left: 700_000}
		}
		serve(data)(w, r)
	}))
	defer s.Close()
	m := newManager(t)
	d := wait(t, m, add(t, m, Request{URL: s.URL + "/a.bin"}), Completed)
	same(t, d.Path, data)
}

type cut struct {
	http.ResponseWriter
	left int
}

func (c *cut) Write(b []byte) (int, error) {
	if len(b) > c.left {
		c.ResponseWriter.Write(b[:c.left])
		c.ResponseWriter.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
	c.left -= len(b)
	return c.ResponseWriter.Write(b)
}

func TestPickyServers(t *testing.T) {
	data := blob(10 << 20)
	var once atomic.Bool
	var open, calls atomic.Int32
	h := map[string]http.HandlerFunc{
		"no ranges": func(w http.ResponseWriter, r *http.Request) { w.Write(data) },
		"no ranges, cut once": func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				w = &cut{ResponseWriter: w, left: 3_000_000}
			}
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			w.Write(data)
		},
		"link works once": func(w http.ResponseWriter, r *http.Request) {
			if once.Swap(true) {
				w.WriteHeader(403)
				return
			}
			serve(data)(slow{w}, r)
		},
		"three connections at most": func(w http.ResponseWriter, r *http.Request) {
			defer open.Add(-1)
			if open.Add(1) > 3 {
				w.WriteHeader(503)
				return
			}
			serve(data)(slow{w}, r)
		},
		"gzip anyway": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Encoding", "gzip")
			c := exec.Command("gzip", "-c")
			c.Stdin, c.Stdout = bytes.NewReader(data), w
			c.Run()
		},
	}
	for name, f := range h {
		t.Run(name, func(t *testing.T) {
			s := httptest.NewServer(f)
			defer s.Close()
			m := newManager(t)
			d := wait(t, m, add(t, m, Request{URL: s.URL + "/f.bin"}), Completed)
			same(t, d.Path, data)
		})
	}
	t.Run("empty file", func(t *testing.T) {
		s := httptest.NewServer(serve(nil))
		defer s.Close()
		m := newManager(t)
		d := wait(t, m, add(t, m, Request{URL: s.URL + "/f.bin"}), Completed)
		same(t, d.Path, nil)
	})
}

func TestResumeAfterRestart(t *testing.T) {
	data := blob(16 << 20)
	var sent atomic.Int64
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serve(data)(slow{counter{w, &sent}}, r)
	}))
	defer s.Close()
	dir := t.TempDir()
	open := func() (*Manager, func()) {
		m, err := New(filepath.Join(dir, "s.json"), dir)
		if err != nil {
			t.Fatal(err)
		}
		m.set.Unlocked, m.set.Proxy = true, "none"
		m.apply()
		return m, run(t, m)
	}
	m, stop := open()
	id := add(t, m, Request{URL: s.URL + "/f.bin", Connections: 4})
	for {
		if d, _ := m.Get(id); d.Done > 4<<20 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	stop() // the app closes in the middle
	m, _ = open()
	d := wait(t, m, id, Completed)
	same(t, d.Path, data)
	if got := sent.Load(); got > int64(len(data))+8<<20 {
		t.Fatalf("sent %d bytes for a file of %d: it did not resume", got, len(data))
	}
}

type counter struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (c counter) Write(b []byte) (int, error) {
	c.n.Add(int64(len(b)))
	return c.ResponseWriter.Write(b)
}

func TestChangedFileAndRefresh(t *testing.T) {
	data := blob(8 << 20)
	var expired atomic.Bool
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if expired.Load() && r.URL.Path == "/old.bin" {
			w.Write([]byte("<html>please sign in</html>"))
			return
		}
		serve(data)(slow{w}, r)
	}))
	defer s.Close()
	m := newManager(t)
	id := add(t, m, Request{URL: s.URL + "/old.bin", Connections: 2})
	for {
		if d, _ := m.Get(id); d.Done > 1<<20 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := m.Do(id, "pause", nil); err != nil {
		t.Fatal(err)
	}
	wait(t, m, id, Paused)
	expired.Store(true)
	m.Do(id, "resume", nil)
	for {
		d, _ := m.Get(id)
		if d.Status == Failed {
			if !strings.Contains(d.Error, "expired") {
				t.Fatal(d.Error)
			}
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := m.Do(id, "url", json.RawMessage(`"`+s.URL+`/new.bin"`)); err != nil {
		t.Fatal(err)
	}
	same(t, wait(t, m, id, Completed).Path, data)
}

func TestSpeedLimitQueueAndLock(t *testing.T) {
	data := blob(1 << 20)
	s := httptest.NewServer(serve(data))
	defer s.Close()
	m := newManager(t)
	start := time.Now()
	wait(t, m, add(t, m, Request{URL: s.URL + "/f.bin", SpeedLimit: 512 << 10}), Completed)
	if d := time.Since(start); d < 1200*time.Millisecond || d > 5*time.Second {
		t.Fatalf("1 MB at 512 KB/s took %v", d)
	}
	if _, err := m.Add(Request{URL: s.URL + "/f.bin", SpeedLimit: 9}); err != ErrDuplicate {
		t.Fatal(err)
	}
	set := m.Settings()
	set.Queues[0].MaxConcurrent = 1
	if err := m.SetSettings(set); err != nil {
		t.Fatal(err)
	}
	a := add(t, m, Request{URL: s.URL + "/a.bin", SpeedLimit: 400 << 10})
	b := add(t, m, Request{URL: s.URL + "/b.bin"})
	time.Sleep(200 * time.Millisecond)
	if d, _ := m.Get(b); d.Status != Queued {
		t.Fatal("two at once in a queue of one")
	}
	m.All("pause")
	da, _ := m.Get(a)
	db, _ := m.Get(b)
	if da.Status != Paused || db.Status != Paused {
		t.Fatal(da.Status, db.Status)
	}
	m.set.Unlocked = false
	if _, err := m.Add(Request{URL: s.URL + "/c.bin"}); err != ErrLocked {
		t.Fatal(err)
	}
}

func TestSchedule(t *testing.T) {
	at := func(s string) time.Time { v, _ := time.Parse("2006-01-02 15:04", s); return v }
	q := Queue{Scheduled: true, Start: "23:00", Stop: "07:00", Days: []int{5}} // Friday night
	for s, want := range map[string]bool{"2026-01-02 23:30": true, "2026-01-03 06:59": true, "2026-01-03 07:00": false,
		"2026-01-03 23:30": false, "2026-01-02 03:00": false} {
		if q.open(at(s)) != want {
			t.Error(s)
		}
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{"../../etc/passwd": "_._etc_passwd", "CON.txt": "_CON.txt", "a\u202egpj.exe": "agpj.exe",
		"  .hidden. ": "hidden", "": "download", `C:\x\y.exe`: "C__x_y.exe"} {
		if got := CleanName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	h := http.Header{"Content-Disposition": {`attachment; filename="x.txt"; filename*=UTF-8''%E0%A6%AC%E0%A6%BE.pdf`}}
	if got := NameFrom(h, nil); got != "বা.pdf" {
		t.Error(got)
	}
	h = http.Header{"Content-Disposition": {`attachment; filename="..\\..\\Startup\\a.bat"`}}
	if got := NameFrom(h, nil); got != "a.bat" {
		t.Error(got)
	}
}

func TestSecretsStayOnTheirHost(t *testing.T) {
	m := newManager(t)
	d, _ := m.Draft(Request{URL: "https://a.example/x", User: "u", Password: "p", Cookies: []Cookie{{Name: "s", Value: "1", Domain: "a.example", Path: "/", Secure: true, HostOnly: true}}})
	for u, want := range map[string]bool{"https://a.example/y": true, "https://b.example/y": false, "http://a.example/y": false, "https://c.a.example/y": false} {
		r, _ := http.NewRequest("GET", u, nil)
		m.setHeaders(r, d)
		if (r.Header.Get("Cookie") != "") != want {
			t.Error("cookie", u)
		}
		if r.URL.Host != "a.example" && r.Header.Get("Authorization") != "" {
			t.Error("password", u)
		}
	}
}

func TestStreamWithSeparateSound(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	mk := func(name, size string) {
		c := exec.Command(ff, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=s="+size+":d=6:r=10", "-c:v", "libx264", "-g", "10", "-preset", "ultrafast",
			"-hls_time", "1", "-hls_playlist_type", "vod", filepath.Join(dir, name+".m3u8"))
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	mk("low", "320x180")
	mk("high", "1280x720")
	if out, err := exec.Command(ff, "-loglevel", "error", "-f", "lavfi", "-i", "sine=d=6", "-c:a", "aac", "-hls_time", "1", "-hls_playlist_type", "vod", "-hls_segment_type", "fmp4",
		filepath.Join(dir, "sound.m3u8")).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	// Encrypt the pieces of the best quality, as many sites do.
	key := blob(16)
	os.WriteFile(filepath.Join(dir, "k.bin"), key, 0o644)
	pl, _ := os.ReadFile(filepath.Join(dir, "high.m3u8"))
	os.WriteFile(filepath.Join(dir, "high.m3u8"), []byte(strings.Replace(string(pl), "#EXTINF", "#EXT-X-KEY:METHOD=AES-128,URI=\"k.bin\"\n#EXTINF", 1)), 0o644)
	files, _ := filepath.Glob(filepath.Join(dir, "high*.ts"))
	for i := range files {
		p := filepath.Join(dir, fmt.Sprintf("high%d.ts", i))
		b, _ := os.ReadFile(p)
		pad := 16 - len(b)%16
		b = append(b, bytes.Repeat([]byte{byte(pad)}, pad)...)
		c, _ := aes.NewCipher(key)
		iv := make([]byte, 16)
		iv[15] = byte(i)
		cipher.NewCBCEncrypter(c, iv).CryptBlocks(b, b)
		os.WriteFile(p, b, 0o644)
	}
	os.WriteFile(filepath.Join(dir, "master.m3u8"), []byte(`#EXTM3U
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="a",NAME="x",DEFAULT=YES,URI="sound.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=900000,RESOLUTION=320x180,AUDIO="a"
low.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=500000,RESOLUTION=1280x720,AUDIO="a"
high.m3u8
`), 0o644)
	os.WriteFile(filepath.Join(dir, "drm.m3u8"), []byte("#EXTM3U\n#EXT-X-KEY:METHOD=SAMPLE-AES,URI=\"skd://x\",KEYFORMAT=\"com.apple.streamingkeydelivery\"\n#EXTINF:1,\nlow0.ts\n#EXT-X-ENDLIST\n"), 0o644)
	s := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer s.Close()
	m := newManager(t)
	m.Tools = func() (string, string, string) { return "", ff, "" }
	d := wait(t, m, add(t, m, Request{URL: s.URL + "/master.m3u8", Name: "My: clip"}), Completed)
	out, _ := exec.Command(strings.Replace(ff, "ffmpeg", "ffprobe", 1), "-v", "error", "-show_entries", "stream=codec_type,height:format=duration", "-of", "csv", d.Path).CombinedOutput()
	if d.Name != "My_ clip.mp4" || !strings.Contains(string(out), "720") || !strings.Contains(string(out), "audio") || !strings.Contains(string(out), "format,6.") {
		t.Fatalf("%s %s", d.Name, out)
	}
	id := add(t, m, Request{URL: s.URL + "/drm.m3u8"})
	time.Sleep(500 * time.Millisecond)
	if d, _ := m.Get(id); d.Status != Failed || !strings.Contains(d.Error, "DRM") {
		t.Fatal(d.Status, d.Error)
	}
}
