//go:build !((darwin && !ios) || windows || (linux && !android))

package sqlpostgres

import "github.com/choism4/gouri/pkg/tauriplugin"

// Driver is a placeholder on systems without the desktop plugin.
func Driver() tauriplugin.SQLDriver { return tauriplugin.SQLDriver{} }
