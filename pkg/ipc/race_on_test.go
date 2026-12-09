//go:build race

package ipc

// raceEnabled reports a -race build, whose instrumentation slows the
// bundler several times over.
const raceEnabled = true
