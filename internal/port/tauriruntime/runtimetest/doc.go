// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package runtimetest has the rules of the runtime contract as a test, and a runtime without a window
// system that keeps to them.
//
// Check takes any tauriruntime.RuntimeType and tests the rules of "The runtime contract" in
// port/ARCHITECTURE.md. Fake is for the tests of what is written against the contract. Both are only
// for tests.
//
// A test that calls CreateWindow of a Fake, or of another runtime without real windows, begins with
// guitest.Headless(t, "reason"). The guard of the tests that open windows (internal/guitest) goes by the
// name of the method and cannot tell. A test that gives Check a runtime with real windows begins with
// guitest.Require(t).
package runtimetest
