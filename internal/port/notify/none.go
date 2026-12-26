//go:build ios || !(linux || darwin || windows)

package notify

import "errors"

// Watcher is not translated for this system.
type Watcher struct{}

func New(Handler) (*Watcher, error) {
	return nil, &Error{Err: errors.New("files cannot be watched on this system")}
}

func (*Watcher) Watch(string, bool) error { return nil }
func (*Watcher) Close()                   {}
