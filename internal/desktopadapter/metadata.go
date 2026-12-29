package desktopadapter

import (
	"encoding/json"
	"fmt"

	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// AppMetadata keeps the generated package separate from the configuration
// that supplied its defaults. Tauri exposes both records to commands.
type AppMetadata struct {
	PackageInfo tauriutils.PackageInfo
	ProductName *string
	Version     *string
	Identifier  string
}

func metadataValue(p *string) *string {
	if p == nil {
		return nil
	}
	s := *p
	return &s
}

func (a *Application) editMetadata(edit func(*AppMetadata)) error {
	if edit == nil {
		return nil
	}
	var source tauriutils.ContextSource
	if len(a.TauriConfigSource) > 0 {
		if err := json.Unmarshal(a.TauriConfigSource, &source); err != nil {
			return fmt.Errorf("context metadata: %w", err)
		}
	}
	m := AppMetadata{PackageInfo: a.Package, ProductName: metadataValue(a.Config.ProductName), Version: metadataValue(a.Config.Version), Identifier: a.Config.Identifier}
	// The native configuration can carry Cargo fallbacks for missing source
	// fields. Start the hook with the same Option values as generate_context!.
	if source.NoProductName {
		m.ProductName = nil
	}
	if source.NoVersion {
		m.Version = nil
	}
	edit(&m)
	if m.PackageInfo.Version != a.Package.Version {
		if _, err := semver.ParseVersion(m.PackageInfo.Version); err != nil {
			return fmt.Errorf("context package version: %w", err)
		}
	}
	if len(a.TauriConfigSource) > 0 && (source.NoProductName != (m.ProductName == nil) || source.NoVersion != (m.Version == nil)) {
		source.NoProductName = m.ProductName == nil
		source.NoVersion = m.Version == nil
		data, err := json.Marshal(source)
		if err != nil {
			return fmt.Errorf("context metadata: %w", err)
		}
		a.TauriConfigSource = data
	}
	a.Config.ProductName = metadataValue(m.ProductName)
	a.Config.Version = metadataValue(m.Version)
	a.Config.Identifier = m.Identifier
	a.Package = m.PackageInfo
	return nil
}
