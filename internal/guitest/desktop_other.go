//go:build !windows

package guitest

import "time"

func acquireDesktop(time.Time, string) (release func(), err error) { return func() {}, nil }
