package client_test

import (
	"errors"
	"io/fs"
	"testing"

	p9 "github.com/sandgorgon/9p"
)

// TestShortWalkMatchesNotExist: a walk that stops part-way (a short
// Rwalk, not an Rerror) gives an error that matches fs.ErrNotExist,
// with its message unchanged.
func TestShortWalkMatchesNotExist(t *testing.T) {
	c := newUnixTestClient(t)
	root, err := c.Attach("glenda", "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := c.Create("/d", p9.DMDIR|0o755, p9.OREAD)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	_, err = root.Walk("d", "missing")
	if err == nil || err.Error() != `client: walk: "missing" not found` || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("short walk error = %v, want the same message, matching fs.ErrNotExist", err)
	}
}
