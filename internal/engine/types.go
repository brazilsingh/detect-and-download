// Package engine downloads files over many connections, keeps the queue, and
// remembers everything between runs.
package engine

import (
	"errors"
	"time"
)

const (
	Queued     = "queued"
	Running    = "downloading"
	Processing = "processing"
	Paused     = "paused"
	Completed  = "completed"
	Failed     = "failed"

	KindFile = "file" // http, https or ftp
	KindHLS  = "hls"  // m3u8 stream
	KindSite = "site" // web page or DASH stream, handled by yt-dlp
)

var (
	ErrLocked  = errors.New("locked: open the app and follow the author on LinkedIn to unlock it")
	ErrChanged = errors.New("the server sent something else than the file we started: the link has expired or the file changed. Use Refresh link, or Restart")
	ErrDRM     = errors.New("this video is protected by DRM and can't be downloaded")
)

// Segment is one byte range [Start, End). Pos is the next byte to fetch.
type Segment struct {
	Start int64 `json:"start"`
	Pos   int64 `json:"pos"`
	End   int64 `json:"end"` // -1 while the size is unknown
	busy  bool
}

type Cookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Secure   bool    `json:"secure"`
	HostOnly bool    `json:"hostOnly"`
	Expires  float64 `json:"expirationDate"`
}

// Request is what a person, the extension or the command line asks for.
type Request struct {
	URL         string            `json:"url"`
	Kind        string            `json:"kind"`
	Name        string            `json:"name"`
	Dir         string            `json:"dir"`
	PageURL     string            `json:"pageUrl"`
	Headers     map[string]string `json:"headers"`
	Cookies     []Cookie          `json:"cookies"`
	User        string            `json:"user"`
	Password    string            `json:"password"`
	Connections int               `json:"connections"`
	SpeedLimit  int64             `json:"speedLimit"`
	Checksum    string            `json:"checksum"`
	Queue       string            `json:"queue"`
	Height      int               `json:"height"` // 0 = highest
	AudioOnly   bool              `json:"audioOnly"`
	Subtitles   bool              `json:"subtitles"`
	Paused      bool              `json:"paused"`
	AllowDup    bool              `json:"allowDuplicate"`
}

type Download struct {
	ID          string            `json:"id"`
	URL         string            `json:"url"`
	Kind        string            `json:"kind"`
	Name        string            `json:"name"`
	Named       bool              `json:"named"` // the person chose the name
	Dir         string            `json:"dir"`
	AutoDir     bool              `json:"autoDir"`
	Path        string            `json:"path"` // finished file
	Part        string            `json:"part"`
	Category    string            `json:"category"`
	PageURL     string            `json:"pageUrl,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Cookies     []Cookie          `json:"cookies,omitempty"`
	Status      string            `json:"status"`
	Error       string            `json:"error,omitempty"`
	Note        string            `json:"note,omitempty"`
	Size        int64             `json:"size"` // -1 unknown
	Done        int64             `json:"done"`
	Resumable   bool              `json:"resumable"`
	Connections int               `json:"connections"`
	SpeedLimit  int64             `json:"speedLimit"`
	Checksum    string            `json:"checksum,omitempty"`
	Verified    bool              `json:"verified"`
	Queue       string            `json:"queue"`
	Order       int64             `json:"order"`
	Force       bool              `json:"force"` // start outside the schedule
	Height      int               `json:"height,omitempty"`
	AudioOnly   bool              `json:"audioOnly,omitempty"`
	Subtitles   bool              `json:"subtitles,omitempty"`
	ETag        string            `json:"etag,omitempty"`
	Modified    string            `json:"modified,omitempty"`
	Segments    []*Segment        `json:"segments,omitempty"`
	Created     time.Time         `json:"created"`
	Finished    time.Time         `json:"finished,omitzero"`

	Speed  int64 `json:"speed"`
	Active int   `json:"active"` // open connections
	ETA    int64 `json:"eta"`    // seconds, -1 unknown
}

type Queue struct {
	Name          string `json:"name"`
	MaxConcurrent int    `json:"maxConcurrent"`
	Scheduled     bool   `json:"scheduled"`
	Start         string `json:"start"` // "23:00"
	Stop          string `json:"stop"`
	Days          []int  `json:"days"` // 0 = Sunday; empty = every day
}

type Settings struct {
	Dir          string  `json:"dir"`
	ByCategory   bool    `json:"byCategory"`
	Connections  int     `json:"connections"`
	SpeedLimit   int64   `json:"speedLimit"` // bytes per second
	QuotaMB      int64   `json:"quotaMB"`
	QuotaHours   int     `json:"quotaHours"`
	Retries      int     `json:"retries"`
	Proxy        string  `json:"proxy"` // "", "none" or a URL
	UserAgent    string  `json:"userAgent"`
	Queues       []Queue `json:"queues"`
	Theme        string  `json:"theme"` // auto, light, dark
	Notify       bool    `json:"notify"`
	Scan         bool    `json:"scan"`      // Microsoft Defender, Windows only
	AutoStart    bool    `json:"autoStart"` // start with Windows
	WhenDone     string  `json:"whenDone"`  // "", sleep, shutdown (cleared after use)
	ExtensionIDs string  `json:"extensionIds"`
	Unlocked     bool    `json:"unlocked"`
}

func DefaultSettings(dir string) Settings {
	return Settings{Dir: dir, ByCategory: true, Connections: 16, QuotaHours: 1, Retries: 10, Theme: "auto", Notify: true,
		UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36",
		Queues:    []Queue{{Name: "Main", MaxConcurrent: 4, Start: "23:00", Stop: "07:00"}}}
}
