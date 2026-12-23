// SPDX-License-Identifier: Apache-2.0 OR MIT
// Go ownership for mobile development sessions. The upstream watcher is serial.
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"sync"
)

// DevSession owns one child and its options server. Its zero value is ready.
// Keep state updates and builds inside Replace. Do not copy after first use.
type DevSession struct {
	mu      sync.Mutex
	child   DevProcess
	options io.Closer
	closed  bool
}

func (s *DevSession) stop() error {
	var err error
	if s.options != nil {
		err = errors.Join(err, s.options.Close())
		s.options = nil
	}
	if s.child != nil {
		if killErr := s.child.Kill(); killErr == nil {
			_, waitErr := s.child.Wait()
			err = errors.Join(err, waitErr)
			s.child = nil
		} else {
			err = errors.Join(err, killErr)
		}
		// A failed kill keeps ownership for a retry. Never wait on a live child.
	}
	return err
}

// Replace finishes the previous generation before starting the next. Resources
// returned alongside an error or after cancellation are still owned here.
// Launch must cooperate with cancellation and Wait must return after Kill.
// Revoke options before either potentially blocking operation on the child.
func (s *DevSession) Replace(ctx context.Context, launch func() (DevProcess, io.Closer, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return io.ErrClosedPipe
	}
	if err := s.stop(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var err error
	s.child, s.options, err = launch()
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return errors.Join(err, s.stop())
	}
	return nil
}

// Close waits for any in-flight launch and prevents later callbacks starting work.
func (s *DevSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return s.stop()
}

// DevURLOverlay is the configuration update applied before setup and sent to the IDE.
func DevURLOverlay(u *url.URL) string {
	b, _ := json.Marshal(map[string]map[string]string{"build": {"devUrl": u.String()}})
	return string(b)
}
