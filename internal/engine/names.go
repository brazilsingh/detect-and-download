package engine

import (
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

var reserved = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true}

// CleanName turns text from a server or a web page into a file name that is
// safe on every system. It never returns a path.
func CleanName(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		switch {
		case strings.ContainsRune(`<>:"/\|?*`, r):
			return '_'
		case unicode.IsControl(r), r == 0x202e, r == 0x202d, r == 0x200e, r == 0x200f:
			return -1 // direction marks can disguise "exe" as another type
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, ". ")
	s = strings.TrimRight(s, ". ")
	if s == "" {
		return "download"
	}
	ext := filepath.Ext(s)
	if len(ext) > 12 {
		ext = ""
	}
	base := strings.TrimSuffix(s, ext)
	if stem, _, _ := strings.Cut(base, "."); reserved[strings.ToUpper(strings.TrimSpace(stem))] {
		base = "_" + base
	}
	for len(base) > 180 {
		_, n := utf8.DecodeLastRuneInString(base)
		base = base[:len(base)-n]
	}
	return strings.TrimRight(base, ". ") + ext
}

var typeExt = map[string]string{
	"video/mp4": ".mp4", "video/webm": ".webm", "video/x-matroska": ".mkv", "video/quicktime": ".mov", "video/x-flv": ".flv",
	"audio/mpeg": ".mp3", "audio/mp4": ".m4a", "audio/ogg": ".ogg", "audio/wav": ".wav", "audio/flac": ".flac", "audio/webm": ".weba",
	"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp", "image/svg+xml": ".svg",
	"application/pdf": ".pdf", "application/zip": ".zip", "application/x-7z-compressed": ".7z", "application/x-rar-compressed": ".rar",
	"application/vnd.rar": ".rar", "application/gzip": ".gz", "application/json": ".json", "text/html": ".html", "text/plain": ".txt", "text/csv": ".csv",
	"application/x-msdownload": ".exe", "application/vnd.android.package-archive": ".apk",
}

// NameFrom picks a file name from the response, then from the URL.
func NameFrom(h http.Header, u *url.URL) string {
	name := ""
	if cd := h.Get("Content-Disposition"); cd != "" {
		if _, p, err := mime.ParseMediaType(cd); err == nil {
			name = p["filename"]
		} else if _, after, ok := strings.Cut(cd, "filename="); ok {
			name = strings.Trim(strings.SplitN(after, ";", 2)[0], `" `)
		}
		if i := strings.LastIndexAny(name, `/\`); i >= 0 {
			name = name[i+1:]
		}
	}
	if name == "" && u != nil {
		if b := path.Base(u.Path); b != "/" && b != "." {
			name = b
		} else {
			name = u.Hostname()
			ct, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
			if e := typeExt[ct]; e != "" {
				return CleanName(name + e)
			}
		}
	}
	name = CleanName(name)
	if filepath.Ext(name) == "" {
		ct, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
		name += typeExt[ct]
	}
	return name
}

// Category sorts a file into a folder by its extension.
func Category(name string) string {
	e := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	for _, c := range []struct{ name, exts string }{
		{"Video", "mp4 mkv webm avi mov wmv flv m4v mpg mpeg 3gp ts m2ts ogv m3u8 mpd"},
		{"Music", "mp3 m4a flac wav aac ogg opus wma weba aiff"},
		{"Documents", "pdf doc docx xls xlsx ppt pptx txt csv epub mobi odt ods odp rtf md"},
		{"Compressed", "zip rar 7z tar gz bz2 xz zst tgz iso cab"},
		{"Programs", "exe msi apk dmg pkg deb rpm appimage msix jar"},
		{"Images", "jpg jpeg png gif webp svg bmp tiff heic avif psd"},
	} {
		for _, x := range strings.Fields(c.exts) {
			if x == e {
				return c.name
			}
		}
	}
	return "Other"
}

// freePath returns a path in dir that no file uses, adding (1), (2)...
func freePath(dir, name string) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	p := filepath.Join(dir, name)
	for i := 1; ; i++ {
		if _, err := os.Lstat(p); os.IsNotExist(err) {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
	}
}
