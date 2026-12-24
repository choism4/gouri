//go:build windows

// SPDX-License-Identifier: Apache-2.0 OR MIT

package helpers

func testUnsupportedLockErrors() []error {
	return []error{errorInvalidFunction}
}

func testContendedLockError() error {
	return errorLockViolation
}
