package engine

import (
	"context"
	"io"
	"net/url"
	"os"
	"path"
	"time"

	"github.com/jlaffaye/ftp"
)

// runFTP downloads over one FTP connection and resumes where it stopped.
func (j *fileJob) runFTP(ctx context.Context) error {
	d, m := j.d, j.m
	u, err := url.Parse(d.URL)
	if err != nil {
		return permanent{err}
	}
	host := u.Host
	if u.Port() == "" {
		host += ":21"
	}
	c, err := ftp.Dial(host, ftp.DialWithContext(ctx), ftp.DialWithTimeout(stall))
	if err != nil {
		return err
	}
	defer c.Quit()
	user, pass := "anonymous", "anonymous"
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	if err := c.Login(user, pass); err != nil {
		return permanent{err}
	}
	size, err := c.FileSize(u.Path)
	if err != nil {
		size = -1
	}
	m.mu.Lock()
	if d.Part == "" || !exists(d.Part) || d.Size != size || len(d.Segments) != 1 {
		d.Size, d.Resumable, d.Segments = size, size > 0, []*Segment{{End: size}}
		if !d.Named {
			d.Name = CleanName(path.Base(u.Path))
		}
		if err := m.place(d); err != nil {
			m.mu.Unlock()
			return err
		}
	}
	s := *d.Segments[0]
	m.mu.Unlock()
	j.mu.Lock()
	j.segs, j.active = []*Segment{&s}, 1
	j.mu.Unlock()
	if j.f, err = os.OpenFile(d.Part, os.O_RDWR|os.O_CREATE, 0o644); err != nil {
		return permanent{err}
	}
	defer j.f.Close()
	r, err := c.RetrFrom(u.Path, uint64(s.Pos))
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { r.SetDeadline(time.Now()) })
	defer stop()
	defer r.Close()
	defer j.checkpoint()
	buf := make([]byte, bufSize)
	saved := time.Now()
	for {
		r.SetDeadline(time.Now().Add(stall))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, err := r.Read(buf)
		if n > 0 {
			if _, e := j.f.WriteAt(buf[:n], s.Pos); e != nil {
				return permanent{e}
			}
			j.mu.Lock()
			s.Pos += int64(n)
			j.mu.Unlock()
			j.bytes.Add(int64(n))
			if e := j.limit.Wait(ctx, n); e != nil {
				return e
			}
			if e := m.limit.Wait(ctx, n); e != nil {
				return e
			}
			if time.Since(saved) > 5*time.Second {
				j.checkpoint()
				saved = time.Now()
			}
		}
		if err == io.EOF {
			if size > 0 && s.Pos < size {
				return io.ErrUnexpectedEOF
			}
			m.mu.Lock()
			d.Size = s.Pos
			m.mu.Unlock()
			return j.f.Sync()
		}
		if err != nil {
			return err
		}
	}
}
