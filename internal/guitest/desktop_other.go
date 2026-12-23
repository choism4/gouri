//go:build !windows

package guitest

import "time"

func acquireDesktop(time.Time) (release func(), err error) { return func() {}, nil }
