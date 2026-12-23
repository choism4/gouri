//go:build darwin && !ios && !gouri_port

package runtime

import desktop "github.com/choism4/gouri/pkg/runtime/darwin"

type fixtureTaskBase = desktop.SchemeTask
type fixtureDesktop = desktop.App
