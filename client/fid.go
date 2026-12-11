package client

import (
	"context"
	"errors"
	"fmt"
	"syscall"

	p9 "github.com/sandgorgon/9p"
)

// Fid is a client handle for a file on the server, analogous to a
// file descriptor before it has been opened.
type Fid struct {
	c   *Client
	fid p9.Fid
}

// Walk clones f to a new Fid positioned at the path named by names,
// relative to f. Twalk messages are limited to p9.MaxWElem elements,
// so a long path is walked in batches transparently.
func (f *Fid) Walk(names ...string) (*Fid, error) {
	return f.WalkContext(context.Background(), names...)
}

func (f *Fid) WalkContext(ctx context.Context, names ...string) (*Fid, error) {
	newfid := f.c.allocFid()
	cur := f.fid

	if len(names) == 0 {
		if _, err := f.walkBatch(ctx, cur, newfid, nil); err != nil {
			return nil, err
		}
		return &Fid{c: f.c, fid: newfid}, nil
	}

	for i := 0; i < len(names); i += p9.MaxWElem {
		end := min(i+p9.MaxWElem, len(names))
		batch := names[i:end]
		rw, err := f.walkBatch(ctx, cur, newfid, batch)
		if err != nil {
			if i > 0 {
				f.c.clunkQuiet(newfid)
			}
			return nil, err
		}
		if len(rw.Wqid) < len(batch) {
			walked, name := names[:i+len(rw.Wqid)], batch[len(rw.Wqid)]
			var err error = &walkError{name: name}
			if f.c.unix.Load() {
				if reason := f.walkReason(ctx, walked, name); reason != nil {
					err = reason
				}
			}
			f.c.clunkQuiet(newfid)
			return nil, err
		}
		cur = newfid
	}
	return &Fid{c: f.c, fid: newfid}, nil
}

// walkReason finds out why a walk stopped short at name. 9P says why
// only when a walk's first name fails (an Rerror); a later name just
// ends the walk short. So this walks from f again through walked, the
// names that worked, then tries name alone, which the server answers
// with an Rerror. It returns that Rerror if it carries an errno, and
// nil if it tells nothing more: no errno, the walk to name's directory
// failed this time, or name has appeared in the meantime. Only worth
// it on 9P2000.u, where an Rerror carries an errno.
//
// It starts from f rather than from where the short walk left off:
// walk(5) leaves newfid untouched by a walk that stops short, but some
// servers (9p's own server among them) move it to where the walk
// stopped.
func (f *Fid) walkReason(ctx context.Context, walked []string, name string) error {
	parent := f.c.allocFid()
	from := f.fid
	for i := 0; i == 0 || i < len(walked); i += p9.MaxWElem {
		batch := walked[i:min(i+p9.MaxWElem, len(walked))]
		rw, err := f.walkBatch(ctx, from, parent, batch)
		if err == nil && len(rw.Wqid) < len(batch) {
			err = errShort
		}
		if err != nil {
			if from == parent || err == errShort {
				f.c.clunkQuiet(parent)
			}
			return nil
		}
		from = parent
	}
	defer f.c.clunkQuiet(parent)
	child := f.c.allocFid()
	rw, err := f.walkBatch(ctx, parent, child, []string{name})
	if err == nil {
		if len(rw.Wqid) == 1 {
			f.c.clunkQuiet(child)
		}
		return nil
	}
	var rerr *p9.RerrorFcall
	if errors.As(err, &rerr) && rerr.Errno != 0 {
		return err
	}
	return nil
}

// errShort marks a walk in walkReason that stopped short.
var errShort = errors.New("short walk")

func (f *Fid) walkBatch(ctx context.Context, from, to p9.Fid, names []string) (*p9.RwalkFcall, error) {
	reply, err := f.c.rpc(ctx, &p9.TwalkFcall{Fid: from, Newfid: to, Wname: names})
	if err != nil {
		return nil, err
	}
	rw, ok := reply.(*p9.RwalkFcall)
	if !ok {
		return nil, mismatchErr(p9.Rwalk, reply)
	}
	return rw, nil
}

func (c *Client) clunkQuiet(fid p9.Fid) {
	_, _ = c.rpc(context.Background(), &p9.TclunkFcall{Fid: fid})
}

// Open prepares f for I/O in the given mode and returns its Qid and
// the server's preferred I/O unit size (0 if the server has no
// preference).
func (f *Fid) Open(mode p9.Mode) (p9.Qid, uint32, error) {
	return f.OpenContext(context.Background(), mode)
}

func (f *Fid) OpenContext(ctx context.Context, mode p9.Mode) (p9.Qid, uint32, error) {
	reply, err := f.c.rpc(ctx, &p9.TopenFcall{Fid: f.fid, Mode: mode})
	if err != nil {
		return p9.Qid{}, 0, err
	}
	ro, ok := reply.(*p9.RopenFcall)
	if !ok {
		return p9.Qid{}, 0, mismatchErr(p9.Ropen, reply)
	}
	return ro.Qid, ro.Iounit, nil
}

// Create creates name under the directory f, then repositions f
// itself onto the new file, opened in mode — matching Tcreate's wire
// semantics, this does not allocate a new Fid.
func (f *Fid) Create(name string, perm p9.Mode, mode p9.Mode) (p9.Qid, uint32, error) {
	return f.CreateContext(context.Background(), name, perm, mode)
}

