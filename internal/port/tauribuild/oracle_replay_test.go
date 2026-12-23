// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauribuild

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/toml"
)

type oracleRecord struct {
	Scenario   string            `json:"scenario"`
	OK         bool              `json:"ok"`
	Error      *string           `json:"error"`
	Directives []string          `json:"directives"`
	Files      map[string]string `json:"files"`
}

type simpleCargoParser struct{}

func (simpleCargoParser) ParseManifest(path string) (CargoManifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return CargoManifest{}, err
	}
	tbl, err := toml.Parse(string(raw))
	if err != nil {
		return CargoManifest{}, err
	}
	var m CargoManifest
	if pkgVal, ok := tbl.Get("package"); ok {
		if pkgTbl, ok := pkgVal.(*toml.Table); ok {
			if n, ok := pkgTbl.Get("name"); ok {
				if s, ok := n.(toml.StringValue); ok {
					m.PackageName = string(s)
					m.HasPackage = true
				}
			}
		}
	}
	m.Dependencies = parseDepMap(tbl, "dependencies")
	m.BuildDependencies = parseDepMap(tbl, "build-dependencies")
	if tVal, ok := tbl.Get("target"); ok {
		if tTbl, ok := tVal.(*toml.Table); ok {
			m.TargetDeps = make(map[string]CargoTargetDeps, tTbl.Len())
			for _, e := range tTbl.Entries() {
				if sub, ok := e.Value.(*toml.Table); ok {
					m.TargetDeps[e.Key] = CargoTargetDeps{
						Dependencies:      parseDepMap(sub, "dependencies"),
						BuildDependencies: parseDepMap(sub, "build-dependencies"),
					}
				}
			}
		}
	}
	return m, nil
}

