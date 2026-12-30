// Detect & Download: a fast, open-source download manager by Brazil Singh.
package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/brazilsingh/detect-and-download/internal/engine"
	"github.com/brazilsingh/detect-and-download/internal/platform"
	"github.com/brazilsingh/detect-and-download/internal/server"
	"github.com/brazilsingh/detect-and-download/internal/tools"
)

//go:embed web
var webFiles embed.FS

//go:embed extension
var extFiles embed.FS

//go:embed assets/logo.ico
var icon []byte

var version = "dev" // set by the release build

// extensionID follows from the "key" in extension/manifest.json.
const extensionID = "hhlcgfbnmdodcofbkahmiejkmmfbkapk"

const usage = `Detect & Download %s, by Brazil Singh
https://www.linkedin.com/in/brazil-singh-rittik/

Usage: dnd <command>

  open                     open the window (also: no command at all)
  serve                    run in the background without a window
  add <url>...             download files, streams or video pages
      -name NAME           save under this name
      -dir FOLDER          save in this folder
      -connections N       1 to 32 connections
      -limit SPEED         speed limit, for example 500K or 2M
      -queue NAME          put it in this queue
      -checksum SUM        check the finished file (MD5, SHA-1, SHA-256, SHA-512)
      -video               treat the address as a video page
      -height N            best quality up to N lines, for example 1080
      -audio               sound only
      -subs                also get subtitles
      -user U -password P  sign in to the server
      -header "K: V"       send an extra header (can be repeated)
      -paused              add without starting
      -wait                show progress until everything is done
                           Patterns work too: "https://x.com/p[001-100].jpg"
  list                     show all downloads (-json for scripts)
  pause | resume | start | restart | remove | delete  <id>... | all
                           "delete" also deletes the file
  limit <speed>            limit all downloads, 0 for no limit
  probe <url>              show name, size or video qualities (-video)
  grab <page>              list the files on a page
      -types zip,pdf       only these types
      -depth N             follow links N pages deep (0 to 3)
      -add                 download what it finds
  tools                    install or update yt-dlp, Deno and FFmpeg
  extension                write the Chrome extension to disk and show where
  unlock                   follow the author on LinkedIn and unlock the app
  install | uninstall      add to or remove from the Start menu (Windows)
  quit                     stop the app
  version
`