func (f *Fid) CreateContext(ctx context.Context, name string, perm p9.Mode, mode p9.Mode) (p9.Qid, uint32, error) {
	reply, err := f.c.rpc(ctx, &p9.TcreateFcall{Fid: f.fid, Name: name, Perm: perm, Mode: mode})
	if err != nil {
		return p9.Qid{}, 0, err
	}
	rc, ok := reply.(*p9.RcreateFcall)
	if !ok {
		return p9.Qid{}, 0, mismatchErr(p9.Rcreate, reply)
	}
	return rc.Qid, rc.Iounit, nil
}

// Symlink creates a symlink named name under the directory f,
// pointing at target, then repositions f itself onto the new
// symlink — matching Create's "repositions f itself" semantics,
// except the result isn't opened for I/O (a symlink isn't something
// you read/write directly; see Stat's Extension field for its
// target). Requires the connection to have negotiated 9P2000.u (see
// WithUnixExtensions).
func (f *Fid) Symlink(name, target string) (p9.Qid, error) {
	return f.SymlinkContext(context.Background(), name, target)
}

func (f *Fid) SymlinkContext(ctx context.Context, name, target string) (p9.Qid, error) {
	if !f.c.unix.Load() {
		return p9.Qid{}, errors.New("client: Symlink requires 9P2000.u")
	}
	reply, err := f.c.rpc(ctx, &p9.TcreateFcall{
		Fid:       f.fid,
		Name:      name,
		Perm:      p9.DMSYMLINK | 0777,
		Mode:      p9.OREAD,
		Extension: target,
	})
	if err != nil {
		return p9.Qid{}, err
	}
	rc, ok := reply.(*p9.RcreateFcall)
	if !ok {
		return p9.Qid{}, mismatchErr(p9.Rcreate, reply)
	}
	return rc.Qid, nil
}

// OpenFile is Open, but returns an I/O-capable *File positioned at f
// instead of just a Qid — f is consumed the same way Open leaves it
// (opened in mode), just without discarding the fid to get there.
func (f *Fid) OpenFile(mode p9.Mode) (*File, error) {
	return f.OpenFileContext(context.Background(), mode)
}

func (f *Fid) OpenFileContext(ctx context.Context, mode p9.Mode) (*File, error) {
	_, iounit, err := f.OpenContext(ctx, mode)
	if err != nil {
		return nil, err
	}
	return &File{fid: f, iounit: iounit}, nil
}

// CreateFile is Create, but returns an I/O-capable *File positioned
// at the newly created child instead of just a Qid — matching
// Create's own "repositions f itself onto the new file" semantics.
func (f *Fid) CreateFile(name string, perm, mode p9.Mode) (*File, error) {
	return f.CreateFileContext(context.Background(), name, perm, mode)
}

func (f *Fid) CreateFileContext(ctx context.Context, name string, perm, mode p9.Mode) (*File, error) {
	_, iounit, err := f.CreateContext(ctx, name, perm, mode)
	if err != nil {
		return nil, err
	}
	return &File{fid: f, iounit: iounit}, nil
}

// Stat fetches f's metadata.
func (f *Fid) Stat() (p9.Stat, error) {
	return f.StatContext(context.Background())
}

func (f *Fid) StatContext(ctx context.Context) (p9.Stat, error) {
	reply, err := f.c.rpc(ctx, &p9.TstatFcall{Fid: f.fid})
	if err != nil {
		return p9.Stat{}, err
	}
	rs, ok := reply.(*p9.RstatFcall)
	if !ok {
		return p9.Stat{}, mismatchErr(p9.Rstat, reply)
	}
	return rs.Stat, nil
}

// WStat updates f's metadata. Fields that should be left unchanged
// must be set to their "don't touch" wire values (an empty string
// for the string fields, ^uint32(0)/^uint64(0) for the numeric
// ones) per the 9P2000 spec — this package does not fill those in
// automatically.
func (f *Fid) WStat(st p9.Stat) error {
	return f.WStatContext(context.Background(), st)
}

func (f *Fid) WStatContext(ctx context.Context, st p9.Stat) error {
	_, err := f.c.rpc(ctx, &p9.TwstatFcall{Fid: f.fid, Stat: st})
	return err
}

// Remove removes the file and clunks f, even if the removal fails,
// per spec.
func (f *Fid) Remove() error {
	return f.RemoveContext(context.Background())
}

func (f *Fid) RemoveContext(ctx context.Context) error {
	_, err := f.c.rpc(ctx, &p9.TremoveFcall{Fid: f.fid})
	return err
}

// Clunk releases f without removing the underlying file.
func (f *Fid) Clunk() error {
	return f.ClunkContext(context.Background())
}

func (f *Fid) ClunkContext(ctx context.Context) error {
	_, err := f.c.rpc(ctx, &p9.TclunkFcall{Fid: f.fid})
	return err
}

// walkError reports a walk that stopped short: the server walked the
// names before name but not name itself, which 9P reports with a short
// Rwalk rather than an Rerror. It matches ENOENT (fs.ErrNotExist), as
// an Rerror for the same failure would on a 9P2000.u connection. On a
// 9P2000.u connection it is used only when walkReason cannot learn the
// real reason; on plain 9P2000 it is always used.
type walkError struct{ name string }

func (e *walkError) Error() string { return fmt.Sprintf("client: walk: %q not found", e.name) }
func (e *walkError) Unwrap() error { return syscall.ENOENT }
