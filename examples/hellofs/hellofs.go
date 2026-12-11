// Package hellofs is the smallest useful server.FileSystem: a
// read-only root directory holding one file, hello, whose contents
// are fixed. It is the worked example in docs/GUIDE.md, kept here so
// it is compiled and tested with the rest of the module.
package hellofs

import (
	"context"
	"errors"
	"io"

	p9 "github.com/sandgorgon/9p"
	"github.com/sandgorgon/9p/server"
)

// FS serves a root directory containing one file, hello.
type FS struct {
	Greeting string // the contents of hello
}

var errReadOnly = errors.New("hellofs: read-only")

// Attach is the only entry point: it hands back the root directory.
func (fs *FS) Attach(ctx context.Context, uname, aname string) (server.File, error) {
	return &file{fs: fs, dir: true}, nil
}

// file is either the root directory (dir) or hello. It keeps no open
// state, so it needs no Cloner: a cloned fid may share it.
type file struct {
	fs  *FS
	dir bool
}

func (f *file) Qid() p9.Qid {
	if f.dir {
		return p9.Qid{Type: p9.QTDIR, Path: 1}
	}
	return p9.Qid{Type: p9.QTFILE, Path: 2}
}

func (f *file) Stat(ctx context.Context) (p9.Stat, error) {
	st := p9.Stat{Qid: f.Qid(), Uid: "hello", Gid: "hello", Muid: "hello"}
	if f.dir {
		st.Name, st.Mode = "/", p9.DMDIR|0o555
	} else {
		st.Name, st.Mode, st.Length = "hello", 0o444, uint64(len(f.fs.Greeting))
	}
	return st, nil
}

// Walk resolves one name. The server splits a longer walk into single
// steps, so Walk only ever sees one name, ".." included: the parent of
// the root is the root, and the parent of hello is the root too.
func (f *file) Walk(ctx context.Context, name string) (server.File, error) {
	switch {
	case name == "..":
		return &file{fs: f.fs, dir: true}, nil
	case f.dir && name == "hello":
		return &file{fs: f.fs}, nil
	}
	return nil, errors.New("file does not exist")
}

func (f *file) Open(ctx context.Context, mode p9.Mode) error {
	if mode&3 != p9.OREAD || mode&p9.OTRUNC != 0 {
		return errReadOnly
	}
	return nil
}

// Read returns the greeting, or for the root a directory listing: the
// Stat of each entry, encoded by server.MarshalDirVersion.
func (f *file) Read(ctx context.Context, offset int64, p []byte) (int, error) {
	if f.dir {
		hello, _ := (&file{fs: f.fs}).Stat(ctx)
		return server.MarshalDirVersion([]p9.Stat{hello}, offset, p, server.UnixFromContext(ctx))
	}
	if offset >= int64(len(f.fs.Greeting)) {
		return 0, io.EOF
	}
	return copy(p, f.fs.Greeting[offset:]), nil
}

func (f *file) Write(ctx context.Context, offset int64, p []byte) (int, error) {
	return 0, errReadOnly
}

func (f *file) Create(ctx context.Context, name string, perm, mode p9.Mode) (server.File, error) {
	return nil, errReadOnly
}

func (f *file) WStat(ctx context.Context, st p9.Stat) error { return errReadOnly }
func (f *file) Remove(ctx context.Context) error            { return errReadOnly }
func (f *file) Close() error                                { return nil }
