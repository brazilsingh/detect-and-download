package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/brazilsingh/detect-and-download/internal/engine"
	"github.com/brazilsingh/detect-and-download/internal/tools"
)

func TestWhoMayCome(t *testing.T) {
	m, err := engine.New(filepath.Join(t.TempDir(), "s.json"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{M: m, T: &tools.Tools{Dir: t.TempDir()}, Web: fstest.MapFS{"index.html": {Data: []byte("hi")}}, ExtensionID: "goodid", Token: "secret", Open: func() {}}
	h := s.Handler()
	const ok, no = 200, 403
	for _, c := range []struct {
		name, method, path, host, origin, cookie, token string
		want                                            int
	}{
		{"extension", "POST", "/ext/ping", "127.0.0.1:47610", "chrome-extension://goodid", "", "", ok},
		{"other extension", "POST", "/ext/ping", "127.0.0.1:47610", "chrome-extension://badid", "", "", no},
		{"empty extension", "POST", "/ext/ping", "127.0.0.1:47610", "chrome-extension://", "", "", no},
		{"web page", "POST", "/ext/ping", "127.0.0.1:47610", "https://evil.example", "", "", no},
		{"no origin", "POST", "/ext/ping", "127.0.0.1:47610", "", "", "", no},
		{"extension at the window's door", "GET", "/api/state", "127.0.0.1:47610", "chrome-extension://goodid", "", "", no},
		{"window", "POST", "/api/all", "127.0.0.1:47610", "http://127.0.0.1:47610", "secret", "", ok},
		{"page that rides on the cookie", "POST", "/api/all", "127.0.0.1:47610", "https://evil.example", "secret", "", no},
		{"other local port", "POST", "/api/all", "127.0.0.1:47610", "http://127.0.0.1:3000", "secret", "", no},
		{"command line", "POST", "/api/all", "127.0.0.1:47610", "", "", "secret", ok},
		{"wrong token", "POST", "/api/all", "127.0.0.1:47610", "", "", "guess", no},
		{"rebound host name", "GET", "/", "evil.example:47610", "", "", "", no},
	} {
		r := httptest.NewRequest(c.method, c.path, strings.NewReader(`{"action":"pause"}`))
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if c.cookie != "" {
			r.AddCookie(&http.Cookie{Name: "dnd", Value: c.cookie})
		}
		if c.token != "" {
			r.Header.Set("X-DND-Token", c.token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s: got %d, want %d", c.name, w.Code, c.want)
		}
	}
}

func TestExpand(t *testing.T) {
	got, err := Expand("https://x/[08-10]-[a-b].jpg")
	if err != nil || strings.Join(got, " ") != "https://x/08-a.jpg https://x/08-b.jpg https://x/09-a.jpg https://x/09-b.jpg https://x/10-a.jpg https://x/10-b.jpg" {
		t.Error(got, err)
	}
	if _, err := Expand("https://x/[1-99999999]"); err == nil {
		t.Error("too many addresses were accepted")
	}
}
