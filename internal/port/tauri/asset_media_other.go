//go:build !linux || android

package tauri

func configureAssetMedia(*Context) error { return nil }
