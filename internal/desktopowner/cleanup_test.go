package desktopowner

import (
	"errors"
	"slices"
	"testing"
)

type noted struct {
	name string
	to   *[]string
	err  error
}

func (n *noted) Close() error {
	*n.to = append(*n.to, n.name)
	Forget(n) // as single_instance does
	return n.err
}

func TestCleanup(t *testing.T) {
	var closed []string
	a, b, c := &noted{"a", &closed, errors.New("fault")}, &noted{"b", &closed, nil}, &noted{"c", &closed, nil}
	OnCleanup(a)
	OnCleanup(b)
	OnCleanup(c)
	_ = b.Close()
	Cleanup()
	Cleanup()
	if !slices.Equal(closed, []string{"b", "a", "c"}) {
		t.Errorf("closed %q", closed)
	}
}
