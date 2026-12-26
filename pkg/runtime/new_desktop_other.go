//go:build (darwin && !ios) || (linux && !android)

package runtime

import "github.com/choism4/gouri/internal/desktopapp"

// onlyHere has nothing to add: WithDirectComposition is documented to do nothing here.
func onlyHere(AppOptions) []desktopapp.Option { return nil }
