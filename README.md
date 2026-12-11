# 9p

[![CI](https://github.com/sandgorgon/9p/actions/workflows/ci.yml/badge.svg)](https://github.com/sandgorgon/9p/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/sandgorgon/9p)](https://github.com/sandgorgon/9p/releases/latest)
[![License: MIT](https://img.shields.io/github/license/sandgorgon/9p)](LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/sandgorgon/9p.svg)](https://pkg.go.dev/github.com/sandgorgon/9p)

[![Go](https://img.shields.io/badge/go-blue?logo=go&logoColor=white)](https://github.com/topics/go)
[![Plan 9](https://img.shields.io/badge/plan9-lightgrey)](https://github.com/topics/plan9)
[![9P2000](https://img.shields.io/badge/9p2000-lightgrey)](https://github.com/topics/9p2000)
[![9P2000.u](https://img.shields.io/badge/9p2000.u-lightgrey)](https://github.com/topics/9p2000-u)
[![Filesystem](https://img.shields.io/badge/filesystem-lightgrey)](https://github.com/topics/filesystem)
[![Network Protocol](https://img.shields.io/badge/network--protocol-lightgrey)](https://github.com/topics/network-protocol)

A pure-Go implementation of the Plan 9 filesystem protocol, **9P2000**
(the original 1992 spec), with no dependencies beyond the standard
library: a client, a server for your own file tree, a Plan 9 style
namespace, and two small command-line tools. The opt-in **9P2000.u**
extension adds symlinks, numeric user ids and errno numbers in
errors; the `.L` (Linux-specific) extension isn't implemented.

```
go get github.com/sandgorgon/9p
```

The root package is named `p9` (a Go package name can't start with a
digit): `import p9 "github.com/sandgorgon/9p"`.

## Documentation

- **New to 9P?** The [guide](docs/GUIDE.md) explains the protocol in
  five ideas, tries it with `9ps` and `9pc`, and writes a client and a
  small server in Go.
- **Building on it?** The [reference](docs/REFERENCE.md) covers each
  package's rules: 9P2000.u, walks, fids, errors, cancellation,
  `listen`, `ns`, and the tools' flags.
- The API: [pkg.go.dev](https://pkg.go.dev/github.com/sandgorgon/9p).
- Changes: [CHANGELOG.md](CHANGELOG.md). Contributing:
  [CONTRIBUTING.md](CONTRIBUTING.md).

## Packages

Import paths start with `github.com/sandgorgon/9p`.

| Package                | What it is |
|-------------------------|------------|
| `9p` (package `p9`)     | Wire encoding: message types, `Marshal`/`Unmarshal`, `Qid`, `Stat`, `Mode`. No I/O policy. Optionally speaks 9P2000.u (`VersionU`) for symlinks, numeric ids and errno. |
| `9p/client`             | A 9P2000 client: dial or wrap a connection, `Attach`, `Walk`, `Open`, and a `File` implementing `io.Reader`/`Writer`/`ReaderAt`/`WriterAt`/`Seeker`/`Closer`. `WithUnixExtensions()` opts into 9P2000.u and `Symlink`. |
| `9p/server`             | A 9P2000 server: given a small `FileSystem`/`File` backend interface, handles wire encoding, fid bookkeeping, walk batching, and `Tflush` cancellation. A backend opts into symlink support via the optional `SymlinkFile` interface. |
| `9p/listen`             | The Unix-domain socket listener the 9-family servers share: mode 0600, a same-user check on every connection (SO_PEERCRED on Linux), stale-socket recovery, and the peer's uid passed to the backend through `server.Server.ConnContext`. |
| `9p/ns`                 | A Plan 9 style namespace: a bind tree (`BindFS`, `BindPath`, `Unbind`) with before/after/replace union directories, read-only binds, and `Clone` for a private copy. A `Namespace` is itself a `server.FileSystem`, so a service can serve its own namespace and graft other 9P services into it with `FromFid`. See [Namespaces](#namespaces). |
| `9p/examples/hellofs`   | The [guide](docs/GUIDE.md)'s worked example: a read-only directory holding one file. |
| `9p/examples/memfs`     | An in-memory `server.FileSystem` — a demo backend and the server package's own test fixture. Implements `SymlinkFile`. |
| `9p/examples/dirfs`     | A `server.FileSystem` that exports a real local directory tree, with every path resolved through an `os.Root` so it can't escape the configured root even via a symlink. Implements `SymlinkFile`. |
| `9p/cmd/9ps`            | Serves a directory (or an empty in-memory filesystem with `-mem`) over TCP. |
| `9p/cmd/9pc`            | A bare CLI client: `ls`, `cat`, `get`, `put`. |

## Install the tools

```
go install github.com/sandgorgon/9p/cmd/9ps@latest
go install github.com/sandgorgon/9p/cmd/9pc@latest
```

or download them from the [latest release](https://github.com/sandgorgon/9p/releases/latest),
built for Linux and macOS on amd64 and arm64.

## Quick start

Serve a directory:

```go
fs, err := dirfs.New("/path/to/export")
srv := &server.Server{FS: fs}
l, _ := net.Listen("tcp", ":5640")
srv.Serve(l)
```

or from the command line:

```
go run ./cmd/9ps -addr :5640 -root /path/to/export
go run ./cmd/9pc -addr localhost:5640 ls /
go run ./cmd/9pc -addr localhost:5640 cat /some/file
go run ./cmd/9pc -addr localhost:5640 get /some/file ./local-copy
go run ./cmd/9pc -addr localhost:5640 put ./local-file /remote-name
```

Talk to a server as a client:

```go
c, err := client.Dial("tcp", "localhost:5640")
defer c.Close()

if _, err := c.Attach("glenda", ""); err != nil {
    log.Fatal(err)
}

f, err := c.Open("/some/file", p9.OREAD)
defer f.Close()
io.Copy(os.Stdout, f)
```

## Writing a server backend

A backend only implements two small interfaces — `server.FileSystem`
(one method, `Attach`) and `server.File` (walk to a child, open,
read/write at an offset, stat, remove). The `server` package handles
everything wire-related: message framing, fid allocation and
lifecycle, splitting long walks into ≤16-element `Twalk` batches, and
running each request in its own goroutine so a `Tflush` can cancel
one that's still in flight. See `examples/memfs` for the smallest
complete implementation, or `examples/dirfs` for one backed by real
files.

## Namespaces

`p9/ns` lets a 9P service compose its file tree from other services,
the way a Plan 9 process builds its namespace with `bind` and `mount`.
There is no FUSE or OS mount table involved; the tree lives in the
process and is exposed by serving it.

```go
n := ns.New(ns.WithUser("app"))

// The app's own files.
n.BindFS(ownFS, "", "/", ns.Replace)

// Graft another 9P service in: dial it, attach, bind its root.
c, _ := client.Dial("tcp", "peer:5640")
root, _ := c.Attach("app", "")
n.BindFS(ns.FromFid(root), "", "/mnt/peer", ns.Replace)

// Layer one directory over another (a union), then serve the lot.
n.BindPath(ctx, []string{"/mnt/peer/etc"}, "/etc", ns.After)
(&server.Server{FS: n}).Serve(l)
```

Clients of the app now see its own files and the peer's under one
tree. `Binds`, `Log` and `Resolve` report what is bound where and what
serves a path. `Clone` gives a private copy for a sandboxed block of
work. `..` is not supported while still inside the bind tree itself
(different bound trees can disagree about what "up" means); inside a
bound filesystem it is that filesystem's own business.

## Errno (9P2000.u)

On a 9P2000.u connection an error reply carries a numeric errno next
to its message. A backend's error that wraps a `syscall.Errno` (as an
`*os.PathError` does) sends it; the client's error prints the same
message as ever and also matches it:

```go
_, err := c.Create("/lock", 0o644, p9.OWRITE)
if errors.Is(err, fs.ErrExist) {
	// somebody else holds the lock
}
```

On the wire the numbers are Linux's on every OS, as the 9P2000.u spec
and the Linux kernel's client expect; `p9.ErrnoToWire` and
`p9.ErrnoFromWire` translate. Plain 9P2000 errors are strings only.

## Symlinks (9P2000.u)

Plain 9P2000 has no concept of a symlink. Support for one is an
opt-in extension, negotiated at connection time:

```go
c, err := client.NewClient(conn, client.WithUnixExtensions())
```

If the server doesn't understand `9P2000.u`, `NewClient` falls back
to plain 9P2000 automatically — every other client call behaves
exactly as it does today. Once negotiated:

```go
qid, err := c.Symlink("/some/link", "target/path")
```

`Client.Symlink`/`Fid.Symlink` create one; a symlink's target comes
back in `Stat.Extension` (`Qid.IsSymlink()`/`Mode.IsSymlink()` report
its type). A symlink is never followed automatically — Stat or Walk
it to discover it, don't Open it directly.

A backend adds symlink support by implementing the optional
`server.SymlinkFile` interface (`server.File` plus one more method,
`Symlink`) — `examples/dirfs` and `examples/memfs` both do. A
`server.File` that doesn't implement it just can't have symlinks
created under it; nothing else about it needs to change.

## Known limitations

- No authentication: `Tauth` always fails with "authentication not
  required," and the client always attaches with `NOFID`. Servers
  that require an auth handshake before attach aren't supported.
- 9P2000.u support covers symlinks, numeric ids and errno — not
  special/device files, nor the separate `.L` (Linux-specific)
  extension.
- `Tflush` cancellation reaches a backend's `context.Context`
  parameters, but `memfs`/`dirfs` don't check them mid-operation
  (their operations are fast enough that it wouldn't matter);
  backends fronting something slower can.
- `dirfs`'s `Qid.Path` is a hash of the absolute file path, not a
  real inode number, so it isn't stable across a rename performed
  outside the server.

<!-- 9-family:start (the same text is in every 9-family README; edit all of them together) -->
## The 9 family

This repository is one of a set of programs and libraries that bring
Plan 9's ideas (everything is a file, a per-process namespace built
with `bind`, and the 9P protocol between programs and machines) to an
ordinary Linux or macOS terminal. Each one is useful alone.

| Repository | What it is |
|---|---|
| [9sh](https://github.com/sandgorgon/9sh) | A login shell with a per-process namespace and the kyu scripting language. The others meet in its namespace. **Start here.** |
| [9mux](https://github.com/sandgorgon/9mux) | A terminal multiplexer whose panes can also browse a 9P server: files, 9sh's jobs, its history. |
| [9ed](https://github.com/sandgorgon/9ed) | A text editor that shows a file as cards (functions, sections) and reads and writes through 9sh's namespace. |
| [9vcs](https://github.com/sandgorgon/9vcs) | Version control for a small team, built on 9P, with no hosting platform. |
| [9ramfs](https://github.com/sandgorgon/9ramfs) | An in-memory 9P file server: scratch space to bind into 9sh or share with another machine. |
| [9p](https://github.com/sandgorgon/9p) | The Go library for the 9P protocol that all of them use (client, server, namespaces), plus the small `9pc` and `9ps` tools. |
| [9auth](https://github.com/sandgorgon/9auth) | The Go library for the identity and peer trust they share for mutual TLS between machines. |
| [tui](https://github.com/sandgorgon/tui) | The Go terminal-UI library that 9sh, 9mux and 9ed are drawn with. |

**Getting started:** install 9sh first and read its
[guide](https://github.com/sandgorgon/9sh/blob/master/docs/guide.md),
then add the others as you need them.

**Versions that work together.** They talk to each other over 9P, and
not every mix of old and new releases works (9vcs v0.2, for example,
needs 9sh v0.24.0 or later to find a repository through 9sh's
namespace). This set is tested together: 9ramfs's end-to-end tests
run 9sh, 9ed, `9pc` and 9vcs's storage against 9ramfs at exactly these
versions. 9mux, which runs without the others, is tested on its own.

| 9sh | 9ed | 9mux | 9vcs | 9ramfs | 9p (`9pc`, `9ps`) | 9auth | tui |
|---|---|---|---|---|---|---|---|
| v0.26.1 | v0.19.0 | v0.6.4 | v0.2.2 | v0.1.2 | v0.12.3 | v0.2.1 | v0.20.0 |
<!-- 9-family:end -->

## Testing

```
go build ./...
go vet ./...
go test ./...
go test -race ./...
go test -run=none -fuzz=FuzzUnmarshal -fuzztime=30s .
```

`FuzzUnmarshal` (in the root package) is the one place this matters
most: it's the function parsing untrusted bytes off the wire, and it
must never panic regardless of how malformed the input is.