func main() {
	args := os.Args[1:]
	cmd := "open"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	if err := run(cmd, args); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(cmd string, args []string) error {
	home, err := platform.Home()
	if err != nil {
		return err
	}
	c := &client{home: home}
	switch cmd {
	case "help", "-h", "--help", "/?":
		fmt.Printf(usage, version)
		return nil
	case "version", "-v", "--version":
		fmt.Println(version)
		return nil
	case "open":
		if c.alive() {
			return c.post("window", nil, nil)
		}
		return serve(home, true)
	case "serve", "protocol":
		window := len(args) > 0 && strings.Contains(args[0], "open")
		if c.alive() {
			if window {
				return c.post("window", nil, nil)
			}
			return nil
		}
		return serve(home, window)
	case "install":
		p, err := platform.Install()
		if err == nil {
			fmt.Println("Installed:", p)
			fmt.Println("Open it from the Start menu.")
		}
		return err
	case "uninstall":
		if c.alive() {
			c.post("quit", nil, nil)
		}
		if err := platform.Uninstall(); err != nil {
			return err
		}
		fmt.Println("Removed from the Start menu. Your downloads and settings stay in place.")
		fmt.Println("Settings folder:", home)
		return nil
	case "extension":
		p, err := writeExtension(home)
		if err == nil {
			fmt.Println(p)
		}
		return err
	case "quit":
		if !c.alive() {
			return nil
		}
		return c.post("quit", nil, nil)
	}
	f, ok := map[string]func(*client, []string) error{"add": cmdAdd, "list": cmdList, "limit": cmdLimit, "probe": cmdProbe, "grab": cmdGrab,
		"tools": cmdTools, "unlock": cmdUnlock}[cmd]
	if !ok {
		switch cmd {
		case "pause", "resume", "start", "restart", "remove", "delete":
			f = func(c *client, a []string) error { return cmdDo(c, cmd, a) }
		default:
			return fmt.Errorf("unknown command %q. Try: dnd help", cmd)
		}
	}
	if err := c.start(); err != nil {
		return err
	}
	return f(c, args)
}

func writeExtension(home string) (string, error) {
	dir := filepath.Join(home, "chrome-extension")
	sub, _ := fs.Sub(extFiles, "extension")
	return dir, server.WriteFiles(sub, dir)
}

func serve(home string, window bool) error {
	unlock, ok := platform.Lock(filepath.Join(home, "lock"))
	if !ok {
		return errors.New("the app is running already")
	}
	defer unlock()
	m, err := engine.New(filepath.Join(home, "state.json"), platform.Downloads())
	if err != nil {
		return err
	}
	t := &tools.Tools{Dir: filepath.Join(home, "tools")}
	m.Tools, m.Power = t.Paths, platform.Power
	m.OnFinish = func(d engine.Download) {
		s := m.Settings()
		title, text := "Download finished", d.Name
		if d.Status == engine.Failed {
			title, text = "Download failed", d.Name+": "+d.Error
		} else if s.Scan {
			if err := platform.Scan(d.Path); err != nil {
				title, text = "Threat found", d.Name+": "+err.Error()
			}
		}
		if s.Notify || title == "Threat found" {
			platform.Notify(title, text)
		}
	}
	// The token stays the same between runs, so an open window goes on working.
	tokenFile := filepath.Join(home, "token")
	b, _ := os.ReadFile(tokenFile)
	token := strings.TrimSpace(string(b))
	if len(token) != 48 {
		token = server.NewToken()
		if err := os.WriteFile(tokenFile, []byte(token), 0o600); err != nil {
			return err
		}
	}
	l, port, err := server.Listen()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	web, _ := fs.Sub(webFiles, "web")
	s := &server.Server{M: m, T: t, Web: web, Version: version, ExtensionID: extensionID, Token: token, Port: port, Quit: stop,
		Extension: func() (string, error) {
			p, err := writeExtension(home)
			if err == nil {
				platform.ShowInFolder(filepath.Join(p, "manifest.json"))
			}
			return p, err
		}}
	s.Open = func() { platform.OpenWindow(s.URL()) }
	if err := os.WriteFile(filepath.Join(home, "port"), []byte(strconv.Itoa(port)), 0o600); err != nil {
		return err
	}
	platform.Register()
	writeExtension(home) // keeps an installed extension folder up to date
	h := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go h.Serve(l)
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	fmt.Println("Detect & Download is running. Press Ctrl+C to stop.")
	if window {
		s.Open()
	}
	platform.Tray(ctx, icon, s.Open, func() { m.All("pause") }, func() { m.All("resume") }, stop)
	stop()
	<-done
	h.Close()
	return nil
}

// client talks to the running app.
type client struct {
	home, base, token string
}

func (c *client) alive() bool {
	p, e1 := os.ReadFile(filepath.Join(c.home, "port"))
	t, e2 := os.ReadFile(filepath.Join(c.home, "token"))
	if e1 != nil || e2 != nil {
		return false
	}
	c.base, c.token = "http://127.0.0.1:"+strings.TrimSpace(string(p))+"/api/", strings.TrimSpace(string(t))
	return c.get("state", nil) == nil
}

func (c *client) start() error {
	if c.alive() {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	x := exec.Command(exe, "serve")
	platform.Detach(x)
	if err := x.Start(); err != nil {
		return err
	}
	x.Process.Release()
	for range 100 {
		time.Sleep(100 * time.Millisecond)
		if c.alive() {
			return nil
		}
	}
	return errors.New("the app did not start")
}

func (c *client) do(method, path string, in, out any) error {
	b, _ := json.Marshal(in)
	r, err := http.NewRequest(method, c.base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	r.Header.Set("X-DND-Token", c.token)
	h := &http.Client{Timeout: 3 * time.Minute, Transport: &http.Transport{Proxy: nil}}
	res, err := h.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err = io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode != 200 {
		var e struct{ Error string }
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return errors.New(res.Status)
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func (c *client) get(p string, out any) error { return c.do("GET", p, nil, out) }
func (c *client) post(p string, in, out any) error {
	if in == nil {
		in = struct{}{}
	}
	return c.do("POST", p, in, out)
}

func (c *client) snapshot() (engine.Snapshot, error) {
	var s engine.Snapshot
	return s, c.get("state", &s)
}

// parse accepts options before and after the addresses.
func parse(f *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for {
		if err := f.Parse(args); err != nil {
			return nil, err
		}
		if f.NArg() == 0 {
			return rest, nil
		}
		rest, args = append(rest, f.Arg(0)), f.Args()[1:]
	}
}

func speed(s string) (int64, error) {
	s = strings.ToUpper(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(s), "/s"), "B"))
	mul := 1.0
	for u, x := range map[string]float64{"K": 1 << 10, "M": 1 << 20, "G": 1 << 30} {
		if v, ok := strings.CutSuffix(s, u); ok {
			s, mul = v, x
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0, errors.New("write a speed like 500K or 2M")
	}
	return int64(v * mul), nil
}

func size(n int64) string {
	if n < 0 {
		return "?"
	}
	f, u := float64(n), 0
	for f >= 1024 && u < 4 {
		f, u = f/1024, u+1
	}
	if u == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", f, []string{"", "KB", "MB", "GB", "TB"}[u])
}

type headers map[string]string

func (h headers) String() string { return "" }
func (h headers) Set(s string) error {
	k, v, ok := strings.Cut(s, ":")
	if !ok {
		return errors.New(`write a header like "Name: value"`)
	}
	h[strings.TrimSpace(k)] = strings.TrimSpace(v)
	return nil
}

func cmdAdd(c *client, args []string) error {
	q := engine.Request{Headers: headers{}}
	var limit string
	var video, wait bool
	f := flag.NewFlagSet("add", flag.ContinueOnError)
	f.StringVar(&q.Name, "name", "", "file name")
	f.StringVar(&q.Dir, "dir", "", "folder")
	f.IntVar(&q.Connections, "connections", 0, "connections, 1 to 32")
	f.StringVar(&limit, "limit", "0", "speed limit, for example 500K")
	f.StringVar(&q.Queue, "queue", "", "queue name")
	f.StringVar(&q.Checksum, "checksum", "", "expected checksum")
	f.BoolVar(&video, "video", false, "the address is a video page")
	f.IntVar(&q.Height, "height", 0, "highest quality to get")
	f.BoolVar(&q.AudioOnly, "audio", false, "sound only")
	f.BoolVar(&q.Subtitles, "subs", false, "get subtitles")
	f.StringVar(&q.User, "user", "", "user name")
	f.StringVar(&q.Password, "password", "", "password")
	f.Var(headers(q.Headers), "header", "extra header")
	f.BoolVar(&q.Paused, "paused", false, "add without starting")
	f.BoolVar(&wait, "wait", false, "wait until done")
	urls, err := parse(f, args)
	if err != nil {
		return err
	}
	if len(urls) == 0 {
		return errors.New("give at least one address. Try: dnd help")
	}
	if q.SpeedLimit, err = speed(limit); err != nil {
		return err
	}
	if q.Dir != "" {
		if q.Dir, err = filepath.Abs(q.Dir); err != nil {
			return err
		}
	}
	if video {
		q.Kind = engine.KindSite
	}
	ids := map[string]bool{}
	for _, u := range urls {
		list, err := server.Expand(u)
		if err != nil {
			return err
		}
		for _, one := range list {
			q.URL = one
			var r struct{ ID string }
			if err := c.post("add", q, &r); err != nil {
				return err
			}
			ids[r.ID] = true
			if !wait {
				fmt.Println(r.ID, one)
			}
		}
	}
	if !wait {
		return nil
	}
	for {
		s, err := c.snapshot()
		if err != nil {
			return err
		}
		var done, total, sp int64
		busy, failed, line := 0, "", ""
		for _, d := range s.Downloads {
			if !ids[d.ID] {
				continue
			}
			done, total, sp = done+d.Done, total+max(d.Size, 0), sp+d.Speed
			switch d.Status {
			case engine.Completed:
				line += "\nSaved " + d.Path
			case engine.Failed:
				failed += "\n" + d.Name + ": " + d.Error
			case engine.Paused:
			default:
				busy++
			}
		}
		pct := ""
		if total > 0 {
			pct = fmt.Sprintf("%3d%%  ", done*100/total)
		}
		fmt.Printf("\r%s%s of %s  %s/s        ", pct, size(done), size(total), size(sp))
		if busy == 0 {
			fmt.Println(line)
			if failed != "" {
				return errors.New(strings.TrimSpace(failed))
			}
			return nil
		}
		time.Sleep(400 * time.Millisecond)
	}
}

func cmdList(c *client, args []string) error {
	s, err := c.snapshot()
	if err != nil {
		return err
	}
	if len(args) > 0 && strings.TrimLeft(args[0], "-") == "json" {
		b, _ := json.MarshalIndent(s.Downloads, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	for _, d := range s.Downloads {
		pct := "  ?"
		if d.Size > 0 {
			pct = fmt.Sprintf("%3d", d.Done*100/d.Size)
		}
		fmt.Printf("%s  %-11s %s%%  %9s  %s", d.ID, d.Status, pct, size(d.Size), d.Name)
		if d.Error != "" {
			fmt.Printf("  (%s)", d.Error)
		}
		fmt.Println()
	}
	return nil
}

func cmdDo(c *client, action string, ids []string) error {
	if len(ids) == 0 {
		return errors.New("give an id from: dnd list")
	}
	if ids[0] == "all" {
		if action != "pause" && action != "resume" {
			return errors.New(`"all" works with pause and resume`)
		}
		return c.post("all", map[string]string{"action": action}, nil)
	}
	s, err := c.snapshot()
	if err != nil {
		return err
	}
	for _, id := range ids {
		full := ""
		for _, d := range s.Downloads { // the first letters of an id are enough
			if strings.HasPrefix(d.ID, id) {
				if full != "" {
					return fmt.Errorf("%q fits more than one download", id)
				}
				full = d.ID
			}
		}
		if full == "" {
			return fmt.Errorf("no download has the id %q", id)
		}
		if err := c.post("do", map[string]string{"id": full, "action": action}, nil); err != nil {
			return err
		}
	}
	return nil
}

func cmdLimit(c *client, args []string) error {
	if len(args) != 1 {
		return errors.New("write a speed like 500K or 2M, or 0 for no limit")
	}
	v, err := speed(args[0])
	if err != nil {
		return err
	}
	var s struct{ Settings engine.Settings }
	if err := c.get("state", &s); err != nil {
		return err
	}
	s.Settings.SpeedLimit = v
	return c.post("settings", s.Settings, nil)
}

func cmdProbe(c *client, args []string) error {
	f := flag.NewFlagSet("probe", flag.ContinueOnError)
	video := f.Bool("video", false, "the address is a video page")
	urls, err := parse(f, args)
	if err != nil {
		return err
	}
	if len(urls) != 1 {
		return errors.New("give one address")
	}
	q := engine.Request{URL: urls[0]}
	if *video {
		q.Kind = engine.KindSite
	}
	var r struct {
		Name    string
		Size    *int64
		Heights []int
	}
	if err := c.post("probe", q, &r); err != nil {
		return err
	}
	fmt.Println(r.Name)
	if r.Size != nil {
		fmt.Println(size(*r.Size))
	}
	for _, h := range r.Heights {
		fmt.Printf("%dp\n", h)
	}
	return nil
}

func cmdGrab(c *client, args []string) error {
	f := flag.NewFlagSet("grab", flag.ContinueOnError)
	types := f.String("types", "", "file types, separated by commas")
	depth := f.Int("depth", 0, "how many pages deep")
	add := f.Bool("add", false, "download what it finds")
	urls, err := parse(f, args)
	if err != nil {
		return err
	}
	if len(urls) != 1 {
		return errors.New("give one page address")
	}
	var g engine.Grabbed
	if err := c.post("grab", map[string]any{"url": urls[0], "types": strings.Split(*types, ","), "depth": *depth, "sameHost": true}, &g); err != nil {
		return err
	}
	var list []string
	for _, l := range g.Links {
		fmt.Println(l.URL)
		list = append(list, l.URL)
	}
	if !*add || len(list) == 0 {
		return nil
	}
	var r struct{ Added int }
	if err := c.post("batch", map[string]any{"urls": list}, &r); err != nil {
		return err
	}
	fmt.Println("Added", r.Added)
	return nil
}

func cmdTools(c *client, _ []string) error {
	if err := c.post("tools", nil, nil); err != nil {
		return err
	}
	for {
		var s struct{ Tools tools.Status }
		if err := c.get("state", &s); err != nil {
			return err
		}
		if !s.Tools.Installing {
			fmt.Println()
			if s.Tools.Error != "" {
				return errors.New(s.Tools.Error)
			}
			fmt.Println("Ready. " + s.Tools.Hint)
			return nil
		}
		fmt.Printf("\r%-8s %3d%%", s.Tools.Step, s.Tools.Percent)
		time.Sleep(400 * time.Millisecond)
	}
}

func cmdUnlock(c *client, _ []string) error {
	b, _ := webFiles.ReadFile("web/author.json")
	var a struct{ Name, LinkedIn string }
	json.Unmarshal(b, &a)
	fmt.Printf("Follow %s on LinkedIn, then press Enter:\n%s\n", a.Name, a.LinkedIn)
	platform.OpenURL(a.LinkedIn)
	fmt.Scanln()
	if err := c.post("unlock", nil, nil); err != nil {
		return err
	}
	fmt.Println("Unlocked. Thank you!")
	return nil
}
