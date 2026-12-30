<p align="center"><img src="assets/logo.png" width="110" alt=""></p>
<h1 align="center">Detect & Download</h1>
<p align="center">A fast, open-source download manager with a Chrome extension that finds the videos on a page and gets them in the highest quality.</p>

![The app window with several downloads](docs/app.png)

<table><tr>
<td width="130"><img src="web/img/author.png" width="110" alt="Brazil Singh"></td>
<td><b>Made by Brazil Singh</b><br>
<a href="https://www.linkedin.com/in/brazil-singh-rittik/">Follow on LinkedIn</a> · <a href="https://github.com/brazilsingh">GitHub</a><br><br>
The app is free. When you open it for the first time, it asks you to follow Brazil on LinkedIn to unlock it.</td>
</tr></table>

## Install

### Windows

Open PowerShell and run:

```powershell
irm https://raw.githubusercontent.com/brazilsingh/detect-and-download/main/scripts/install.ps1 | iex
```

This gets the newest release, checks it, adds it to your Start menu and opens it. It needs no administrator rights.

You can also get `DetectAndDownload-windows-amd64.zip` from [Releases](https://github.com/brazilsingh/detect-and-download/releases), unpack it and open `DetectAndDownload.exe`. The program is not signed yet, so Windows may show a "Windows protected your PC" message the first time.

### macOS and Linux

Get the file for your system from [Releases](https://github.com/brazilsingh/detect-and-download/releases), then:

```sh
tar xzf DetectAndDownload-linux-amd64.tar.gz
./dnd
```

The window opens in Chrome, Edge or Chromium. The tray icon, the Start menu entry and starting with the system are for Windows only.

### Chrome extension (also for Edge and Brave)

1. In the app, open **Settings > Browser** and press **Show folder**.
2. Open `chrome://extensions` and turn on **Developer mode**.
3. Press **Load unpacked** and choose that folder.

### Video tools

Video pages need yt-dlp, FFmpeg and, on some sites, Deno. Press **Install** on the yellow bar in the app, or run `dnd tools`. On macOS and Linux, install FFmpeg yourself (`brew install ffmpeg` or `sudo apt install ffmpeg`).

## What it does

**Videos**
- The extension counts the videos and sounds on each page and puts a Download button on the video.
- Finds normal video files, HLS streams (`.m3u8`) and DASH streams (`.mpd`).
- Takes the highest quality unless you choose another one. Joins separate sound and picture.
- Gets sound only, subtitles, and videos from the many sites that yt-dlp supports.

**Speed**
- Splits a file over up to 32 connections. A connection that finishes early takes half of the largest part that is left.
- Goes on with fewer connections when a server allows only a few.

**Reliability**
- Continues after a pause, a lost connection, a restart or a power cut.
- *Refresh link* continues with a new address when the old one has expired.
- Checks files with MD5, SHA-1, SHA-256 or SHA-512.

**Order**
- Several queues, each with its own schedule, days and number of downloads at once.
- Sorts files into folders by type. Search, filters and history.
- Speed limits for one download or all of them, and a data cap per hour or day.
- Sleep or shut down when everything is done.

**Collecting**
- Takes over normal browser downloads. If the app can't get the same file, the browser keeps its download.
- Site grabber: lists the files on a page and on pages it links to.
- Batch patterns such as `photo[001-100].jpg`, paste, and drag and drop.
- HTTP, HTTPS and FTP, sign-in, extra headers, HTTP and SOCKS5 proxies.

### Compared with Internet Download Manager

Detect & Download is an independent project with its own code and design. It is not connected with Internet Download Manager or Tonec Inc.

| | Detect & Download | IDM |
|---|---|---|
| Splitting, resume, queues, scheduler, speed limit, site grabber | Yes | Yes |
| Price | Free, open source | Paid after a trial |
| Systems | Windows, macOS, Linux | Windows |
| Command line for every task | Yes | Partly |
| Live map of each connection | Yes | Yes |
| Catches downloads from programs other than the browser | No | Yes |
| NTLM and Kerberos sign-in | No | Yes |
| Translations | English only for now | Many |

## Commands

On Windows the program is `dnd.exe`, in `%LOCALAPPDATA%\Programs\DetectAndDownload`. Commands start the app in the background when it is not running.

| Command | What it does |
|---|---|
| `dnd` or `dnd open` | Open the window |
| `dnd serve` | Run in the background without a window |
| `dnd unlock` | Follow the author on LinkedIn and unlock the app |
| `dnd add URL...` | Download files, streams or video pages |
| `dnd list` | Show all downloads. `dnd list -json` is for scripts |
| `dnd pause ID`, `dnd resume ID` | Pause or continue. `all` works too |
| `dnd start ID` | Start now, also outside the schedule |
| `dnd restart ID` | Start again from zero |
| `dnd remove ID` | Take it off the list and keep the finished file |
| `dnd delete ID` | Take it off the list and delete the file |
| `dnd limit 2M` | Limit all downloads. `dnd limit 0` removes the limit |
| `dnd probe URL` | Show name and size. Add `-video` for the qualities of a video page |
| `dnd grab PAGE` | List the files on a page |
| `dnd tools` | Install or update yt-dlp, Deno and FFmpeg |
| `dnd extension` | Write the Chrome extension to disk and show the folder |
| `dnd install`, `dnd uninstall` | Add to or remove from the Start menu (Windows) |
| `dnd quit` | Stop the app |
| `dnd version`, `dnd help` | Version and help |

The first few letters of an ID are enough.

### Options for `dnd add`

| Option | What it does |
|---|---|
| `-name NAME` | Save under this name |
| `-dir FOLDER` | Save in this folder |
| `-connections N` | 1 to 32 connections |
| `-limit SPEED` | For example `500K` or `2M` |
| `-queue NAME` | Put it in this queue |
| `-checksum SUM` | Check the finished file |
| `-video` | The address is a video page |
| `-height N` | Best quality up to N lines, for example `1080` |
| `-audio` | Sound only |
| `-subs` | Also get subtitles |
| `-user U -password P` | Sign in to the server |
| `-header "Name: value"` | Send an extra header. Can be repeated |
| `-paused` | Add without starting |
| `-wait` | Show progress until it is done |

### Examples

```sh
# One file over 16 connections, with progress
dnd add -connections 16 -wait https://example.com/big.zip

# A hundred pictures into one folder
dnd add -dir ~/Pictures/trip "https://example.com/photo[001-100].jpg"

# A video page in the highest quality, and the sound only
dnd add -video https://example.com/watch/123
dnd add -video -audio https://example.com/watch/123

# All PDF files on a page and on the pages it links to
dnd grab https://example.com/papers -types pdf -depth 1 -add

# Check a file against its published checksum
dnd add -checksum sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08 https://example.com/tool.iso
```

### Keys in the window

`Ctrl+V` adds a copied link, `N` opens Add download, `/` searches, `Space` pauses or resumes the chosen download, `Delete` removes it, `Enter` shows its details. In Chrome, `Alt+D` opens the extension.

## Build it yourself

You need [Go](https://go.dev/dl/) 1.26 or newer. The window and the extension are plain HTML, CSS and JavaScript, so there is no other build step.

```sh
git clone https://github.com/brazilsingh/detect-and-download
cd detect-and-download
go run .                  # start the app
go test ./...             # tests; the stream test needs FFmpeg
scripts/smoke.sh          # start the real program and download with it
scripts/build.sh 1.0.0    # all release files in dist/
```

To publish a release, push a tag, or make one on the Releases page. GitHub builds and uploads the files.

```sh
git tag v1.0.0
git push origin v1.0.0
```

| Folder | What is in it |
|---|---|
| `main.go` | The program and its commands |
| `internal/engine` | Connections, queue, schedule, streams, site grabber |
| `internal/server` | The local door for the window, the extension and the commands |
| `internal/tools` | Installs yt-dlp, FFmpeg and Deno |
| `internal/platform` | What differs between Windows, macOS and Linux |
| `web` | The app window |
| `extension` | The Chrome extension |

To make your own version, change `web/author.json`, `extension/author.json` and the pictures next to them.

## Limits

- **DRM**: protected video, such as Netflix, Disney+ or Prime Video, can't be downloaded. This project does not accept code that gets around DRM.
- **Live streams** can be downloaded when the broadcast is over.
- **Follow to unlock** works on trust. LinkedIn does not let apps check who follows a person.
- **Chrome Web Store**: its [policies](https://developer.chrome.com/docs/webstore/program-policies/policies) don't allow extensions that help to download protected content without permission, or that ask for an unrelated action before they work. That is why the extension is installed from its folder.

Only download what you have the right to download. Respect copyright and the terms of the sites you use.

## Privacy and security

The app has no account, no ads and no tracking. It listens on `127.0.0.1` only, and accepts commands only from its own window, its own extension and the command line. For downloads that you start in the browser, the extension passes the cookies for that address to the app on your computer, so files behind a sign-in work. The app deletes them when the download is finished. See [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE) © 2026 Brazil Singh. The font is Bricolage Grotesque under the [Open Font License](web/fonts/OFL.txt). yt-dlp, FFmpeg and Deno are separate programs with their own licenses.
