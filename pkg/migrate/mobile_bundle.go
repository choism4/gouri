package migrate

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

// Preserve the effective bundle on each platform after merge patches. Use the
// same codecs as the mobile CLI to keep defaults and aliases in sync.
func (c translateContext) mobileBundles(dst *core.BundleConfig, iosRaw, androidRaw json.RawMessage) error {
	if len(iosRaw) > 0 {
		var cfg tauriutils.IosConfig
		if err := json.Unmarshal(iosRaw, &cfg); err != nil {
			return fmt.Errorf("bundle.iOS: %w", err)
		}
		// ios init reads its template from the CLI working directory. The
		// build and dev commands change into src-tauri before reading plists.
		if cfg.Template != nil {
			init := c
			if c.frontendDir != "" {
				init.srcTauriDir = c.frontendDir
			}
			*cfg.Template = init.rebase(*cfg.Template)
		}
		if cfg.InfoPlist != nil {
			*cfg.InfoPlist = c.rebase(*cfg.InfoPlist)
		}
		if cfg.Frameworks != nil {
			for i, fw := range *cfg.Frameworks {
				// ios/mod.rs maps system frameworks to names. Only vendor
				// dependencies use a path relative to the config directory.
				name := filepath.Base(filepath.Clean(filepath.FromSlash(fw)))
				if ext := filepath.Ext(name); ext != "" && ext != "." && ext != name && ext != ".framework" {
					(*cfg.Frameworks)[i] = c.rebase(fw)
				}
			}
		}
		data, err := cfg.MarshalJSON()
		if err != nil {
			return err
		}
		dst.IOS = data
	}
	if len(androidRaw) > 0 {
		var cfg tauriutils.AndroidConfig
		if err := json.Unmarshal(androidRaw, &cfg); err != nil {
			return fmt.Errorf("bundle.android: %w", err)
		}
		data, err := cfg.MarshalJSON()
		if err != nil {
			return err
		}
		dst.Android = data
	}
	return nil
}
