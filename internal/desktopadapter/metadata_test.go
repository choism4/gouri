package desktopadapter

import (
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

func TestContextMetadataIsolation(t *testing.T) {
	name, version := "Original", "1.2.3"
	app := Application{Package: tauriutils.PackageInfo{Name: name, Version: version}, TauriConfigSource: []byte(`{"noProductName":true,"icon":["test.ico"]}`)}
	app.Config.ProductName, app.Config.Version = &name, &version
	var held *AppMetadata
	err := app.editMetadata(func(m *AppMetadata) {
		held = m
		if m.ProductName != nil || m.PackageInfo.Name != "Original" || *m.Version != "1.2.3" {
			t.Fatal("missing name restored incorrectly")
		}
		next := "Override"
		m.ProductName = &next
		*m.Version = "3.0.0"
		m.PackageInfo.Version = "2.0.1-rc.2+dev"
		m.Identifier = "org.example.metadata"
	})
	if err != nil {
		t.Fatal(err)
	}
	*held.ProductName = "Later"
	*held.Version = "4.5.6"
	held.PackageInfo.Name = "Wrong"
	var src tauriutils.ContextSource
	if err := json.Unmarshal(app.TauriConfigSource, &src); err != nil || src.NoProductName || len(src.Icon) != 1 || src.Icon[0] != "test.ico" {
		t.Fatal(src, err)
	}
	if name != "Original" || version != "1.2.3" || *app.Config.ProductName != "Override" || *app.Config.Version != "3.0.0" || app.Package.Name != "Original" || app.Package.Version != "2.0.1-rc.2+dev" || app.Config.Identifier != "org.example.metadata" {
		t.Fatal("metadata was aliased")
	}
	before := app.Package
	if err := app.editMetadata(func(m *AppMetadata) { m.PackageInfo.Version = "bad"; m.Version = nil }); err == nil || app.Package != before || app.Config.Version == nil {
		t.Fatal("invalid version escaped validation")
	}
	if err := app.editMetadata(func(m *AppMetadata) { m.Version = nil }); err != nil || app.Config.Version != nil || app.Package.Version != before.Version {
		t.Fatal("clearing the config changed the package")
	}
}
