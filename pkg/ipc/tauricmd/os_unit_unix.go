//go:build !windows

package tauricmd

import "bytes"

const osFamily = "Unix"

type osUnit = byte

func compareOSStrings(a, b OSString) int { return bytes.Compare(a, b) }
