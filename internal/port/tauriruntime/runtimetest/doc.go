// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package runtimetest has the rules of the runtime contract as a test, and a runtime without a window
// system that keeps to them.
//
// Check takes any tauriruntime.RuntimeType and tests the rules of "The runtime contract" in
// port/ARCHITECTURE.md. Fake is for the tests of what is written against the contract. Both are only
// for tests.
package runtimetest
