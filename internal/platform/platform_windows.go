package platform

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func hidden(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return c
}

// powershell runs a fixed script. Values go in as environment variables, never
// as part of the script, so a file name can't become a command.
func powershell(script string, env ...string) *exec.Cmd {
	c := hidden(filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-STA", "-Command", script)
	c.Env = append(os.Environ(), env...)
	return c
}

func Downloads() string {
	if p, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0); err == nil {
		return p
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Downloads")
}

func shell(file string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	p, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, p, nil, nil, windows.SW_SHOWNORMAL)
}

func OpenWindow(url string) error {
	var list []string
	for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
		if root != "" {
			list = append(list, filepath.Join(root, `Microsoft\Edge\Application\msedge.exe`), filepath.Join(root, `Google\Chrome\Application\chrome.exe`))
		}
	}
	if appWindow(append([]string{os.Getenv("DND_BROWSER")}, list...), url) {
		return nil
	}
	return shell(url)
}

func OpenURL(url string) error   { return shell(url) }
func OpenFile(path string) error { return shell(path) }

func ShowInFolder(path string) error {
	c := exec.Command("explorer.exe")
	// Explorer reads its own command line, so the path must be quoted this way.
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

func PickFolder() (string, error) {
	b, err := powershell(`[Console]::OutputEncoding=[Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
$f=New-Object System.Windows.Forms.Form -Property @{TopMost=$true}
$d=New-Object System.Windows.Forms.FolderBrowserDialog
if($d.ShowDialog($f) -eq 'OK'){$d.SelectedPath}`).Output()
	p := strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff"))
	if err != nil {
		return "", errors.New("type the folder path instead")
	}
	return p, nil
}

func Notify(title, text string) {
	powershell(`$ErrorActionPreference='Stop'
[void][Windows.UI.Notifications.ToastNotificationManager,Windows.UI.Notifications,ContentType=WindowsRuntime]
$x=[Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$t=$x.GetElementsByTagName('text')
[void]$t.Item(0).AppendChild($x.CreateTextNode($env:DND_TITLE))
[void]$t.Item(1).AppendChild($x.CreateTextNode($env:DND_TEXT))
$id='{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe'
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($id).Show([Windows.UI.Notifications.ToastNotification]::new($x))`,
		"DND_TITLE="+title, "DND_TEXT="+text).Run()
}

func Power(kind string) {
	switch kind {
	case "shutdown":
		hidden("shutdown.exe", "/s", "/t", "30").Run()
	case "sleep":
		hidden("rundll32.exe", "powrprof.dll,SetSuspendState", "0,1,0").Run()
	}
}

// Scan checks one file with Microsoft Defender. Exit code 2 means a threat.
func Scan(path string) error {
	exe := filepath.Join(os.Getenv("ProgramFiles"), `Windows Defender\MpCmdRun.exe`)
	err := hidden(exe, "-Scan", "-ScanType", "3", "-File", path).Run()
	var e *exec.ExitError
	if errors.As(err, &e) && e.ExitCode() == 2 {
		return errors.New("Microsoft Defender found a threat in this file")
	}
	return nil
}

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func AutoStart(on bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue(Dir); err != nil && err != registry.ErrNotExist {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(Dir, `"`+windowed(exe)+`" serve`)
}

// windowed names the build without a console, if it is next to this one.
func windowed(exe string) string {
	p := filepath.Join(filepath.Dir(exe), Dir+".exe")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return exe
}

const classKey = `Software\Classes\` + Scheme

// Register lets the extension start the app through detect-download: links.
func Register() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	for path, v := range map[string][2]string{classKey: {"", "URL:" + AppName}, classKey + `\shell\open\command`: {"", `"` + windowed(exe) + `" protocol "%1"`}} {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
		if err != nil {
			return err
		}
		err = k.SetStringValue(v[0], v[1])
		if path == classKey && err == nil {
			err = k.SetStringValue("URL Protocol", "")
		}
		k.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func target() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", Dir) }

func link() string {
	return filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`, AppName+".lnk")
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Install copies the programs for this user and adds a Start menu entry. It
// needs no administrator rights.
func Install() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(target(), 0o755); err != nil {
		return "", err
	}
	from := filepath.Dir(exe)
	if !strings.EqualFold(from, target()) {
		n := 0
		for _, f := range []string{Dir + ".exe", "dnd.exe"} {
			if _, err := os.Stat(filepath.Join(from, f)); err != nil {
				continue
			}
			if err := copyFile(filepath.Join(from, f), filepath.Join(target(), f)); err != nil {
				return "", errors.New("close the app first (tray icon, Quit), then try again: " + err.Error())
			}
			n++
		}
		if n == 0 {
			if err := copyFile(exe, filepath.Join(target(), Dir+".exe")); err != nil {
				return "", err
			}
		}
	}
	main := windowed(filepath.Join(target(), "dnd.exe"))
	err = powershell(`$s=(New-Object -ComObject WScript.Shell).CreateShortcut($env:DND_LINK);$s.TargetPath=$env:DND_EXE;$s.WorkingDirectory=Split-Path $env:DND_EXE;$s.Save()`,
		"DND_LINK="+link(), "DND_EXE="+main).Run()
	if err != nil {
		return "", errors.New("the Start menu entry could not be made: " + err.Error())
	}
	return main, nil
}

func Uninstall() error {
	os.Remove(link())
	AutoStart(false)
	registry.DeleteKey(registry.CURRENT_USER, classKey+`\shell\open\command`)
	registry.DeleteKey(registry.CURRENT_USER, classKey+`\shell\open`)
	registry.DeleteKey(registry.CURRENT_USER, classKey+`\shell`)
	registry.DeleteKey(registry.CURRENT_USER, classKey)
	return nil
}

func Detach(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 | syscall.CREATE_NEW_PROCESS_GROUP}
}

// Tray shows the icon next to the clock until ctx ends.
func Tray(ctx context.Context, icon []byte, open func(), pause, resume func(), quit func()) {
	systray.Run(func() {
		systray.SetIcon(icon)
		systray.SetTooltip(AppName)
		systray.SetOnTapped(open)
		o := systray.AddMenuItem("Open", "")
		systray.AddSeparator()
		p := systray.AddMenuItem("Pause all", "")
		r := systray.AddMenuItem("Resume all", "")
		systray.AddSeparator()
		q := systray.AddMenuItem("Quit", "")
		go func() {
			for {
				select {
				case <-o.ClickedCh:
					open()
				case <-p.ClickedCh:
					pause()
				case <-r.ClickedCh:
					resume()
				case <-q.ClickedCh:
					quit()
				case <-ctx.Done():
					systray.Quit()
					return
				}
			}
		}()
	}, nil)
}

// Lock makes sure that only one copy of the app uses a settings folder.
func Lock(path string) (func(), bool) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false
	}
	h := windows.Handle(f.Fd())
	if windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, new(windows.Overlapped)) != nil {
		f.Close()
		return nil, false
	}
	return func() { f.Close() }, true
}
