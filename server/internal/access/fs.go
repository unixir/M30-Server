package access

import (
	"context"
	"os"
	"path"

	"github.com/spf13/afero"
	"golang.org/x/net/webdav"

	"m30cloud/internal/auth"
)

// Fs is a read-only view of the library for one user: folders they have no grant for don't exist.
// FTP uses it directly; Dav adapts it for WebDAV.
func (s *Service) Fs(u *auth.User, root string) afero.Fs {
	return &guardFs{Fs: afero.NewReadOnlyFs(afero.NewBasePathFs(afero.NewOsFs(), root)), s: s, u: u}
}

type guardFs struct {
	afero.Fs
	s *Service
	u *auth.User
}

func (g *guardFs) ok(name string) bool { return g.s.For(g.u).Visible(name) }

func (g *guardFs) Open(name string) (afero.File, error) {
	if !g.ok(name) {
		return nil, os.ErrNotExist
	}
	f, err := g.Fs.Open(name)
	if err != nil {
		return nil, err
	}
	return &guardFile{File: f, g: g, dir: name}, nil
}

func (g *guardFs) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	if !g.ok(name) {
		return nil, os.ErrNotExist
	}
	return g.Fs.OpenFile(name, flag, perm)
}

func (g *guardFs) Stat(name string) (os.FileInfo, error) {
	if !g.ok(name) {
		return nil, os.ErrNotExist
	}
	return g.Fs.Stat(name)
}

type guardFile struct {
	afero.File
	g   *guardFs
	dir string
}

func (f *guardFile) Readdir(n int) ([]os.FileInfo, error) {
	chk := f.g.s.For(f.g.u) // one grant lookup per listing, not per entry
	for {
		infos, err := f.File.Readdir(n)
		out := infos[:0]
		for _, i := range infos {
			if chk.Visible(path.Join(f.dir, i.Name())) {
				out = append(out, i)
			}
		}
		if len(out) > 0 || err != nil || n <= 0 {
			return out, err
		}
	}
}

func (f *guardFile) Readdirnames(n int) ([]string, error) {
	infos, err := f.Readdir(n)
	names := make([]string, len(infos))
	for i, x := range infos {
		names[i] = x.Name()
	}
	return names, err
}

// Dav exposes Fs over WebDAV, read-only.
func (s *Service) Dav(u *auth.User, root string) webdav.FileSystem { return davFs{s.Fs(u, root)} }

type davFs struct{ fs afero.Fs }

func (davFs) Mkdir(context.Context, string, os.FileMode) error           { return os.ErrPermission }
func (davFs) RemoveAll(context.Context, string) error                    { return os.ErrPermission }
func (davFs) Rename(context.Context, string, string) error               { return os.ErrPermission }
func (d davFs) Stat(_ context.Context, name string) (os.FileInfo, error) { return d.fs.Stat(name) }
func (d davFs) OpenFile(_ context.Context, name string, flag int, _ os.FileMode) (webdav.File, error) {
	if flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0 {
		return nil, os.ErrPermission
	}
	return d.fs.Open(name)
}
