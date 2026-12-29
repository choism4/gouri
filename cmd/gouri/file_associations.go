package main

import (
	"encoding/json"
	"fmt"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

func fileAssociations(cfg core.Config) ([]tauriutils.FileAssociation, error) {
	list, err := tauriutils.UnmarshalFileAssociationsJSON(cfg.Bundle.FileAssociations)
	if err != nil {
		return nil, fmt.Errorf("bundle.fileAssociations: %w", err)
	}
	if list == nil {
		return nil, nil
	}
	return *list, nil
}

// MSI and NSIS consume the same serde fields, including the normalized extensions.
func addFileAssociations(data map[string]any, cfg core.Config) error {
	list, err := fileAssociations(cfg)
	if err != nil {
		return err
	}
	if list != nil {
		// Give custom templates the full serde value as well. In WiX
		// each nested string still goes through the XML escaper.
		raw, err := json.Marshal(list)
		if err != nil {
			return err
		}
		var associations []any
		if err := json.Unmarshal(raw, &associations); err != nil {
			return err
		}
		data["file_associations"] = associations
	}
	return nil
}
