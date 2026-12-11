# 9p reference

The details for someone building on 9p: what each package does and
promises, how 9P2000.u is negotiated and what it changes, the rules
for walks, fids and errors, and the command-line tools. The
[guide](GUIDE.md) is the place to start; the API documentation on
[pkg.go.dev](https://pkg.go.dev/github.com/sandgorgon/9p) has every
type and function.

## Packages

| Import path | Package | What it is |
|---|---|---|
| `github.com/sandgorgon/9p` | `p9` | The wire format: message types, `Marshal`/`Unmarshal`, `Qid`, `Stat`, `Mode`, errno translation. No I/O policy. |
| `github.com/sandgorgon/9p/client` | `client` | A client: `Dial`/`NewClient`, `Attach`, `Walk`, `Open`, `Create`, and `File`, an `io.Reader`/`Writer`/`ReaderAt`/`WriterAt`/`Seeker`/`Closer`. |
| `github.com/sandgorgon/9p/server` | `server` | A server for a backend implementing `FileSystem` and `File`. |
| `github.com/sandgorgon/9p/listen` | `listen` | A Unix-socket listener that only its own user can connect to. |
| `github.com/sandgorgon/9p/ns` | `ns` | A Plan 9 style namespace built with bind, itself a `server.FileSystem`. |
| `github.com/sandgorgon/9p/examples/hellofs` | `hellofs` | The guide's example: a read-only directory with one file. |
| `github.com/sandgorgon/9p/examples/memfs` | `memfs` | An in-memory, writable tree, with symlinks. |
| `github.com/sandgorgon/9p/examples/dirfs` | `dirfs` | A real directory, confined with `os.Root`, with symlinks and errnos. |
| `github.com/sandgorgon/9p/cmd/9ps` | | Serves a directory or a memfs over TCP. |
| `github.com/sandgorgon/9p/cmd/9pc` | | A command-line client. |

The module depends on nothing outside the Go standard library.

## Protocol coverage

All thirteen 9P2000 requests are implemented by both sides: `Tversion`,
`Tauth`, `Tattach`, `Tflush`, `Twalk`, `Topen`, `Tcreate`, `Tread`,
`Twrite`, `Tclunk`, `Tremove`, `Tstat` and `Twstat`.

- **Authentication** is not: the server answers `Tauth` with an error
  ("authentication not required"), and the client attaches with no
  auth fid. Secure a server by where it listens (a Unix socket from
  `listen`, or a TLS listener, as 9sh and 9ramfs do with
  [9auth](https://github.com/sandgorgon/9auth)).
- **Message size.** The client proposes `p9.DefaultMsize` (8192) or
  the size given with `client.WithMsize`; the server caps it at
  `server.Server.Msize` (default `p9.DefaultMsize`). The smaller one
  wins. Reads and writes larger than a message are split by the
  client.

## 9P2000.u

9P2000.u is negotiated in `Tversion`. A client asks for it with
`client.WithUnixExtensions()`; the server always accepts it. If the
server answers plain `9P2000`, the client carries on with that, so the
option is always safe to pass. A backend can tell which one a request
arrived on with `server.UnixFromContext(ctx)`.

On a 9P2000.u connection:

- **Errors carry an errno.** `Rerror` has a numeric errno after the
  message. The server sends the `syscall.Errno` that a backend's error
  wraps (found with `errors.As`; an `*fs.PathError` wraps one), and
  EBADF for an unknown fid. The client's error prints the message and
  unwraps to the errno, so `errors.Is(err, fs.ErrNotExist)`,
  `fs.ErrExist` and `fs.ErrPermission` work. The numbers on the wire
  are Linux's on every OS, as the spec and the Linux kernel's client
  expect; `p9.ErrnoToWire` and `p9.ErrnoFromWire` translate (ENOTEMPTY
  is 39 on the wire and 66 on macOS).
- **Stat has four more fields**: `Extension` (a symlink's target) and
  `Nuid`, `Ngid`, `Nmuid` (numeric owner ids).
- **Attach and auth carry a numeric user id** (`NUname`). The client
  sends `p9.NoUid`; the server ignores it.
- **Symlinks.** `Client.Symlink` and `Fid.Symlink` create one. A
  symlink has `DMSYMLINK` in its mode and `QTSYMLINK` in its qid, and
  its target in `Stat.Extension`. Nothing follows a symlink
  automatically: stat or walk to it to find it, and don't open it. A
  backend supports creating them by implementing `server.SymlinkFile`.

Not supported: device and other special files, and 9P2000.L.

**Compatibility.** 9p v0.12.0 changed the 9P2000.u layout of `Rerror`,
`Tattach` and `Tauth` to the ones the spec gives. A 9P2000.u peer on
v0.11.0 or older cannot talk 9P2000.u to one on v0.12.0 or later.
Plain 9P2000 is the same in every version. A client that has to work
with older servers can try 9P2000.u and, if attaching fails, connect
again without it.

## Walks

- `Fid.Walk(names...)` walks a fid to a new fid. With no names it
  clones the fid. The client sends at most `p9.MaxWElem` (16) names in
  one `Twalk` and walks a longer path in batches.
- **A walk that stops part-way.** 9P reports a failure on the first
  name as an error, but a failure further along as a short reply with
  no reason. The client returns an error matching `fs.ErrNotExist` for
  it. On 9P2000.u it walks again to the name that failed and tries it
  alone, so the error is the server's own (permission denied, say),
  with its errno. That costs two or three more requests, only when a
  walk fails.
- **The server** gives a backend one name at a time (`File.Walk`),
  `..` included; a backend decides what `..` means. A new fid is bound
  only when every name was walked: after a short walk, the new fid is
  unaffected, as walk(5) says, even when it is the same fid as the
  one walked from.
- `Client.Open`, `Create` and `Symlink` take a slash-separated path
  from the attach root and walk it for you.

## Fids and backend files

- Each fid holds one `server.File`. A walk asks the parent `File` for
  the child, so a backend never sees fid numbers.
- **Clones.** A walk with no names clones a fid. If the `File`
  implements `server.Cloner`, the clone gets `Clone()`'s result;
  otherwise both fids share the same `File`. Implement `Cloner` when a
  `File` holds per-fid state (an open handle, a directory read
  position).
- **Close** is called exactly once per fid: on `Tclunk`, on `Tremove`,
  for every fid still held when the connection ends (after its
  requests in flight have returned), and on a `Tversion` that resets
  the session. An error from `Close` is sent to the client for a clunk
  or remove and dropped otherwise; the fid is released either way.
- **Reads** follow `io.ReaderAt`: `io.EOF` (with or without data) ends
  a file and is not an error. A directory read returns whole encoded
  `Stat` entries; `server.MarshalDirVersion` does the encoding and
  rejects an offset that isn't on an entry boundary.
- **Every other error** from a `File` method becomes an `Rerror` with
  `err.Error()` as its message (and its errno, on 9P2000.u).
- **WStat** follows 9P's "don't touch" convention: an empty string or
  all-ones number in a field means leave that field alone.

## Concurrency and cancellation

- The server runs each request in its own goroutine, so one slow
  request doesn't hold up the others on the connection.
- `server.Server.MaxConcurrentRequests` caps how many requests from one
  connection run in the backend at once (zero means no cap). `Tflush`
  is never held back by the cap.
- **Flush.** A `Tflush` cancels the `ctx` of the request it names. A
  backend that can block should watch `ctx`; one that doesn't is still
  correct, since the server replies to the flush either way. On the
  client, cancelling the context of a `...Context` call sends the
  flush.
- A `client.Client` is safe for concurrent use. Its requests are
  tagged and can be in flight together.

## Per-connection context

`server.Server.ConnContext`, if set, is called once for each accepted
connection with that connection. What it returns is the base context
of every request on the connection, `Attach` included. Use it to pass
what you learned when accepting the connection (a TLS peer's
certificate, a Unix peer's uid) to the backend through
`context.WithValue`. `ServeConn` serves a connection you accepted
yourself, and `ServeConnContext` takes the base context directly.

## listen

`listen.Unix(path)` returns a `net.Listener` on a Unix-domain socket
for the current user only:

- The socket file is made mode 0600 as soon as it exists.
- On Linux, each accepted connection's peer uid is read with
  `SO_PEERCRED`; a connection from another user is closed and the
  listener carries on accepting. Elsewhere the file mode alone
  protects the socket.
- A stale socket left by a process that exited is removed first. A
  socket with a live listener behind it is an error, and so is a path
  holding anything other than a socket, which is left alone.
- Closing the listener removes the socket file.
- A path longer than `listen.MaxUnixPathLen` (107 bytes, the limit of
  `sun_path`) is an error; `listen.CheckUnixPath` checks one before
  you dial or listen.

Set `server.Server.ConnContext` to `listen.ConnContext`, and a backend
reads the peer's uid with `listen.PeerUID(ctx)`.

## ns

A `*ns.Namespace` is a tree of bind points. Each bind point has one or
more layers; a path that crosses several layers is a union directory.

| Call | Does |
|---|---|
| `BindFS(fs, subpath, dst, disp)` | Binds a `server.FileSystem` (its `subpath`) at `dst`. |
| `BindPath(ctx, srcs, dst, disp)` | Binds what is at `srcs` in the namespace itself at `dst`, as Plan 9's `bind` does. Several sources make a union. |
| `...Opts` variants | `BindOpts{ReadOnly: true}` makes the bind refuse writes (EROFS); `Spec` labels the source for `Binds`. |
| `Unbind(dst)` | Removes what was bound at `dst`. |
| `Clone()` | A private copy: binds in it don't affect the original. |
| `Binds()`, `Log()`, `OnBind(fn)` | What is bound where, and a log of binds as they happen. |
| `Resolve(ctx, path)` | Which layer serves a path. |
| `HostPath(ctx, path)` | The real OS path behind a namespace path, if there is one (for directories bound through `ns.NewDirFS`). |
| `Subtree(path, readOnly)` | A `server.FileSystem` serving only `path`, as its root. |

- **Dispositions.** `ns.Replace` makes the new layer the only one at
  `dst`; `ns.Before` puts it in front of what is there; `ns.After`
  behind. A union directory lists the entries of all its layers; for
  a name in more than one, the first layer wins. A create goes to the
  first layer.
- A name no layer has is ENOENT; a write through a read-only bind is
  EROFS.
- `..` is not supported between bind points inside the namespace's own
  tree (two bound trees can disagree about what is up). Within a bound
  file system, `..` is that file system's business.
- `ns.FromFid(root)` turns a remote server's attach fid into a
  `server.FileSystem`, so it can be bound like a local one.
- `ns.Unstamped(fs)` hides the namespace's internal device numbers;
  wrap a namespace in it before serving it to another process.
- `ns.WithUser(name)` sets the owner reported for the namespace's own
  directories (default `ns.DefaultUser`, "ns").

## Command-line tools

### 9ps

```
9ps [-addr host:port] [-root dir | -mem]
```

| Flag | Default | Meaning |
|---|---|---|
| `-addr` | `:5640` | The TCP address to listen on. The default is every interface. |
| `-root` | `.` | The directory to serve (through `dirfs`). |
| `-mem` | off | Serve an empty in-memory tree (`memfs`) instead. |

There is no authentication and no access control beyond the file
permissions of the user running it: anyone who reaches the address can
read and change the tree.

### 9pc

```
9pc [-net tcp|unix] [-addr host:port|path] [-uname name] [-aname tree] <command> ...
```

| Command | Does |
|---|---|
| `ls <path>` | Lists a directory: type, length, name. |
| `cat <path>` | Prints a file. |
| `get <remote> <local>` | Copies a file from the server. |
| `put <local> <remote>` | Copies a file to the server, creating or replacing it. |

| Flag | Default | Meaning |
|---|---|---|
| `-net` | `tcp` | `tcp` or `unix`. |
| `-addr` | `localhost:5640` | The server's address, or the socket path with `-net unix`. |
| `-uname` | `glenda` | The user name to attach as. |
| `-aname` | (empty) | The tree to attach to, for a server that serves several. |

`9pc` speaks plain 9P2000.

## Testing your own backend

- Serve it to a `client.Client` over `net.Pipe()`, as
  [`examples/hellofs`](../examples/hellofs/hellofs_test.go)'s test
  does, and test it with and without `client.WithUnixExtensions()`.
- [9ramfs](https://github.com/sandgorgon/9ramfs)'s
  `internal/conformance` suite runs one set of tests against any
  backend, and is a good model for a thorough one.
- Run `go test -race`: requests reach a backend concurrently.
