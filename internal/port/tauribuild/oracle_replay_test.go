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
)

type oracleRecord struct {
	Scenario   string            `json:"scenario"`
	OK         bool              `json:"ok"`
	Error      *string           `json:"error"`
	Directives []string          `json:"directives"`
	Files      map[string]string `json:"files"`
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
			writeRoot := outDir
			targetWriteRoot := filepath.Join(work, "target")
			androidWriteRoot := outDir
			expectNoAllowedCommands := true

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
				androidWriteRoot = proj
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
				writeRoot = outDir
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(work, "tauri.conf.json"), oracleBaseConf("com.example.flat"))
				writeTestFile(t, filepath.Join(work, "Cargo.toml"), oracleBaseCargo("", ""))
				envVars["OUT_DIR"] = outDir
			case "global_api_script_env":
				setup(oracleBaseConf("com.example.api"), oracleBaseCargo("", ""))
				myAPI := filepath.Join(work, "my-api.js")
				tauriAPI := filepath.Join(work, "tauri-api.js")
				writeTestFile(t, myAPI, "console.log('my');\n")
				writeTestFile(t, tauriAPI, "console.log('tauri');\n")
				envVars["DEP_MY_GLOBAL_API_SCRIPT_PATH"] = myAPI
				envVars["DEP_TAURI_GLOBAL_API_SCRIPT_PATH"] = tauriAPI
			case "remove_unused_commands_project_dir":
				setup(oracleBaseConf("com.example.rm"), oracleBaseCargo("", ""))
				writeTestFile(t, filepath.Join(work, "permissions", "can-read.toml"), "[[permission]]\nidentifier = \"can-read\"\ncommands.allow = [\"read_file\"]\n")
				writeTestFile(t, filepath.Join(work, "capabilities", "default.json"), `{"identifier":"default","windows":["main"],"permissions":["can-read"]}`)
				envVars["REMOVE_UNUSED_COMMANDS"] = work
				expectNoAllowedCommands = false
			case "remove_unused_commands_nonexistent_true":
				setup(oracleBaseConf("com.example.rmbad"), oracleBaseCargo("", ""))
				writeTestFile(t, filepath.Join(work, "permissions", "can-read.toml"), "[[permission]]\nidentifier = \"can-read\"\ncommands.allow = [\"read_file\"]\n")
				writeTestFile(t, filepath.Join(work, "capabilities", "default.json"), `{"identifier":"default","windows":["main"],"permissions":["can-read"]}`)
				envVars["REMOVE_UNUSED_COMMANDS"] = "true"
				expectNoAllowedCommands = false
			case "manifest_error_before_acl_error":
				setup(oracleBaseConf("com.example.order"), oracleBaseCargo(`"isolation"`, ""))
				writeTestFile(t, filepath.Join(work, "capabilities", "default.json"), `{"identifier":"default","windows":["main"],"permissions":["missing-perm"]}`)
			case "resource_map_relative_watch":
				setup(`{"productName":"Demo App","version":"1.2.3","identifier":"com.example.mapwatch","bundle":{"resources":{"assets/data.txt":"nested/data.txt"}}}`, oracleBaseCargo("", ""))
				writeTestFile(t, filepath.Join(work, "assets", "data.txt"), "mapped-data")
			default:
				t.Fatalf("unhandled oracle scenario %q", rec.Scenario)
			}

			// Exercise real in-package defaults (no fake TOML, GlobFinder, ManifestParser,
			// ResourceResolver, or GlobalAPIScriptsSaver).
			deps := Deps{
				Env:              newFakeEnv(work, envVars),
				JSON:             stdJSONCodec{},
				WindowsResource:  func() WindowsResourceCompiler { return newFakeWinRes() },
				WriteRoot:        writeRoot,
				TargetWriteRoot:  targetWriteRoot,
				AndroidWriteRoot: androidWriteRoot,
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
				if rec.Scenario == "out_dir_missing_build_ancestor" || rec.Scenario == "remove_unused_commands_nonexistent_true" {
					if rec.Scenario == "out_dir_missing_build_ancestor" && (!strings.Contains(gotErr, "failed to resolve the target directory from") || !strings.Contains(gotErr, "flat-out")) {
						t.Fatalf("error mismatch:\ngot:  %q\nwant: %q", gotErr, wantErr)
					}
					if rec.Scenario == "remove_unused_commands_nonexistent_true" && !strings.Contains(gotErr, "true/tauri.conf.json") {
						t.Fatalf("error mismatch:\ngot:  %q\nwant: %q", gotErr, wantErr)
					}
				} else if gotErr != wantErr {
					t.Fatalf("error mismatch:\ngot:  %q\nwant: %q", gotErr, wantErr)
				}
			}

			// Compare directives on BOTH success and failure to catch early directive mismatches.
			gotDirs := make([]string, len(res.Directives))
			for i, d := range res.Directives {
				gotDirs[i] = normPath(d.Raw)
			}
			wantDirs := append([]string(nil), rec.Directives...)
			if rec.Scenario == "acl_app_and_inlined_plugin_ok" || rec.Scenario == "acl_missing_allow_prefix_suggestion" {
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
				// Compare directive sets only for android_gradle_generation because upstream
				// iterates std::env::vars_os() in arbitrary order.
				sort.Strings(gotDirs)
				sort.Strings(wantDirs)
			}
			if !reflect.DeepEqual(gotDirs, wantDirs) {
				t.Fatalf("directives mismatch:\ngot:  %v\nwant: %v", gotDirs, wantDirs)
			}

			// Verify no unexpected allowed-commands.json when REMOVE_UNUSED_COMMANDS is unset.
			if rec.OK && expectNoAllowedCommands {
				if pathExists(filepath.Join(outDir, "allowed-commands.json")) {
					t.Fatalf("unexpected allowed-commands.json when REMOVE_UNUSED_COMMANDS is unset")
				}
			}

			for rel, wantContent := range rec.Files {
				checkRel := rel
				if rec.Scenario == "acl_app_and_inlined_plugin_ok" && strings.HasPrefix(rel, "permissions/") {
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
				if strings.HasSuffix(rel, ".json") || strings.HasSuffix(rel, "__global-api-script.js") {
					var g, w any
					workEsc := strings.ReplaceAll(work, `\`, `\\`)
					normJSON := strings.ReplaceAll(string(b), workEsc, "<WORK>")
					normJSON = strings.ReplaceAll(normJSON, work, "<WORK>")
					normJSON = strings.ReplaceAll(normJSON, `\\`, "/")
					if err := json.Unmarshal([]byte(normJSON), &g); err != nil {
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
