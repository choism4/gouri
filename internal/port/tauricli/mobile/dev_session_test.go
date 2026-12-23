// SPDX-License-Identifier: Apache-2.0 OR MIT
package mobile

import (
	"context"
	"errors"
	"io"
	"testing"
)

type sessionProbe struct {
	killErr              error
	kills, waits, closes int
}

func (p *sessionProbe) Kill() error                 { p.kills++; return p.killErr }
func (p *sessionProbe) Wait() (int, error)          { p.waits++; return 0, nil }
func (p *sessionProbe) ManuallyKilledProcess() bool { return p.kills > 0 }
func (p *sessionProbe) Close() error                { p.closes++; return nil }
func TestDevSessionOwnership(t *testing.T) {
	for _, mode := range []string{"kill failed", "launch failed", "cancel during launch"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var s DevSession
			p := &sessionProbe{}
			fail := errors.New("test failure")
			err := s.Replace(ctx, func() (DevProcess, io.Closer, error) {
				switch mode {
				case "launch failed":
					return p, p, fail
				case "cancel during launch":
					cancel()
				}
				return p, p, nil
			})
			switch mode {
			case "kill failed":
				if err != nil {
					t.Fatal(err)
				}
				p.killErr = fail
				err = s.Replace(ctx, func() (DevProcess, io.Closer, error) { t.Fatal("replacement after failed kill"); return nil, nil, nil })
				if !errors.Is(err, fail) || p.waits != 0 {
					t.Fatal("must not wait on live child")
				}
				p.killErr = nil
			case "launch failed":
				if !errors.Is(err, fail) {
					t.Fatal(err)
				}
			case "cancel during launch":
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if p.waits != 1 || p.closes != 1 {
				t.Fatalf("waits=%d closes=%d", p.waits, p.closes)
			}
		})
	}
}

type delayedWait struct {
	*sessionProbe
	waiting, release chan struct{}
}

func (p *delayedWait) Wait() (int, error) { close(p.waiting); <-p.release; return 0, nil }
func TestOptionsClosedBeforeWait(t *testing.T) {
	var s DevSession
	p := &delayedWait{&sessionProbe{}, make(chan struct{}), make(chan struct{})}
	if err := s.Replace(context.Background(), func() (DevProcess, io.Closer, error) { return p, p, nil }); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Close() }()
	<-p.waiting
	if p.closes != 1 {
		t.Error("options still available during child wait")
	}
	close(p.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
