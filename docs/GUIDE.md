# A guide to 9p

This guide is for someone new to 9P, or new to this library. It
starts with the protocol in five ideas, tries it from the command
line, then writes a client and a server in Go. The
[reference](REFERENCE.md) has the details this guide leaves out.

## 9P in five ideas

9P is the protocol Plan 9 uses for everything a program does with a
file, whether the file is on disk, in another program or on another
machine. A server offers a tree of files; a client works on it with a
dozen kinds of message.

1. **Attach.** A client connects and *attaches* to the server's tree,
   getting a handle on its root.
2. **Fids.** Every handle is a *fid*, a number the client picks. A fid
   names one file on the server, the way a file descriptor does
   locally, but before the file is opened.
3. **Walk.** The client *walks* a fid through names (`usr`, `glenda`,
   `notes`) to get a new fid for the file at the end.
4. **Open, read, write.** It *opens* the fid and *reads* or *writes*
   at an offset. Reading a directory returns the *stat* (name, size,
   mode, owner, times) of each entry.
5. **Clunk.** When it is done with a fid it *clunks* it, and the
   server forgets it.

Each file also has a *qid*: the server's own id for it (a type, a
version that changes when the contents do, and a path unique on the
server). That's the whole model. Everything in the 9 family, a shell's
jobs as much as a directory of notes, is files served this way.

This library speaks **9P2000**, the protocol as Plan 9 defined it, and
optionally **9P2000.u**, an extension that adds symlinks, numeric user
ids and errno numbers in errors. A client asks for 9P2000.u, and the
server agrees or not; nothing else changes.

## Try it from the command line

The module includes two small programs: `9ps` serves a directory over
TCP, and `9pc` is a client for it.

```
go install github.com/sandgorgon/9p/cmd/9ps@latest
go install github.com/sandgorgon/9p/cmd/9pc@latest
```

Serve a directory. **`9ps` has no authentication**: anyone who can
reach the address can read and change the files, so keep it on
`127.0.0.1` unless you mean to share them.

```
$ 9ps -addr 127.0.0.1:5640 -root ~/notes
9ps: serving on 127.0.0.1:5640
```

In another terminal, look around (`-addr` defaults to
`localhost:5640`):

```
$ 9pc ls /
d         60 drafts
-          3 readme
$ 9pc cat /readme
hi
$ 9pc put ./todo.txt /todo
$ 9pc get /todo ./todo-copy.txt
```

