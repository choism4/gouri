// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauribuild

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCargoManifestWorkspaceInheritanceAndValidation(t *testing.T) {
	// 1. Package that is also workspace root inherits tauri-build isolation feature.
	root := t.TempDir()
	wsRootCargo := filepath.Join(root, "Cargo.toml")
	if err := os.WriteFile(wsRootCargo, []byte(`
[workspace]
members = ["member"]

[workspace.dependencies]
tauri-build = { version = "2", features = ["isolation"] }
tauri = { version = "2", features = ["macos-private-api"] }

[package]
name = "ws-root"
version = "0.1.0"
edition = "2024"

[build-dependencies]
tauri-build.workspace = true

[dependencies]
tauri = { workspace = true, features = ["protocol-asset"] }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := defaultManifestParser{}.ParseManifest(wsRootCargo)
	if err != nil {
		t.Fatalf("ParseManifest failed: %v", err)
	}
	if !reflect.DeepEqual(m.BuildDependencies["tauri-build"].Features, []string{"isolation"}) {
		t.Fatalf("expected inherited tauri-build isolation, got %v", m.BuildDependencies["tauri-build"].Features)
	}
	if !reflect.DeepEqual(m.Dependencies["tauri"].Features, []string{"macos-private-api", "protocol-asset"}) {
		t.Fatalf("expected merged tauri features, got %v", m.Dependencies["tauri"].Features)
	}

	// 2. Member crate inherits from parent workspace Cargo.toml.
	memberDir := filepath.Join(root, "member")
	if err := os.MkdirAll(memberDir, 0o755); err != nil {
		t.Fatal(err)
	}
	memberCargo := filepath.Join(memberDir, "Cargo.toml")
	if err := os.WriteFile(memberCargo, []byte(`
[package]
name = "ws-member"
version = "0.1.0"
edition = "2024"

[build-dependencies]
tauri-build = { workspace = true }

[target.'cfg(unix)'.dependencies]
tauri = { workspace = true, features = ["protocol-asset"] }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	mm, err := defaultManifestParser{}.ParseManifest(memberCargo)
	if err != nil {
		t.Fatalf("member ParseManifest failed: %v", err)
	}
	if !reflect.DeepEqual(mm.BuildDependencies["tauri-build"].Features, []string{"isolation"}) {
		t.Fatalf("expected member inherited tauri-build isolation, got %v", mm.BuildDependencies["tauri-build"].Features)
	}
	if !reflect.DeepEqual(mm.TargetDeps["cfg(unix)"].Dependencies["tauri"].Features, []string{"macos-private-api", "protocol-asset"}) {
		t.Fatalf("expected member target inherited features, got %v", mm.TargetDeps["cfg(unix)"].Dependencies["tauri"].Features)
	}

	// 3. Malformed features string is rejected.
	badStr := filepath.Join(root, "bad-str.toml")
	if err := os.WriteFile(badStr, []byte(`
[package]
name = "bad"
version = "0.1.0"
[build-dependencies]
tauri-build = { version = "2", features = "isolation" }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (defaultManifestParser{}).ParseManifest(badStr); err == nil {
		t.Fatal("expected error for string features")
	}

	// 4. workspace = false is rejected.
	badWS := filepath.Join(root, "bad-ws.toml")
	if err := os.WriteFile(badWS, []byte(`
[package]
name = "bad"
version = "0.1.0"
[build-dependencies]
tauri-build = { workspace = false }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (defaultManifestParser{}).ParseManifest(badWS); err == nil {
		t.Fatal("expected error for workspace = false")
	}

	// 5. Missing workspace dependency is rejected.
	missWS := filepath.Join(root, "miss-ws.toml")
	if err := os.WriteFile(missWS, []byte(`
[workspace]
[package]
name = "miss"
version = "0.1.0"
[build-dependencies]
unknown-dep = { workspace = true }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (defaultManifestParser{}).ParseManifest(missWS); err == nil {
		t.Fatal("expected error for missing workspace dependency")
	}
}
