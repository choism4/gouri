//go:build windows && !gouri_port

package runtime

import desktop "github.com/choism4/gouri/pkg/runtime/windows"

type fixtureTaskBase = desktop.SchemeTask
type fixtureDesktop = desktop.App
