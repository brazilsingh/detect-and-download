//go:build !windows

package platform

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
)

func Downloads() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Downloads")
}

func opener() string {
	if runtime.GOOS == "darwin" {
		return "open"
	}
	return "xdg-open"
}

func start(name string, args ...string) error {
	c := exec.Command(name, args...)
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

func OpenWindow(url string) error {
	if appWindow([]string{os.Getenv("DND_BROWSER"), "google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "brave-browser",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"}, url) {
		return nil
	}
	return start(opener(), url)
}

func OpenURL(url string) error { return start(opener(), url) }

func OpenFile(path string) error { return start(opener(), path) }

func ShowInFolder(path string) error {
	if runtime.GOOS == "darwin" {
		return start("open", "-R", path)
	}
	return start("xdg-open", filepath.Dir(path))
}

func PickFolder() (string, error) {
	c := exec.Command("zenity", "--file-selection", "--directory")
	if runtime.GOOS == "darwin" {
		c = exec.Command("osascript", "-e", "POSIX path of (choose folder)")
	}
	b, err := c.Output()
	if err != nil {
		return "", errors.New("type the folder path instead")
	}
	return filepath.Clean(string(b[:max(0, len(b)-1)])), nil
}

func Notify(title, text string) {
	if runtime.GOOS == "darwin" {
		exec.Command("osascript", "-e", "on run a", "-e", "display notification (item 2 of a) with title (item 1 of a)", "-e", "end run", title, text).Run()
		return
	}
	exec.Command("notify-send", "--app-name="+AppName, "--", title, text).Run()
}

func Power(kind string) {
	c := map[string][]string{"sleep": {"systemctl", "suspend"}, "shutdown": {"systemctl", "poweroff"}}[kind]
	if runtime.GOOS == "darwin" {
		c = map[string][]string{"sleep": {"pmset", "sleepnow"}, "shutdown": {"osascript", "-e", `tell app "System Events" to shut down`}}[kind]
	}
	if c != nil {
		exec.Command(c[0], c[1:]...).Run()
	}
}

func Scan(string) error { return errors.New("scanning works on Windows only") }

func AutoStart(bool) error { return nil }

func Register() error { return nil }

func Install() (string, error) {
	return "", errors.New("on this system, put the program in a folder on your PATH, for example ~/.local/bin")
}

func Uninstall() error { return errors.New("delete the program file to remove it") }

func Detach(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// Tray runs until ctx ends.
func Tray(ctx context.Context, icon []byte, open func(), pause, resume func(), quit func()) {
	<-ctx.Done()
}

// Lock makes sure that only one copy of the app uses a settings folder.
func Lock(path string) (func(), bool) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, false
	}
	return func() { f.Close() }, true
}
