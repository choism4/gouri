//go:build linux && !gouri_port

package runtime

import desktop "github.com/choism4/gouri/pkg/runtime/linux"

type fixtureTaskBase = desktop.SchemeTask
type fixtureDesktop = desktop.App
