package linux

// StartMediaLoopbackForTest starts a media loopback in front of handlers
// (by scheme), running main-thread work on a goroutine, so external tests can
// wire it to real handlers such as protocol.AssetHandler (which imports this
// package). It returns the base URL (<origin>/<token>/) and a stop function.
func StartMediaLoopbackForTest(handlers map[string]SchemeHandler) (base string, stop func() error, err error) {
	m := newMediaLoopback(nil, func(scheme string) SchemeHandler { return handlers[scheme] }, func(fn func()) { go fn() })
	base, err = m.ensureStarted()
	if err != nil {
		return "", nil, err
	}
	return base, m.Close, nil
}
