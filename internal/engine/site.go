package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var errNoTools = permanent{errors.New("this page needs the video tools. Open Settings and choose Install video tools, then resume")}

type SiteInfo struct {
	Title     string `json:"title"`
	Thumbnail string `json:"thumbnail"`
	Duration  int64  `json:"duration"`
	Heights   []int  `json:"heights"`
}

func (m *Manager) siteArgs(d *Download, dir string) (args []string, clean func(), err error) {
	ytdlp, ffmpeg, deno := m.Tools()
	if ytdlp == "" {
		return nil, nil, errNoTools
	}
	u, err := url.Parse(d.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, nil, permanent{errors.New("only http and https pages work here")}
	}
	args = []string{ytdlp, "--ignore-config", "--no-playlist", "--no-warnings", "--no-colors", "--encoding", "utf-8", "--socket-timeout", "30"}
	if ffmpeg != "" {
		args = append(args, "--ffmpeg-location", ffmpeg)
	}
	if deno != "" {
		args = append(args, "--js-runtimes", "deno:"+deno)
	}
	s := m.Settings()
	if s.Proxy != "" && s.Proxy != "none" {
		args = append(args, "--proxy", s.Proxy)
	}
	if d.PageURL != "" && d.PageURL != d.URL {
		args = append(args, "--referer", d.PageURL)
	}
	clean = func() {}
	if len(d.Cookies) > 0 {
		f, err := os.CreateTemp(dir, "c*.txt") // CreateTemp makes it private (0600)
		if err != nil {
			return nil, nil, permanent{err}
		}
		fmt.Fprintln(f, "# Netscape HTTP Cookie File")
		yn := map[bool]string{true: "TRUE", false: "FALSE"}
		for _, c := range d.Cookies {
			if strings.ContainsAny(c.Name+c.Value+c.Domain+c.Path, "\t\r\n") {
				continue
			}
			fmt.Fprintf(f, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", c.Domain, yn[!c.HostOnly], c.Path, yn[c.Secure], int64(c.Expires), c.Name, c.Value)
		}
		f.Close()
		args = append(args, "--cookies", f.Name())
		clean = func() { os.Remove(f.Name()) }
	}
	return args, clean, nil
}

// Probe asks yt-dlp which qualities a page offers.
func (m *Manager) Probe(ctx context.Context, d *Download) (*SiteInfo, error) {
	args, clean, err := m.siteArgs(d, os.TempDir())
	if err != nil {
		return nil, err
	}
	defer clean()
	cmd := exec.CommandContext(ctx, args[0], append(args[1:], "--dump-json", "--", d.URL)...)
	quiet(cmd)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, siteError(stderr.String(), err)
	}
	var v struct {
		Title, Thumbnail string
		Duration         float64
		Formats          []struct {
			Height int
			Vcodec string
		}
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, errors.New("no video was found on this page")
	}
	info := &SiteInfo{Title: v.Title, Thumbnail: v.Thumbnail, Duration: int64(v.Duration)}
	seen := map[int]bool{}
	for _, f := range v.Formats {
		if f.Height > 0 && f.Vcodec != "none" && !seen[f.Height] {
			seen[f.Height] = true
			info.Heights = append(info.Heights, f.Height)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(info.Heights)))
	return info, nil
}

func siteError(text string, err error) error {
	for _, l := range strings.Split(text, "\n") {
		if msg, ok := strings.CutPrefix(strings.TrimSpace(l), "ERROR:"); ok {
			if strings.Contains(strings.ToUpper(msg), "DRM") {
				return permanent{ErrDRM}
			}
			msg, _, _ = strings.Cut(msg, "; please report this issue")
			return permanent{errors.New(strings.TrimSpace(msg))}
		}
	}
	return permanent{fmt.Errorf("the video tool stopped: %w", err)}
}

