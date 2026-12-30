//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Env is Tauri's managed launch environment. ArgsOS includes the executable
// at index zero. On Linux AppImageSet and AppDirSet distinguish an empty
// APPIMAGE or APPDIR from an unset variable.
type Env = tauriutils.Env

// EnvFor returns an independent snapshot for an application, window or
// webview. It reports a missing handle or an unmanaged Env.
func EnvFor(source any) (Env, error) {
	state, ok := TryState[Env](source)
	if !ok {
		return Env{}, errors.New("env: missing desktop application or launch state")
	}
	return state.Get().Clone(), nil
}

func (a appHandle) Env() Env { return *a.AppHandle.Env() }
