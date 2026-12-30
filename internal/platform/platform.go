// Package platform holds what differs between operating systems: windows,
// folders, notifications, start-up and power.
package platform

import (
	"os"
	"os/exec"
	"path/filepath"
)

const (
	AppName = "Detect & Download"
	Dir     = "DetectAndDownload"
	Scheme  = "detect-download"
)

// Home is where settings live. DND_HOME moves it, for tests and portable use.
func Home() (string, error) {
	h := os.Getenv("DND_HOME")
	if h == "" {
		c, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		h = filepath.Join(c, Dir)
	}
	return h, os.MkdirAll(h, 0o700)
}

// appWindow opens url in a browser window without tabs or address bar.
func appWindow(browsers []string, url string) bool {
	for _, b := range browsers {
		if b == "" {
			continue
		}
		p, err := exec.LookPath(b)
		if err != nil {
			continue
		}
		c := exec.Command(p, "--app="+url, "--window-size=1180,780")
		if c.Start() == nil {
			go c.Wait()
			return true
		}
	}
	return false
}
