# Security

To report a problem, use **Security > Report a vulnerability** on GitHub. Please don't open a public issue for it.

How the parts are protected:

- The app listens on `127.0.0.1` only and refuses requests with any other host name, so a web page can't reach it by pointing its own name at your computer.
- The window and the command line need a secret token that only your user account can read.
- The extension is known by its browser-set `Origin`. It can add downloads but can't choose folders, read settings or delete anything.
- Names from servers are cleaned, so a download can't leave its folder.
- On Windows, finished files are marked as coming from the internet, so SmartScreen checks them.
- yt-dlp, FFmpeg and Deno come from their official GitHub releases, and each file is compared with its published SHA-256 checksum.
- Cookies and passwords are kept in `state.json` in your settings folder, readable by your account only, while a download is not finished. They are deleted when it is.
