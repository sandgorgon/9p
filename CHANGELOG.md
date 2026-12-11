# Changelog

All notable changes to this project are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project intends to follow [Semantic Versioning](https://semver.org/)
once a first tagged release is cut.

## [Unreleased]

## [0.12.3] - 2026-12-11

### Added

- Documentation for newcomers and for people building on 9p: a
  [guide](docs/GUIDE.md) (9P in five ideas, `9ps` and `9pc`, a client
  and a small server in Go, Unix sockets, namespaces) and a
  [reference](docs/REFERENCE.md) (packages, protocol coverage,
  9P2000.u and its compatibility, walks, fids, errors, cancellation,
  `listen`, `ns`, the tools' flags).
- `examples/hellofs`, the guide's worked example: a read-only
  directory holding one file, with a test.
- `9ps` and `9pc` binaries for Linux and macOS (amd64 and arm64) on
  each release, and release notes taken from this CHANGELOG.

### Changed

- `9pc -h` lists its commands as well as its flags.
- The README is titled 9p, names packages by import path, says what
  9P2000.u adds (symlinks, numeric ids and errnos, not only symlinks),
  links the new docs, and describes the rest of the 9 family.

## [0.12.2] - 2026-12-10

### Fixed

- `client`: a walk that stops part-way (a short Rwalk, which 9P sends
  with no reason) was always "not found", even when the name it
  stopped at was refused for another reason, such as permission
  denied. On a 9P2000.u connection the client now walks again to the
  name and tries it alone, and returns the server's error for it, with
  its errno: `errors.Is(err, fs.ErrPermission)` works for a name deep
  in a path as it already did for the first. It costs two or three
  more requests, only when a walk fails. If the server's error has no
  errno, the walk still fails with the same "not found" error as
  before, which matches `fs.ErrNotExist`. Plain 9P2000 connections are
  unchanged.
- `server`: a walk that stopped short bound newfid to the last file it
  reached, where walk(5) says newfid is unaffected. With newfid equal
  to fid, that moved the client's own fid partway down the path. Only
  a walk of every name binds newfid now. 9p's client always clunks
  newfid after a short walk, so it works with either behaviour; a
  client that follows walk(5) no longer has a fid moved under it or
  bound without its knowledge.

## [0.12.1] - 2026-12-10

### Fixed

- `ns`: a directory read through a remote fid (`FromFid`) passed the
  remote server's bytes through, encoded in the version of the
  client's connection, so a reader on the other version (a 9P2000.u
  client of a namespace whose remote was dialed with plain 9P2000, or
  the reverse, or an in-process `ReadDirEntries`) failed with "message
  truncated" or "trailing bytes after message". The listing is now
  decoded by the client and encoded for the reader.
- `client`: the error for a walk that stops part-way (`client: walk:
  "x" not found`, from a short Rwalk) now matches `fs.ErrNotExist`,
  as a 9P2000.u Rerror for a missing first name already does.

## [0.12.0] - 2026-12-10

### Added

- 9P2000.u errors carry an errno. `RerrorFcall.Errno` is sent and
  read on 9P2000.u connections, in Linux numbering whatever the OS
  (`p9.ErrnoToWire`/`ErrnoFromWire` translate; ENOTEMPTY is 39 on the
  wire, 66 on macOS). A server sends the errno that a backend's error
  wraps (any `syscall.Errno` found with `errors.As`, such as
  `*fs.PathError`'s), and an unknown fid is EBADF. A client's
  `*RerrorFcall` still prints the server's message, and now also
  unwraps to the errno, so `errors.Is(err, fs.ErrExist)` works. A
  relayed `*RerrorFcall` keeps its errno. Plain 9P2000 is unchanged.
- `TattachFcall.NUname` and `TauthFcall.NUname`, the 9P2000.u numeric
  user id; the client sends `p9.NoUid` (none), and the server ignores
  it.
- `ns`: a name no layer has is ENOENT and a read-only bind is EROFS,
  with the same messages as before.

### Changed

- **The 9P2000.u wire format of Rerror, Tattach and Tauth**, which now
  have the fields the 9P2000.u spec gives them. A 9P2000.u peer on
  v0.11.0 or older cannot talk 9P2000.u to one on this version; plain
  9P2000 connections are not affected.

## [0.11.0] - 2026-12-10

### Added

- `listen` package: `listen.Unix(path)` listens on a Unix-domain socket
  only the same user can connect to (the socket is chmod 0600, and on
  Linux each connection's peer uid is checked with SO_PEERCRED). It
  removes a stale socket left by a crashed server, refuses to take over
  a live one or to remove a path that is not a socket, and checks the
  107-byte path limit (`CheckUnixPath`). `listen.ConnContext` plugs into
  `server.Server.ConnContext`, and `listen.PeerUID(ctx)` gives a backend
  the peer's uid. Moved from 9sh's `remote.ListenUnix` so every
  9-family server shares one implementation.

### Fixed

- `server`: a connection that ends now closes every fid it still held,
  as if the client had clunked them, after cancelling and waiting for
  its in-flight requests. Before, the fid table was dropped and
  `File.Close` never ran, so a client that crashed or disconnected left
  backend per-fid state (remove-on-close, exclusive opens, open
  handles) behind forever.
- `server`: a Tversion that resets the session now closes every fid
  and cancels outstanding requests, per the spec. Before, it dropped
  the fid table without closing anything.
- `server`: a Tread's count is clamped so the reply fits in the
  negotiated msize. Before, the server allocated whatever the client
  asked for, so one Tread with a count of 0xFFFFFFFF made it allocate
  4 GiB.

## [0.10.0] - 2026-10-07

### Added

- `ns` package: a Plan 9 style namespace, extracted from 9sh. A
  `Namespace` is a bind tree (`BindFS`, `BindPath`, `Unbind`) with
  before/after/replace union directories, read-only binds, `Clone` for
  a private copy, a bind log with an `OnBind` hook, and `Binds`/
  `Resolve`/`HostPath` introspection. It is itself a
  `server.FileSystem`, so a service can serve its own namespace.
  `ns.FromFid` adapts a dialed peer's attach root into a
  `server.FileSystem`, so another 9P service can be grafted in with
  `BindFS`. The owner reported for synthetic directories is
  configurable (`WithUser`); a bind's source label is an opaque string
  supplied by the caller. Its wrappers and `FromFid` files implement
  `server.Cloner`, so cloned fids keep independent open state through a
  namespace. Shell-specific pieces (the `/ns` introspection filesystem,
  kyu-formatted bind text) stay in 9sh.
- `server.Cloner`, an optional interface for a `File` that holds
  per-fid state (an open handle, say). A zero-name `Twalk` clones a
  fid; the server used to hand the clone the very same `File` instance,
  so opening both fids and clunking one clobbered the other's state.
  When the source `File` implements `Cloner`, the walk now calls
  `Clone` and gives the new fid the result. Backends without per-fid
  state are unaffected and keep sharing the instance.

### Fixed

- `examples/dirfs` kept its open handle on the `File` shared by a fid
  and its clone, so closing a clone made reads through the original
  fail with "read of unopened file". It now implements `Cloner`.
- `TestMaxConcurrentRequestsLimitsConcurrency` had a flaky deadlock:
  it interleaved `Walk` and async `Stat` calls, and since `Twalk` is
  itself gated by the concurrency semaphore, two `Stat`s could claim
  both slots before the last `Walk` ran, deadlocking the test's own
  goroutine (the one that had to close `release` to unblock them).
  Test-only; no server behavior changed. Fixed by cloning all fids
  up front, matching the sibling flush regression tests.

## [0.9.1] - 2026-09-09

### Fixed

- README and package doc comments still said 9P2000.u wasn't
  supported ("no `.u`... extensions"), left over from before 0.9.0
  added optional symlink support. README now documents the extension
  (opting in via `client.WithUnixExtensions()`, and a backend opting
  in via `server.SymlinkFile`) instead of denying it exists, and the
  `p9`/`client`/`server`/`dirfs`/`memfs` package doc comments mention
  it too.

## [0.9.0] - 2026-09-09

### Added

- Optional 9P2000.u support: symlinks as first-class objects, not
  just a `dirfs`-level containment concern (see 0.8.0's fix). A
  client requests it via `client.WithUnixExtensions()`; a server
  that doesn't understand `9P2000.u` is handled gracefully — the
  handshake falls back to plain 9P2000 and every existing caller's
  wire behavior is byte-for-byte unchanged.
  - `p9.VersionU`, `p9.DMSYMLINK`/`Mode.IsSymlink`,
    `p9.QTSYMLINK`/`Qid.IsSymlink`, and an `Extension` field
    (plus `Nuid`/`Ngid`/`Nmuid`) on `p9.Stat`, present on the wire
    only when the connection negotiated `9P2000.u`.
  - `client.Fid.Symlink`/`SymlinkContext` and
    `client.Client.Symlink`/`SymlinkContext` create a symlink and
    return its `Qid`; `Stat`'s `Extension` field carries the target.
  - `server.SymlinkFile`, an optional interface (like
    `http.Hijacker`) a `server.File` can implement to support
    `Tcreate`-with-`DMSYMLINK` — `server.File`/`FileSystem`
    themselves are unchanged, so no existing implementer breaks.
  - `examples/dirfs` and `examples/memfs` both implement
    `SymlinkFile`; `dirfs` rejects `Open` on a symlink (a
    well-behaved client Stats/Walks one, never opens it directly).

## [0.8.0] - 2026-09-09

### Added

- `client.File.Rename`/`RenameContext` and `File.Remove`/
  `RemoveContext`, wrapping `Fid.WStat`/`Fid.Remove` so a caller
  holding a `*File` (the only thing `Open`/`Create` ever return) can
  reach both without an exported path to the underlying `*Fid`.
  Unblocks atomic-rename writes and lock-file release from the
  public client API.

### Fixed

- `examples/dirfs`: path confinement (`within()` plus `filepath.Join`
  + `os.Lstat`/`OpenFile`/`Rename`) only checked the *intended* joined
  path string, so a symlink planted at an intermediate path component
  (e.g. `<root>/vendor` → `/etc`) could still be followed out of
  `root` at syscall time. `dirfs` now resolves every path through an
  `os.Root` opened on the exported directory, which refuses to follow
  an escaping symlink by construction.

## [0.7.1] - 2026-08-30

### Fixed

- `cmd/9pc`: `put` always went through Walk-parent + `Create` before
  opening the remote file for write, but `Tcreate` on an existing
  name is a protocol error, so `put` aborted on any remote path that
  already existed (e.g. a server exposing a file meant to be edited
  in place, not created). `put` now tries `Open` first and only
  falls back to Walk+Create when the file doesn't exist yet.

## [0.7.0] - 2026-08-30

### Added

- `client.Fid.OpenFile`/`OpenFileContext` and `Fid.CreateFile`/
  `CreateFileContext`, returning an I/O-capable `*File` positioned at
  the fid instead of just a `Qid`. A caller that already holds a
  walked `*Fid` (cheap, no I/O) can now get I/O on it directly,
  instead of discarding the fid and re-walking by path string via
  `Client.Open`/`Client.Create` just to obtain a `*File` — removing
  one `Twalk` round-trip per open. `Client.Open`/`Client.Create` are
  now implemented in terms of the new methods.

## [0.6.0] - 2026-08-29

### Added

- `cmd/9pc`: a `-net` flag (default `tcp`), passed through to
  `client.Dial` alongside `-addr`. `client.Dial`'s `network` parameter
  was already a plain `net.Dial` passthrough, so `-net unix` with
  `-addr` set to a socket path works today with no `client` changes —
  the CLI just never exposed the option. Lets `9pc` script against a
  local 9P server over a Unix domain socket instead of requiring a
  TCP port.

## [0.5.0] - 2026-08-24

### Added

- `server.Server.MaxConcurrentRequests`: caps how many requests from
  one connection are dispatched into `FS` at once. 9P2000 lets a
  client pipeline any number of tagged requests on a single
  connection, and until now `Server` spawned an unconditional
  goroutine into `FS` for every one it read, with no way for a caller
  to bound that. Zero (the default) keeps today's unlimited behavior.
  `Tflush` is always exempt from the limit, so a client can still
  cancel a request holding a slot even at the concurrency cap.

### Changed

- Bumped the fuzz smoke test's `-fuzztime` from 20s to 30s (CI and
  `CONTRIBUTING.md` both), after it flaked once on a `master` CI run
  with `context deadline exceeded` right at the 20s boundary — no
  crasher found, just the fuzz engine's own deadline racing against
  `-fuzztime`'s cutoff on a loaded runner.

## [0.4.0] - 2026-08-23

### Fixed

- `server`: `Tclunk` and `Tremove` discarded whatever error
  `File.Close` returned, always replying success regardless — despite
  `File`'s own doc comment promising every method's error reaches the
  client as an `Rerror`. `Tclunk` now reports a `Close` error as an
  `Rerror`; `Tremove` does the same when `Remove` itself succeeded but
  the `Close` that follows it doesn't. The fid is released either way
  in both cases, matching normal 9P2000 clunk semantics.

## [0.3.0] - 2026-08-23

### Added

- `client.Client.Create`/`CreateContext`: the write-side counterpart
  to `Client.Open` — walks to path's parent, creates its final
  element there, and returns a `*File` open for I/O on it. Previously
  `Fid.Create` existed at the wire level but nothing in the public API
  could read or write the file it created.

### Changed

- Bumped `go.mod`'s `go` directive from 1.22 to 1.26.

## [0.2.1] - 2026-08-23

### Fixed

- `client.File.ReadDir`/`ReadDirContext`: silently returned an
  incomplete listing, with no error, for any directory whose encoded
  entries didn't fit in one negotiated-`msize` read. `ReadDirContext`
  went through the same `readAt` helper used for regular file reads,
  which treats a reply shorter than requested as end-of-file — correct
  for `io.ReaderAt`, but wrong for directory reads: `server.MarshalDir`
  (added in 0.2.0) only ever returns whole `Stat` entries, so it
  returns fewer bytes than requested on essentially every read short
  of the last. `ReadDirContext` now issues its own `Tread` calls and
  stops only on a truly empty reply, matching the 9P2000 directory-read
  convention.

## [0.2.0] - 2026-08-23

### Added

- `server.Server.ConnContext`: an optional hook, called once per
  accepted connection before its requests are served, to build that
  connection's base `context.Context` — for per-connection data such
  as a TLS client identity to reach `FileSystem.Attach` and every
  `File` method. Mirrors `net/http.Server.ConnContext`.
- `server.Server.ServeConnContext`: `ServeConn` with an explicit base
  context, for callers that build their own per-connection context by
  hand instead of going through `Serve`/`ConnContext`.
- `server.MarshalDir`: encodes a `[]p9.Stat` and a client-requested
  offset/buffer into a directory `Read` reply, handling the
  whole-entries-only, never-split-a-Stat-blob contract 9P2000
  directory reads require so a `server.File` implementation doesn't
  have to reimplement that bookkeeping itself.

### Fixed

- `examples/memfs` and `examples/dirfs`: directory `Read` could split
  a `Stat` blob across a read boundary when a directory's listing
  exceeded the client's requested buffer size, corrupting the reply
  (`client.File.ReadDir` would fail with "truncated entry"). Both now
  use `server.MarshalDir`, which returns whole entries only.

## [0.1.0] - 2026-08-20

Initial release.

### Added

- `p9`: 9P2000 wire encoding — message types, `Marshal`/`Unmarshal`,
  `Qid`, `Stat`, `Mode`, with round-trip tests and a `FuzzUnmarshal`
  target guarding against panics on malformed input.
- `p9/client`: a 9P2000 client — dial or wrap a connection, `Attach`,
  batched `Walk`, `Open`/`Create`/`Stat`/`WStat`/`Remove`, and a
  `File` implementing `io.Reader`/`Writer`/`ReaderAt`/`WriterAt`/
  `Seeker`/`Closer`.
- `p9/server`: a 9P2000 server built on a small `FileSystem`/`File`
  backend interface — handles fid bookkeeping, multi-element walk
  batching, and per-request `Tflush` cancellation.
- `p9/examples/memfs`: an in-memory `server.FileSystem` backend, used
  as both a demo and the server package's test fixture.
- `p9/examples/dirfs`: a `server.FileSystem` backend exporting a real
  local directory, with path-traversal protection.
- `p9/cmd/9ps`: a CLI to serve a directory (or an in-memory
  filesystem) over TCP.
- `p9/cmd/9pc`: a bare CLI client (`ls`, `cat`, `get`, `put`).
- `README.md`, `CONTRIBUTING.md`, and an MIT `LICENSE`.
- GitHub Actions CI: build, vet, `gofmt` check, `go test -race`, and
  a `FuzzUnmarshal` smoke run on every push and pull request.

### Changed

- Module path set to `github.com/sandgorgon/9p` (was the bare `p9`),
  so `go get github.com/sandgorgon/9p` works.

[Unreleased]: https://github.com/sandgorgon/9p/compare/v0.1.0...master
[0.1.0]: https://github.com/sandgorgon/9p/releases/tag/v0.1.0
