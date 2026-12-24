// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build !darwin || ios

package wkwebview

func nativeNetwork() network { return nil }