func (j *fileJob) runSite(ctx context.Context) error {
	d, m := j.d, j.m
	m.mu.Lock()
	var err error
	if d.Part == "" {
		if d.Name == "" {
			d.Name = "video.mp4"
		}
		err = m.place(d)
	}
	work := d.Part + ".pieces"
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		return permanent{err}
	}
	args, clean, err := m.siteArgs(d, os.TempDir())
	if err != nil {
		return err
	}
	defer clean()
	_, ffmpeg, _ := m.Tools()
	args = append(args, "--newline", "--progress", "--continue", "--retries", strconv.Itoa(m.retries()),
		"--concurrent-fragments", strconv.Itoa(max(1, min(d.Connections, 16))),
		"--progress-template", "download:DND|%(progress.downloaded_bytes)s|%(progress.total_bytes)s|%(progress.total_bytes_estimate)s|%(progress.filename)s",
		"--progress-template", "postprocess:DNDPOST",
		"--output", filepath.Join(work, "%(title).150B.%(ext)s"))
	h := ""
	if d.Height > 0 {
		h = fmt.Sprintf("[height<=%d]", d.Height)
	}
	switch {
	case d.AudioOnly && ffmpeg != "":
		args = append(args, "--format", "ba/b", "--extract-audio", "--audio-format", "mp3", "--audio-quality", "0")
	case d.AudioOnly:
		args = append(args, "--format", "ba[ext=m4a]/ba/b")
	case ffmpeg == "": // without ffmpeg only files that hold both can be used
		args = append(args, "--format", "b"+h+"/b")
	default:
		args = append(args, "--format", "bv*"+h+"+ba/b"+h+"/bv*+ba/b", "--merge-output-format", "mp4/mkv", "--embed-metadata")
	}
	if d.Subtitles {
		args = append(args, "--write-subs", "--sub-langs", "all,-live_chat")
		if ffmpeg != "" {
			args = append(args, "--embed-subs")
		}
	}
	if lim := m.siteLimit(d); lim > 0 {
		args = append(args, "--limit-rate", strconv.FormatInt(lim, 10))
	}
	args = append(args, "--", d.URL)
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	quiet(cmd)
	killTree(cmd)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return permanent{err}
	}
	j.mu.Lock()
	j.active = 1
	j.mu.Unlock()
	m.mu.Lock()
	d.Resumable = true
	m.mu.Unlock()
	num := func(s string) int64 { f, _ := strconv.ParseFloat(s, 64); return int64(f) }
	var before, cur, total int64 // picture and sound arrive one after the other
	file := ""
	sc := bufio.NewScanner(pipe)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(l, "DNDPOST") || strings.HasPrefix(l, "[Merger]") || strings.HasPrefix(l, "[ExtractAudio]") {
			m.setStatus(d, Processing)
			continue
		}
		p := strings.SplitN(l, "|", 5)
		if p[0] != "DND" || len(p) < 5 {
			continue
		}
		if p[4] != file {
			before, cur, total = before+cur, 0, 0
			file = p[4]
			name := CleanName(filepath.Base(file))
			m.mu.Lock()
			if !d.Named {
				d.Name = name
			}
			m.mu.Unlock()
		}
		cur = num(p[1])
		if t := num(p[2]); t > 0 {
			total = t
		} else if t := num(p[3]); t > 0 {
			total = t
		}
		j.bytes.Store(before + cur)
		m.mu.Lock()
		if total > 0 {
			d.Size = before + max(total, cur)
		}
		if d.Status != Running {
			d.Status = Running
		}
		m.mu.Unlock()
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return siteError(stderr.String(), err)
	}
	// The largest file is the video; the others are subtitles.
	type made struct {
		path string
		size int64
	}
	var files []made
	filepath.WalkDir(work, func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() && !strings.HasSuffix(p, ".part") && !strings.HasSuffix(p, ".ytdl") {
			if st, err := e.Info(); err == nil {
				files = append(files, made{p, st.Size()})
			}
		}
		return nil
	})
	if len(files) == 0 {
		return permanent{errors.New("no video was found on this page")}
	}
	sort.Slice(files, func(a, b int) bool { return files[a].size > files[b].size })
	m.mu.Lock()
	ext := filepath.Ext(files[0].path)
	if d.Named {
		d.Name = strings.TrimSuffix(d.Name, filepath.Ext(d.Name)) + ext
	} else {
		d.Name = CleanName(filepath.Base(files[0].path))
	}
	d.Size = files[0].size
	dir, part := d.Dir, d.Part
	m.mu.Unlock()
	j.bytes.Store(files[0].size)
	for _, f := range files[1:] {
		os.Rename(f.path, freePath(dir, CleanName(filepath.Base(f.path))))
	}
	if err := os.Rename(files[0].path, part); err != nil {
		return permanent{err}
	}
	os.RemoveAll(work)
	return nil
}