`9ps -mem` serves an empty in-memory tree instead of a directory.
[9ramfs](https://github.com/sandgorgon/9ramfs) is a fuller version of
that, with permissions and a private Unix socket.

## A client in Go

```
go get github.com/sandgorgon/9p
```

The root package is named `p9` (a Go package name can't start with a
digit), so import it as `p9 "github.com/sandgorgon/9p"`.

```go
c, err := client.Dial("tcp", "localhost:5640")
if err != nil {
	log.Fatal(err)
}
defer c.Close()

// Attach as a user, to the server's default tree ("").
if _, err := c.Attach("glenda", ""); err != nil {
	log.Fatal(err)
}

// Read a file. A *client.File is an io.Reader, io.Writer,
// io.ReaderAt, io.WriterAt, io.Seeker and io.Closer.
f, err := c.Open("/readme", p9.OREAD)
if err != nil {
	log.Fatal(err)
}
io.Copy(os.Stdout, f)
f.Close()

// List a directory.
d, err := c.Open("/", p9.OREAD)
if err != nil {
	log.Fatal(err)
}
entries, err := d.ReadDir()
d.Close()
for _, e := range entries {
	fmt.Println(e.Name, e.Length)
}

// Create a file and write to it.
w, err := c.Create("/todo", 0o644, p9.OWRITE)
if err != nil {
	log.Fatal(err)
}
fmt.Fprintln(w, "buy milk")
w.Close()
```

`Client.Open` and `Client.Create` walk from the root for you. To keep
a handle on a directory and walk from it, use the `*client.Fid` that
`Attach` returns: `root.Walk("drafts")` gives a fid for `/drafts`, and
`fid.OpenFile(p9.OREAD)` opens it. Each call has a `...Context`
variant; cancelling the context sends the server a flush for the
request.

**Errors** print the server's message. In plain 9P2000 an error is
only that message, so there is little to test it against. Ask for
9P2000.u with `client.WithUnixExtensions()` (on `Dial` or `NewClient`)
and an error also carries the server's errno, so the usual checks
work:

```go
c, err := client.Dial("tcp", "localhost:5640", client.WithUnixExtensions())
...
if _, err := c.Open("/drafts/old", p9.OREAD); errors.Is(err, fs.ErrNotExist) {
	// not there
} else if errors.Is(err, fs.ErrPermission) {
	// there, but not for us
}
```

That needs a server that sends errnos: `9ps -root` does, and so does any
backend whose errors wrap a `syscall.Errno`. If the server only speaks
9P2000, the client falls back to it by itself.

## A server in Go

A server is two interfaces. A `server.FileSystem` has one method,
`Attach`, which returns the root as a `server.File`. A `server.File`
answers for one file: its qid and stat, opening, reading and writing
at an offset, and walking to a child by name. The `server` package
does everything else: the wire format, fids, splitting walks, running
requests concurrently, and cancelling one when the client flushes it.

The smallest useful one serves a read-only directory holding one file.
It lives in this repository as
[`examples/hellofs`](../examples/hellofs/hellofs.go), with a test, so
it keeps working:

```go
type FS struct {
	Greeting string // the contents of hello
}

func (fs *FS) Attach(ctx context.Context, uname, aname string) (server.File, error) {
	return &file{fs: fs, dir: true}, nil
}

// file is either the root directory (dir) or hello.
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

// Walk sees one name at a time, ".." included.
func (f *file) Walk(ctx context.Context, name string) (server.File, error) {
	switch {
	case name == "..":
		return &file{fs: f.fs, dir: true}, nil
	case f.dir && name == "hello":
		return &file{fs: f.fs}, nil
	}
	return nil, errors.New("file does not exist")
}

// Reading a directory returns the stat of each entry, encoded by
// server.MarshalDirVersion.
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

// Open, Write, Create, WStat, Remove and Close: see the full file.
```

Serve it:

```go
l, err := net.Listen("tcp", "127.0.0.1:5640")
if err != nil {
	log.Fatal(err)
}
srv := &server.Server{FS: &hellofs.FS{Greeting: "hello, world\n"}}
log.Fatal(srv.Serve(l))
```

and `9pc cat /hello` prints the greeting. For a writable tree, read
[`examples/memfs`](../examples/memfs); for one backed by real files,
[`examples/dirfs`](../examples/dirfs).

A few rules a backend has to follow:

- `Read` returns `io.EOF` at the end of a file; any other error goes
  to the client as an error reply with `err.Error()` as its message.
  Wrap a `syscall.Errno` (an `*os.PathError` does) and a 9P2000.u
  client gets the errno too.
- `Close` is called once for every fid, including the ones a client
  never clunks before hanging up, so release per-fid state there.
- If a `File` keeps open state of its own (a file handle, say),
  implement `server.Cloner`: a client can clone a fid, and the clone
  must not share that state.
- `ctx` is cancelled if the client flushes the request. Check it if
  your backend can block for a long time.

## Serving only to yourself

A TCP address is open to anyone who can reach it. For a server meant
only for your own programs, listen on a Unix socket with the `listen`
package: the socket is mode 0600, and on Linux every connection's
user is checked against yours.

```go
l, err := listen.Unix(filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "hello.sock"))
if err != nil {
	log.Fatal(err)
}
srv := &server.Server{FS: fs, ConnContext: listen.ConnContext}
log.Fatal(srv.Serve(l))
```

`9pc -net unix -addr $XDG_RUNTIME_DIR/hello.sock ls /` reaches it. In
`Attach`, `listen.PeerUID(ctx)` tells you which user connected.

## Building a tree from other servers

The `ns` package builds one tree out of several, the way Plan 9's
`bind` does: bind a file system at a path, graft in another 9P server,
or layer one directory over another so both are visible. A
`*ns.Namespace` is itself a `server.FileSystem`, so you serve the
result like any other. The README's [Namespaces](../README.md#namespaces)
section has an example, and [9sh](https://github.com/sandgorgon/9sh)
is built on it.

## Where next

- The [reference](REFERENCE.md): every package, the 9P2000.u details,
  walk and fid rules, `listen` and `ns` in depth, and the command-line
  flags.
- The API documentation on
  [pkg.go.dev](https://pkg.go.dev/github.com/sandgorgon/9p).
- The Plan 9 manual's [section 5](https://9p.io/sys/man/5/INDEX.html)
  is the protocol's own definition, one page per message.
