//go:build !((darwin && !ios) || windows || (linux && !android))

package tauripluginopener

func revealItemsInDir([]string) error { return errUnsupportedPlatform() }
