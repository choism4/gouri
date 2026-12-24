//go:build !gouri_port || (!darwin && !windows && !linux) || ios || android

package main

import "github.com/choism4/gouri/pkg/core"

func attachHostObserver(core.App) bool { return false }