func parseDepMap(tbl *toml.Table, key string) map[string]CargoDependency {
	v, ok := tbl.Get(key)
	if !ok {
		return nil
	}
	sub, ok := v.(*toml.Table)
	if !ok {
		return nil
	}
	out := make(map[string]CargoDependency, sub.Len())
	for _, e := range sub.Entries() {
		var dep CargoDependency
		if dt, ok := e.Value.(*toml.Table); ok {
			if fv, ok := dt.Get("features"); ok {
				if arr, ok := fv.(*toml.ArrayValue); ok {
					for _, item := range arr.Items {
						if s, ok := item.(toml.StringValue); ok {
							dep.Features = append(dep.Features, string(s))
						}
					}
				}
			}
		}
		out[e.Key] = dep
	}
	return out
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func oracleBaseConf(id string) string {
	return `{
  "productName": "Demo App",
  "version": "1.2.3+42",
  "identifier": "` + id + `",
  "app": { "security": { "csp": null } },
  "bundle": { "active": false }
}`
}

func oracleBaseCargo(buildFeat, depFeat string) string {
	return `[package]
name = "demo-app"
version = "1.2.3"
edition = "2024"

[dependencies]
tauri = { version = "2", features = [` + depFeat + `] }

[build-dependencies]
tauri-build = { version = "2", features = [` + buildFeat + `] }
`
}

func TestReplayRustOracleRecordings(t *testing.T) {
	f, err := os.Open(filepath.Join("testdata", "recordings.jsonl"))
	if err != nil {
		t.Skipf("recordings.jsonl not present yet: %v", err)
	}
	defer f.Close()

	var records []oracleRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec oracleRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("bad jsonl line: %v", err)
		}
		records = append(records, rec)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(records) == 0 {
		t.Fatal("recordings.jsonl is empty")
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	for _, rec := range records {
		t.Run(rec.Scenario, func(t *testing.T) {
			work := t.TempDir()
			if real, err := filepath.EvalSymlinks(work); err == nil {
				work = real
			}
			// Run each scenario with cwd = work so Cargo.toml and ./capabilities match upstream.
			if err := os.Chdir(work); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chdir(origWD) })

			outDir := filepath.Join(work, "target", "debug", "build", "demo-012345", "out")
			setup := func(conf, cargo string) {
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(work, "tauri.conf.json"), conf)
				writeTestFile(t, filepath.Join(work, "Cargo.toml"), cargo)
				writeTestFile(t, filepath.Join(work, "src", "main.rs"), "fn main() {}\n")
			}

			envVars := map[string]string{
				"CARGO_CFG_TARGET_OS": "linux",
				"TARGET":              "x86_64-unknown-linux-gnu",
				"DEP_TAURI_DEV":       "true",
				"OUT_DIR":             outDir,
			}
			attrs := NewAttributes()
			writeRoot := work

			switch rec.Scenario {
			case "linux_minimal_dev":
				setup(oracleBaseConf("com.example.my-app_test"), oracleBaseCargo("", ""))
			case "darwin_release_min_sys":
				setup(`{"productName":"Demo App","version":"1.2.3","identifier":"com.my-org.sub_dir.app-name","bundle":{"macOS":{"minimumSystemVersion":"12.0"}}}`, oracleBaseCargo("", ""))
				envVars["CARGO_CFG_TARGET_OS"] = "macos"
				envVars["TARGET"] = "aarch64-apple-darwin"
				envVars["DEP_TAURI_DEV"] = "false"
			case "ios_deployment_target":
				setup(`{"productName":"Demo App","version":"1.2.3","identifier":"com.example.ios-app","bundle":{"iOS":{"minimumSystemVersion":"16.0"}}}`, oracleBaseCargo("", ""))
				envVars["CARGO_CFG_TARGET_OS"] = "ios"
				envVars["TARGET"] = "aarch64-apple-ios"
			case "android_gradle_generation":
				setup(oracleBaseConf("com.example.android-app"), oracleBaseCargo("", ""))
				proj := filepath.Join(work, "android-proj")
				if err := os.MkdirAll(filepath.Join(proj, "app"), 0o755); err != nil {
					t.Fatal(err)
				}
				envVars["CARGO_CFG_TARGET_OS"] = "android"
				envVars["TARGET"] = "aarch64-linux-android"
				envVars["TAURI_ANDROID_PROJECT_PATH"] = proj
				envVars["DEP_TAURI_ANDROID_LIBRARY_PATH"] = filepath.Join(work, "libs", "tauri")
				envVars["DEP_MY_PLUGIN_ANDROID_LIBRARY_PATH"] = filepath.Join(work, "libs", "my-plugin")
			case "static_vcruntime_env_warning":
				setup(oracleBaseConf("com.example.app"), oracleBaseCargo("", ""))
				envVars["STATIC_VCRUNTIME"] = "false"
			case "tauri_config_merge_override":
				setup(oracleBaseConf("com.example.before"), oracleBaseCargo("", ""))
				envVars["DEP_TAURI_DEV"] = "false"
				envVars["TAURI_CONFIG"] = `{"identifier":"org.override.after-merge"}`
			case "manifest_mismatch_isolation":
				setup(`{"productName":"Demo App","version":"1.2.3","identifier":"com.example.iso","app":{"security":{"pattern":{"use":"isolation","options":{"dir":"../iso"}}}}}`, oracleBaseCargo("", `"isolation"`))
			case "manifest_mismatch_tauri_features":
				setup(`{"productName":"Demo App","version":"1.2.3","identifier":"com.example.feat","app":{"macOSPrivateApi":true}}`, oracleBaseCargo("", `"protocol-asset"`))
			case "windows_missing_default_icon":
				setup(oracleBaseConf("com.example.win"), oracleBaseCargo("", ""))
				envVars["CARGO_CFG_TARGET_OS"] = "windows"
				envVars["CARGO_CFG_TARGET_ENV"] = "msvc"
				envVars["CARGO_CFG_TARGET_ARCH"] = "x86_64"
				envVars["TARGET"] = "x86_64-pc-windows-msvc"
			case "windows_missing_explicit_icon":
				setup(oracleBaseConf("com.example.win"), oracleBaseCargo("", ""))
				attrs = attrs.WindowsAttributes(NewWindowsAttributes().WindowIconPath("custom/missing.ico"))
				envVars["CARGO_CFG_TARGET_OS"] = "windows"
				envVars["CARGO_CFG_TARGET_ENV"] = "msvc"
				envVars["CARGO_CFG_TARGET_ARCH"] = "x86_64"
				envVars["TARGET"] = "x86_64-pc-windows-msvc"
			case "acl_app_and_inlined_plugin_ok":
				setup(oracleBaseConf("com.example.acl"), oracleBaseCargo("", ""))
				writeTestFile(t, filepath.Join(work, "capabilities", "default.json"), `{"identifier":"default","windows":["main"],"permissions":["allow-greet","demo-plug:default","demo-plug:allow-ping"]}`)
				attrs = attrs.AppManifest(NewAppManifest().Commands("greet")).Plugin("demo-plug", NewInlinedPlugin().Commands("ping").DefaultPermission(AllowAllCommandsRule()))
			case "acl_typo_suggestion":
				setup(oracleBaseConf("com.example.acl"), oracleBaseCargo("", ""))
				writeTestFile(t, filepath.Join(work, "capabilities", "default.json"), `{"identifier":"default","windows":["main"],"permissions":["demo-plug:allow-set-titel"]}`)
				attrs = attrs.Plugin("demo-plug", NewInlinedPlugin().Commands("set_title").DefaultPermission(AllowAllCommandsRule()))
			case "acl_missing_allow_prefix_suggestion":
				setup(oracleBaseConf("com.example.acl"), oracleBaseCargo("", ""))
				writeTestFile(t, filepath.Join(work, "capabilities", "default.json"), `{"identifier":"default","windows":["main"],"permissions":["echo"]}`)
				attrs = attrs.AppManifest(NewAppManifest().Commands("echo"))
			case "copy_resources_and_sidecar":
				setup(`{"productName":"Demo App","version":"1.2.3","identifier":"com.example.copy","bundle":{"resources":["res/hello.txt"],"externalBin":["bin/helper"]}}`, oracleBaseCargo("", ""))
				writeTestFile(t, filepath.Join(work, "res", "hello.txt"), "hello resource")
				writeTestFile(t, filepath.Join(work, "bin", "helper-x86_64-unknown-linux-gnu"), "fake-bin")
			case "sidecar_same_as_package_name":
				setup(`{"productName":"Demo App","version":"1.2.3","identifier":"com.example.conflict","bundle":{"externalBin":["bin/demo-app"]}}`, oracleBaseCargo("", ""))
				writeTestFile(t, filepath.Join(work, "bin", "demo-app-x86_64-unknown-linux-gnu"), "fake-bin")
			case "config_path_with_spaces_and_parent":
				setup(oracleBaseConf("com.example.root"), oracleBaseCargo("", ""))
				writeTestFile(t, filepath.Join(work, "my configs", "tauri.conf.json"), oracleBaseConf("com.example.spaced"))
				attrs = attrs.ConfigPath("my configs/tauri.conf.json")
			case "out_dir_missing_build_ancestor":
				outDir = filepath.Join(work, "flat-out")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(work, "tauri.conf.json"), oracleBaseConf("com.example.flat"))
				writeTestFile(t, filepath.Join(work, "Cargo.toml"), oracleBaseCargo("", ""))
				envVars["OUT_DIR"] = outDir
			default:
				t.Fatalf("unhandled oracle scenario %q", rec.Scenario)
			}

			deps := Deps{
				Env:              newFakeEnv(work, envVars),
				JSON:             stdJSONCodec{},
				TOML:             portTOMLParser{},
				GlobFinder:       testGlobFinder{root: work},
				ManifestParser:   simpleCargoParser{},
				ResourceResolver: fakeResourceResolver{root: work},
				WindowsResource:  func() WindowsResourceCompiler { return newFakeWinRes() },
				WriteRoot:        writeRoot,
			}
			// Keep acl_app_and_inlined_plugin_ok WriteRoot constrained to outDir
			// so we also verify zero writes to CWD/permissions or CWD/gen.
			if rec.Scenario == "acl_app_and_inlined_plugin_ok" {
				deps.WriteRoot = outDir
			}

			res, err := TryBuild(attrs, deps)
			norm := func(s string) string {
				return strings.ReplaceAll(s, work, "<WORK>")
			}
			normPath := func(s string) string {
				return strings.ReplaceAll(norm(s), `\`, "/")
			}

			if (err == nil) != rec.OK {
				t.Fatalf("ok mismatch: got err=%v, want ok=%v (wantErr=%v)", err, rec.OK, rec.Error)
			}
			if !rec.OK && rec.Error != nil {
				gotErr := normPath(err.Error())
				wantErr := *rec.Error
				if rec.Scenario == "out_dir_missing_build_ancestor" {
					// Go quotes path with %q rather than Rust Debug {:?}; verify core message & path.
					if !strings.Contains(gotErr, "failed to resolve the target directory from") || !strings.Contains(gotErr, "flat-out") {
						t.Fatalf("error mismatch:\ngot:  %q\nwant: %q", gotErr, wantErr)
					}
				} else if gotErr != wantErr {
					t.Fatalf("error mismatch:\ngot:  %q\nwant: %q", gotErr, wantErr)
				}
			}

			gotDirs := make([]string, len(res.Directives))
			for i, d := range res.Directives {
				gotDirs[i] = normPath(d.Raw)
			}
			wantDirs := rec.Directives
			if rec.Scenario == "acl_app_and_inlined_plugin_ok" {
				// Documented safety departure: autogenerated app permissions stay under
				// WriteRoot (outDir), so CWD/permissions is never created and therefore
				// not emitted as cargo:rerun-if-changed=permissions.
				if pathExists(filepath.Join(work, "permissions")) {
					t.Fatalf("safety violation: created CWD permissions dir outside WriteRoot")
				}
				filtered := make([]string, 0, len(wantDirs))
				for _, d := range wantDirs {
					if d != "cargo:rerun-if-changed=permissions" {
						filtered = append(filtered, d)
					}
				}
				wantDirs = filtered
			}
			if rec.Scenario == "android_gradle_generation" {
				// Go sorts DEP_*_ANDROID_LIBRARY_PATH deterministically.
				sort.Strings(gotDirs)
				wantSorted := append([]string(nil), wantDirs...)
				sort.Strings(wantSorted)
				wantDirs = wantSorted
			}
			if rec.OK && !reflect.DeepEqual(gotDirs, wantDirs) {
				t.Fatalf("directives mismatch:\ngot:  %v\nwant: %v", gotDirs, wantDirs)
			}

			for rel, wantContent := range rec.Files {
				checkRel := rel
				if rec.Scenario == "acl_app_and_inlined_plugin_ok" && strings.HasPrefix(rel, "permissions/") {
					// Documented safety departure: autogenerated app permissions stay under WriteRoot (outDir).
					if pathExists(filepath.Join(work, rel)) {
						t.Fatalf("safety violation: wrote %s outside WriteRoot", rel)
					}
					checkRel = filepath.Join("target", "debug", "build", "demo-012345", "out", rel)
				}
				b, err := os.ReadFile(filepath.Join(work, filepath.FromSlash(checkRel)))
				if err != nil {
					t.Fatalf("expected file %s (checked %s): %v", rel, checkRel, err)
				}
				gotContent := norm(string(b))
				if rec.Scenario == "android_gradle_generation" {
					// Compare line sets for deterministic env var ordering and cross-OS path separators.
					workEsc := strings.ReplaceAll(work, `\`, `\\`)
					normGradle := func(s string) string {
						s = strings.ReplaceAll(s, workEsc, "<WORK>")
						s = strings.ReplaceAll(s, work, "<WORK>")
						return strings.ReplaceAll(strings.ReplaceAll(s, `\\`, "/"), `\`, "/")
					}
					gotLines := strings.Split(strings.TrimSpace(normGradle(string(b))), "\n")
					wantLines := strings.Split(strings.TrimSpace(normGradle(wantContent)), "\n")
					sort.Strings(gotLines)
					sort.Strings(wantLines)
					if !reflect.DeepEqual(gotLines, wantLines) {
						t.Fatalf("file %s lines mismatch:\ngot:\n%s\nwant:\n%s", rel, gotContent, wantContent)
					}
					continue
				}
				if strings.HasSuffix(rel, "allowed-commands.json") {
					var g, w any
					if err := json.Unmarshal([]byte(gotContent), &g); err != nil {
						t.Fatal(err)
					}
					if err := json.Unmarshal([]byte(wantContent), &w); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(g, w) {
						t.Fatalf("file %s json mismatch:\ngot:  %s\nwant: %s", rel, gotContent, wantContent)
					}
					continue
				}
				if gotContent != wantContent {
					t.Fatalf("file %s mismatch:\ngot:\n%q\nwant:\n%q", rel, gotContent, wantContent)
				}
			}
		})
	}
}
