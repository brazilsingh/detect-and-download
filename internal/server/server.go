// Package server gives the window, the extension and the command line one door
// to the engine. It listens on 127.0.0.1 only.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/brazilsingh/detect-and-download/internal/engine"
	"github.com/brazilsingh/detect-and-download/internal/platform"
	"github.com/brazilsingh/detect-and-download/internal/tools"
)

// The extension looks for the app on these ports, in this order.
const (
	FirstPort = 47610
	Ports     = 5
)

type Server struct {
	M           *engine.Manager
	T           *tools.Tools
	Web         fs.FS
	Version     string
	ExtensionID string
	Token       string
	Port        int
	Open        func()                 // shows the window
	Quit        func()                 // ends the app
	Extension   func() (string, error) // writes the extension to disk
}

func NewToken() string { b := make([]byte, 24); rand.Read(b); return hex.EncodeToString(b) }

func Listen() (net.Listener, int, error) {
	var err error
	for p := FirstPort; p < FirstPort+Ports; p++ {
		var l net.Listener
		if l, err = net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", p)); err == nil {
			return l, p, nil
		}
	}
	return nil, 0, err
}

func (s *Server) URL() string { return fmt.Sprintf("http://127.0.0.1:%d/?t=%s", s.Port, s.Token) }

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		code := http.StatusBadRequest
		body := map[string]any{"error": err.Error()}
		if errors.Is(err, engine.ErrLocked) {
			code, body["locked"] = http.StatusLocked, true
		}
		if errors.Is(err, engine.ErrDuplicate) {
			code, body["duplicate"] = http.StatusConflict, true
		}
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(body)
		return
	}
	if v == nil {
		v = map[string]bool{"ok": true}
	}
	json.NewEncoder(w).Encode(v)
}

func call[T any](f func(context.Context, T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in T
		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			reply(w, nil, errors.New("the request could not be read"))
			return
		}
		v, err := f(r.Context(), in)
		reply(w, v, err)
	}
}

type none struct{}

func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) { reply(w, s.state(), nil) })
	api.HandleFunc("GET /api/events", s.events)
	api.HandleFunc("POST /api/add", call(s.add))
	api.HandleFunc("POST /api/batch", call(s.batch))
	api.HandleFunc("POST /api/probe", call(s.probe))
	api.HandleFunc("POST /api/grab", call(s.grab))
	api.HandleFunc("POST /api/do", call(func(_ context.Context, q struct {
		ID, Action string
		Arg        json.RawMessage
	}) (any, error) {
		return nil, s.M.Do(q.ID, q.Action, q.Arg)
	}))
	api.HandleFunc("POST /api/all", call(func(_ context.Context, q struct{ Action string }) (any, error) { return nil, s.M.All(q.Action) }))
	api.HandleFunc("POST /api/settings", call(func(_ context.Context, q engine.Settings) (any, error) {
		old := s.M.Settings()
		if err := s.M.SetSettings(q); err != nil {
			return nil, err
		}
		if old.AutoStart != q.AutoStart {
			if err := platform.AutoStart(q.AutoStart); err != nil {
				return nil, err
			}
		}
		return s.M.Settings(), nil
	}))
	api.HandleFunc("POST /api/unlock", call(func(context.Context, none) (any, error) { return nil, s.M.Unlock() }))
	api.HandleFunc("POST /api/tools", call(func(context.Context, none) (any, error) { return nil, s.T.Install() }))
	api.HandleFunc("POST /api/open", call(func(_ context.Context, q struct {
		ID     string
		Folder bool
	}) (any, error) {
		d, ok := s.M.Get(q.ID)
		if !ok || d.Path == "" {
			return nil, errors.New("this file is not ready")
		}
		if _, err := os.Stat(d.Path); err != nil {
			return nil, errors.New("the file was moved or deleted")
		}
		if q.Folder {
			return nil, platform.ShowInFolder(d.Path)
		}
		return nil, platform.OpenFile(d.Path)
	}))
	api.HandleFunc("POST /api/browse", call(func(context.Context, none) (any, error) {
		p, err := platform.PickFolder()
		return map[string]string{"path": p}, err
	}))
	api.HandleFunc("POST /api/link", call(func(_ context.Context, q struct{ URL string }) (any, error) {
		if !strings.HasPrefix(q.URL, "https://") {
			return nil, errors.New("only https links can be opened")
		}
		return nil, platform.OpenURL(q.URL)
	}))
	api.HandleFunc("POST /api/extension", call(func(context.Context, none) (any, error) {
		p, err := s.Extension()
		return map[string]string{"path": p}, err
	}))
	api.HandleFunc("POST /api/window", call(func(context.Context, none) (any, error) { s.Open(); return nil, nil }))
	api.HandleFunc("POST /api/quit", call(func(context.Context, none) (any, error) { go s.Quit(); return nil, nil }))

	ext := http.NewServeMux()
	ext.HandleFunc("POST /ext/ping", call(func(context.Context, none) (any, error) {
		return map[string]any{"app": "detect-and-download", "version": s.Version, "unlocked": s.M.Settings().Unlocked}, nil
	}))
	ext.HandleFunc("POST /ext/add", call(func(c context.Context, q engine.Request) (any, error) {
		q.Dir, q.AllowDup = "", true // a page never chooses the folder
		v, err := s.add(c, q)
		if errors.Is(err, engine.ErrLocked) {
			s.Open()
		}
		return v, err
	}))
	ext.HandleFunc("POST /ext/probe", call(s.probe))
	ext.HandleFunc("POST /ext/status", call(func(context.Context, none) (any, error) { return s.M.Snapshot(), nil }))
	ext.HandleFunc("POST /ext/do", call(func(_ context.Context, q struct{ ID, Action string }) (any, error) {
		if q.Action != "pause" && q.Action != "resume" {
			return nil, errors.New("not allowed from the browser")
		}
		return nil, s.M.Do(q.ID, q.Action, nil)
	}))
	ext.HandleFunc("POST /ext/window", call(func(context.Context, none) (any, error) { s.Open(); return nil, nil }))

	files := http.FileServerFS(s.Web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A web page can point its own host name at 127.0.0.1. The Host header
		// gives it away.
		if h, _, _ := net.SplitHostPort(r.Host); h != "127.0.0.1" && h != "localhost" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		switch {
		case strings.HasPrefix(r.URL.Path, "/ext/"):
			// Browsers set Origin themselves; a page can't pretend to be the extension.
			o := r.Header.Get("Origin")
			if !s.extension(o) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			h.Set("Access-Control-Allow-Origin", o)
			h.Set("Access-Control-Allow-Headers", "content-type")
			h.Set("Access-Control-Allow-Private-Network", "true")
			if r.Method == "OPTIONS" {
				return
			}
			ext.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/"):
			if !s.allowed(r) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			api.ServeHTTP(w, r)
		default:
			h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https: data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
			h.Set("Cache-Control", "no-cache")
			if t := r.URL.Query().Get("t"); t != "" {
				if s.match(t) {
					http.SetCookie(w, &http.Cookie{Name: "dnd", Value: t, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
				}
				http.Redirect(w, r, r.URL.Path, http.StatusSeeOther)
				return
			}
			files.ServeHTTP(w, r)
		}
	})
}

