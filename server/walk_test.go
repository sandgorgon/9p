package server_test

import (
	"context"
	"net"
	"testing"

	p9 "github.com/sandgorgon/9p"
	"github.com/sandgorgon/9p/examples/memfs"
	"github.com/sandgorgon/9p/server"
)

// rpcReply sends m and returns the reply, an Rerror included.
func (r *rawConn) rpcReply(tag p9.Tag, m p9.Message) p9.Message {
	r.t.Helper()
	if err := p9.WriteMessage(r.conn, p9.Marshal(tag, m)); err != nil {
		r.t.Fatalf("write %v: %v", m.MsgType(), err)
	}
	raw, err := p9.ReadMessage(r.conn, 1<<20)
	if err != nil {
		r.t.Fatalf("read reply to %v: %v", m.MsgType(), err)
	}
	_, reply, err := p9.Unmarshal(raw)
	if err != nil {
		r.t.Fatalf("unmarshal reply to %v: %v", m.MsgType(), err)
	}
	return reply
}

// statName stats fid and returns its name, or "" with ok false if the
// server answers with an Rerror (an unknown fid, say).
func (r *rawConn) statName(tag p9.Tag, fid p9.Fid) (name string, ok bool) {
	r.t.Helper()
	switch reply := r.rpcReply(tag, &p9.TstatFcall{Fid: fid}).(type) {
	case *p9.RstatFcall:
		return reply.Stat.Name, true
	case *p9.RerrorFcall:
		return "", false
	default:
		r.t.Fatalf("stat: unexpected %v", reply.MsgType())
		return "", false
	}
}

// TestShortWalkLeavesFidsAlone: walk(5) says a walk that stops short
// leaves newfid unaffected. A short walk to a new fid must not bind it,
// and a short walk of a fid onto itself must not move it.
func TestShortWalkLeavesFidsAlone(t *testing.T) {
	fs := memfs.New()
	root, err := fs.Attach(context.Background(), "glenda", "")
	if err != nil {
		t.Fatal(err)
	}
	d, err := root.Create(context.Background(), "d", p9.DMDIR|0o755, p9.OREAD)
	if err != nil {
		t.Fatal(err)
	}
	d.Close()

	cc, sc := net.Pipe()
	go func() {
		defer sc.Close()
		(&server.Server{FS: fs}).ServeConn(sc)
	}()
	t.Cleanup(func() { cc.Close() })
	r := &rawConn{t: t, conn: cc}
	r.rpc(p9.NoTag, &p9.TversionFcall{Msize: 8192, Version: p9.Version})
	r.rpc(1, &p9.TattachFcall{Fid: 1, Afid: p9.NoFid, Uname: "glenda"})
	rootName, _ := r.statName(2, 1)

	// To a new fid: it stays unbound.
	rw, ok := r.rpcReply(3, &p9.TwalkFcall{Fid: 1, Newfid: 2, Wname: []string{"d", "missing"}}).(*p9.RwalkFcall)
	if !ok || len(rw.Wqid) != 1 {
		t.Fatalf("short walk: got %+v, want an Rwalk with one qid", rw)
	}
	if name, ok := r.statName(4, 2); ok {
		t.Errorf("after a short walk, newfid is bound (to %q); want it unused", name)
	}

	// Onto itself: the fid stays where it was.
	rw, ok = r.rpcReply(5, &p9.TwalkFcall{Fid: 1, Newfid: 1, Wname: []string{"d", "missing"}}).(*p9.RwalkFcall)
	if !ok || len(rw.Wqid) != 1 {
		t.Fatalf("short walk onto itself: got %+v, want an Rwalk with one qid", rw)
	}
	if name, ok := r.statName(6, 1); !ok || name != rootName {
		t.Errorf("after a short walk onto itself, the fid is at %q (ok %v); want it still at the root %q", name, ok, rootName)
	}

	// A whole walk still binds newfid.
	r.rpc(7, &p9.TwalkFcall{Fid: 1, Newfid: 3, Wname: []string{"d"}})
	if name, ok := r.statName(8, 3); !ok || name != "d" {
		t.Errorf("after a whole walk, newfid is at %q (ok %v); want d", name, ok)
	}
}
