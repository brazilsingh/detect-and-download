package engine

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"
)

type FileInfo struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Resumable bool   `json:"resumable"`
	Type      string `json:"type"`
}

// Head learns about a file from the start of a normal download, because many
// servers answer HEAD requests wrongly.
func (m *Manager) Head(ctx context.Context, d *Download) (*FileInfo, error) {
	i := &FileInfo{Kind: d.Kind, Name: d.Name, Size: -1}
	if strings.HasPrefix(d.URL, "ftp:") {
		return i, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	j := &fileJob{m: m, d: d}
	r, err := j.request(ctx, 0, 0)
	if err != nil {
		return nil, errors.New(friendly(err))
	}
	defer r.Body.Close()
	if r.StatusCode >= 300 && r.StatusCode != 416 {
		return nil, statusError(r)
	}
	i.Size = r.ContentLength
	if _, n, ok := contentRange(r.Header.Get("Content-Range")); ok && r.StatusCode == 206 {
		i.Size, i.Resumable = n, n > 0
	}
	i.Type, _, _ = strings.Cut(r.Header.Get("Content-Type"), ";")
	if !d.Named {
		i.Name = NameFrom(r.Header, r.Request.URL)
	}
	return i, nil
}

type Link struct {
	URL      string `json:"url"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

type Grabbed struct {
	Links []Link `json:"links"`
	Pages int    `json:"pages"`
}

const maxPages, maxLinks = 60, 5000

// Grab follows links from a page and lists the files it finds.
func (m *Manager) Grab(ctx context.Context, start string, types []string, depth int, sameHost bool) (*Grabbed, error) {
	want := map[string]bool{}
	for _, t := range types {
		if t = strings.ToLower(strings.Trim(t, " .")); t != "" {
			want[t] = true
		}
	}
	type page struct {
		url   string
		depth int
	}
	out := &Grabbed{Links: []Link{}}
	first, _ := url.Parse(start)
	todo, seen := []page{{start, 0}}, map[string]bool{start: true}
	for len(todo) > 0 && out.Pages < maxPages && len(out.Links) < maxLinks && ctx.Err() == nil {
		p := todo[0]
		todo = todo[1:]
		if p.depth > 0 {
			pause(ctx, -1) // be polite to the site
		}
		b, base, err := m.get(ctx, &Download{URL: p.url}, piece{url: p.url}, 8<<20, nil)
		if err != nil {
			if out.Pages == 0 {
				return nil, errors.New(friendly(err))
			}
			continue
		}
		out.Pages++
		doc, err := html.Parse(bytes.NewReader(b))
		if err != nil {
			continue
		}
		for n := range doc.Descendants() {
			if n.Type != html.ElementNode {
				continue
			}
			if n.Data == "base" {
				for _, a := range n.Attr {
					if u, err := base.Parse(a.Val); a.Key == "href" && err == nil {
						base = u
					}
				}
			}
			for _, ref := range refs(n) {
				s := resolve(base, strings.TrimSpace(ref))
				s, _, _ = strings.Cut(s, "#")
				if s == "" || seen[s] {
					continue
				}
				seen[s] = true
				u, _ := url.Parse(s)
				ext := strings.ToLower(strings.TrimPrefix(path.Ext(u.Path), "."))
				isPage := slices.Contains([]string{"", "html", "htm", "php", "asp", "aspx", "jsp"}, ext)
				if want[ext] || (len(want) == 0 && !isPage && Category("x."+ext) != "Other") {
					if len(out.Links) < maxLinks {
						name := NameFrom(nil, u)
						out.Links = append(out.Links, Link{s, name, Category(name)})
					}
				} else if n.Data == "a" && isPage && p.depth < depth && (!sameHost || u.Host == first.Host) {
					todo = append(todo, page{s, p.depth + 1})
				}
			}
		}
	}
	return out, nil
}

func refs(n *html.Node) (out []string) {
	for _, a := range n.Attr {
		switch a.Key {
		case "href", "src", "data-src", "poster":
			out = append(out, a.Val)
		case "srcset":
			for _, p := range strings.Split(a.Val, ",") {
				if f := strings.Fields(p); len(f) > 0 {
					out = append(out, f[0])
				}
			}
		}
	}
	return out
}
