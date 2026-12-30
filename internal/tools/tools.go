// Package tools finds and installs yt-dlp, FFmpeg and Deno, which handle video
// pages. They come from their official GitHub releases, and each file is
// compared with the checksum that its project publishes.
package tools

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

type Status struct {
	YtDlp      string `json:"ytdlp"`
	FFmpeg     string `json:"ffmpeg"`
	Deno       string `json:"deno"`
	Installing bool   `json:"installing"`
	Step       string `json:"step"`
	Percent    int    `json:"percent"`
	Error      string `json:"error"`
	Hint       string `json:"hint"`
}

type Tools struct {
	Dir string
	mu  sync.Mutex
	st  Status
}

func (t *Tools) find(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	p := filepath.Join(t.Dir, name)
	if _, err := os.Stat(p); err == nil {
		return p
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}

func (t *Tools) Paths() (ytdlp, ffmpeg, deno string) {
	return t.find("yt-dlp"), t.find("ffmpeg"), t.find("deno")
}

func (t *Tools) Status() Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.st
	s.YtDlp, s.FFmpeg, s.Deno = t.Paths()
	if s.FFmpeg == "" && runtime.GOOS != "windows" {
		s.Hint = map[string]string{"darwin": "Install FFmpeg with: brew install ffmpeg"}[runtime.GOOS]
		if s.Hint == "" {
			s.Hint = "Install FFmpeg with your package manager, for example: sudo apt install ffmpeg"
		}
	}
	return s
}

type item struct{ name, url, sums, asset string }

func plan() []item {
	const gh = "https://github.com/"
	arm := runtime.GOARCH == "arm64"
	y := gh + "yt-dlp/yt-dlp/releases/latest/download/"
	d := gh + "denoland/deno/releases/latest/download/"
	cpu := "x86_64"
	if arm {
		cpu = "aarch64"
	}
	yt := func(a string) item { return item{"yt-dlp", y + a, y + "SHA2-256SUMS", a} }
	dn := func(a string) item { return item{"deno", d + a, d + a + ".sha256sum", a} }
	switch runtime.GOOS {
	case "windows":
		f := gh + "yt-dlp/FFmpeg-Builds/releases/latest/download/"
		a, z := "ffmpeg-master-latest-win64-gpl.zip", "yt-dlp.exe"
		if arm {
			a, z = "ffmpeg-master-latest-winarm64-gpl.zip", "yt-dlp_arm64.exe"
		}
		return []item{yt(z), dn(cpu2(cpu) + "-pc-windows-msvc.zip"), {"ffmpeg", f + a, f + "checksums.sha256", a}}
	case "darwin":
		return []item{yt("yt-dlp_macos"), dn(cpu2(cpu) + "-apple-darwin.zip")}
	}
	a := "yt-dlp_linux"
	if arm {
		a += "_aarch64"
	}
	return []item{yt(a), dn(cpu2(cpu) + "-unknown-linux-gnu.zip")}
}

func cpu2(c string) string { return "deno-" + c }

// Install downloads the newest versions in the background.
func (t *Tools) Install() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.st.Installing {
		return errors.New("the video tools are being installed already")
	}
	t.st = Status{Installing: true}
	go func() {
		err := t.install()
		t.mu.Lock()
		defer t.mu.Unlock()
		t.st = Status{}
		if err != nil {
			t.st.Error = err.Error()
		}
	}()
	return nil
}

func (t *Tools) step(name string, pct int) {
	t.mu.Lock()
	t.st.Step, t.st.Percent = name, pct
	t.mu.Unlock()
}

var client = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: time.Minute, TLSHandshakeTimeout: 20 * time.Second}}

func get(url string) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	r, err := client.Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	context.AfterFunc(ctx, cancel)
	if r.StatusCode != 200 {
		r.Body.Close()
		cancel()
		return nil, fmt.Errorf("%s answered %s", path.Base(url), r.Status)
	}
	return r, nil
}

var digest = regexp.MustCompile(`(?i)\b[0-9a-f]{64}\b`)

// sumFor finds the checksum of asset in a list, or the only one in the file.
func sumFor(text, asset string) string {
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			return strings.ToLower(f[0])
		}
	}
	if all := digest.FindAllString(text, -1); len(all) == 1 {
		return strings.ToLower(all[0])
	}
	return ""
}

func (t *Tools) install() error {
	if err := os.MkdirAll(t.Dir, 0o755); err != nil {
		return err
	}
	for _, it := range plan() {
		if err := t.one(it); err != nil {
			return fmt.Errorf("could not install %s: %w", it.name, err)
		}
	}
	return nil
}

func (t *Tools) one(it item) error {
	t.step(it.name, 0)
	r, err := get(it.sums)
	if err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	r.Body.Close()
	if err != nil {
		return err
	}
	want := sumFor(string(b), it.asset)
	if want == "" {
		return errors.New("its checksum was not published")
	}
	if r, err = get(it.url); err != nil {
		return err
	}
	defer r.Body.Close()
	f, err := os.CreateTemp(t.Dir, "new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	h := sha256.New()
	var n int64
	buf := make([]byte, 256<<10)
	for {
		k, err := r.Body.Read(buf)
		if _, e := f.Write(buf[:k]); e != nil {
			return e
		}
		h.Write(buf[:k])
		n += int64(k)
		if r.ContentLength > 0 {
			t.step(it.name, int(n*100/r.ContentLength))
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return errors.New("the checksum does not match")
	}
	if !strings.HasSuffix(it.asset, ".zip") {
		f.Close()
		return t.place(f.Name(), it.name)
	}
	z, err := zip.NewReader(f, n)
	if err != nil {
		return err
	}
	found := false
	for _, e := range z.File {
		base := strings.TrimSuffix(path.Base(e.Name), ".exe")
		if e.FileInfo().IsDir() || (base != it.name && !(it.name == "ffmpeg" && base == "ffprobe")) {
			continue
		}
		in, err := e.Open()
		if err != nil {
			return err
		}
		out, err := os.CreateTemp(t.Dir, "new-*")
		if err != nil {
			in.Close()
			return err
		}
		_, err = io.Copy(out, in)
		in.Close()
		out.Close()
		if err == nil {
			err = t.place(out.Name(), base)
		}
		os.Remove(out.Name())
		if err != nil {
			return err
		}
		found = found || base == it.name
	}
	if !found {
		return errors.New("the archive does not hold the program")
	}
	return nil
}

func (t *Tools) place(from, name string) error {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.Chmod(from, 0o755); err != nil {
		return err
	}
	to := filepath.Join(t.Dir, name)
	os.Remove(to + ".old")
	os.Rename(to, to+".old") // a program in use can be moved but not replaced
	if err := os.Rename(from, to); err != nil {
		os.Rename(to+".old", to)
		return err
	}
	os.Remove(to + ".old")
	return nil
}
