package runtime

import "github.com/choism4/gouri/internal/desktopapp"

func onlyHere(opts AppOptions) []desktopapp.Option {
	if !opts.DirectComposition {
		return nil
	}
	return []desktopapp.Option{desktopapp.WithDirectComposition(true)}
}