func (s *Server) match(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(s.Token)) == 1
}

func (s *Server) allowed(r *http.Request) bool {
	if s.match(r.Header.Get("X-DND-Token")) { // command line
		return true
	}
	c, err := r.Cookie("dnd")
	if err != nil || !s.match(c.Value) {
		return false
	}
	o := r.Header.Get("Origin")
	return (o == "" && r.Method == "GET") || o == "http://"+r.Host
}

func (s *Server) extension(origin string) bool {
	id, ok := strings.CutPrefix(origin, "chrome-extension://")
	return ok && id != "" && (id == s.ExtensionID || slices.Contains(strings.FieldsFunc(s.M.Settings().ExtensionIDs, func(r rune) bool { return r == ',' || r == ' ' }), id))
}

func (s *Server) state() any {
	return struct {
		engine.Snapshot
		Settings engine.Settings `json:"settings"`
		Tools    tools.Status    `json:"tools"`
		Version  string          `json:"version"`
	}{s.M.Snapshot(), s.M.Settings(), s.T.Status(), s.Version}
}

// events sends the state twice a second while something changes.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	f := w.(http.Flusher)
	var last string
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for i := 0; ; i++ {
		b, _ := json.Marshal(s.state())
		if string(b) != last {
			last = string(b)
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
				return
			}
			f.Flush()
		} else if i%30 == 0 {
			fmt.Fprint(w, ": still here\n\n")
			f.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) add(_ context.Context, q engine.Request) (any, error) {
	id, err := s.M.Add(q)
	return map[string]string{"id": id}, err
}

func (s *Server) batch(_ context.Context, q struct {
	engine.Request
	URLs []string `json:"urls"`
}) (any, error) {
	var urls []string
	for _, u := range q.URLs {
		x, err := Expand(strings.TrimSpace(u))
		if err != nil {
			return nil, err
		}
		urls = append(urls, x...)
	}
	added, skipped := 0, 0
	var first error
	for _, u := range urls {
		if u == "" {
			continue
		}
		r := q.Request
		r.URL, r.Name = u, ""
		switch _, err := s.M.Add(r); {
		case errors.Is(err, engine.ErrLocked):
			return nil, err
		case err != nil:
			skipped++
			if first == nil {
				first = err
			}
		default:
			added++
		}
	}
	if added == 0 && first != nil {
		return nil, first
	}
	return map[string]int{"added": added, "skipped": skipped}, nil
}

func (s *Server) probe(ctx context.Context, q engine.Request) (any, error) {
	d, err := s.M.Draft(q)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	out := map[string]any{"kind": d.Kind, "name": d.Name}
	switch d.Kind {
	case engine.KindHLS:
		vs, err := s.M.Variants(ctx, d)
		if err != nil {
			return nil, err
		}
		seen := []int{}
		for _, v := range vs {
			if v.Height > 0 && !slices.Contains(seen, v.Height) {
				seen = append(seen, v.Height)
			}
		}
		slices.Sort(seen)
		slices.Reverse(seen)
		out["heights"] = seen
	case engine.KindSite:
		i, err := s.M.Probe(ctx, d)
		if err != nil {
			return nil, err
		}
		out["name"], out["heights"], out["thumbnail"], out["duration"] = i.Title, i.Heights, i.Thumbnail, i.Duration
	default:
		i, err := s.M.Head(ctx, d)
		if err != nil {
			return nil, err
		}
		return i, nil
	}
	return out, nil
}

func (s *Server) grab(ctx context.Context, q struct {
	URL      string
	Types    []string
	Depth    int
	SameHost bool
}) (any, error) {
	u, err := url.Parse(strings.TrimSpace(q.URL))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("enter a page address that starts with http:// or https://")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return s.M.Grab(ctx, u.String(), q.Types, max(0, min(q.Depth, 3)), q.SameHost)
}

// WriteFiles copies an embedded folder to disk.
func WriteFiles(src fs.FS, dir string) error {
	return fs.WalkDir(src, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := filepath.Join(dir, filepath.FromSlash(p))
		if e.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		b, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
}
