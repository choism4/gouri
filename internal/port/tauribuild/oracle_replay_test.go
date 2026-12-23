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
			case "resource_glob_star_literal_sep":
				setup(`{"productName":"Demo App","version":"1.2.3","identifier":"com.example.globstar","bundle":{"resources":["assets/*.txt"]}}`, oracleBaseCargo("", ""))
				writeTestFile(t, filepath.Join(work, "assets", "a.txt"), "top")
				writeTestFile(t, filepath.Join(work, "assets", "nested", "b.txt"), "nested")
			case "resource_glob_no_match":
				setup(`{"productName":"Demo App","version":"1.2.3","identifier":"com.example.globmiss","bundle":{"resources":["assets/*.png"]}}`, oracleBaseCargo("", ""))
				writeTestFile(t, filepath.Join(work, "assets", "a.txt"), "top")
			case "resource_map_empty_dest":
				setup(`{"productName":"Demo App","version":"1.2.3","identifier":"com.example.mapempty","bundle":{"resources":{"assets/a.txt":""}}}`, oracleBaseCargo("", ""))
				writeTestFile(t, filepath.Join(work, "assets", "a.txt"), "empty-dest")
			case "resource_abs_source_slice":
				absSrc := filepath.Join(work, "abs", "x.txt")
				absJSON, _ := json.Marshal(absSrc)
				setup(`{"productName":"Demo App","version":"1.2.3","identifier":"com.example.abssrc","bundle":{"resources":[`+string(absJSON)+`]}}`, oracleBaseCargo("", ""))
				writeTestFile(t, absSrc, "abs-content")
			case "cargo_workspace_root_inherited_isolation":
				wsCargo := "[workspace]\nmembers = []\n\n[workspace.dependencies]\ntauri-build = { version = \"2\", features = [\"isolation\"] }\n\n[package]\nname = \"ws-root\"\nversion = \"0.1.0\"\nedition = \"2024\"\n\n[build-dependencies]\ntauri-build.workspace = true\n"
				setup(oracleBaseConf("com.example.wsroot"), wsCargo)
			case "cargo_workspace_member_inherited_feature":
				wsCargo := "[workspace]\nmembers = [\"member\"]\n\n[workspace.dependencies]\ntauri = { version = \"2\", features = [\"macos-private-api\"] }\n"
				memCargo := "[package]\nname = \"ws-member\"\nversion = \"0.1.0\"\nedition = \"2024\"\n\n[dependencies]\ntauri = { workspace = true, features = [\"protocol-asset\"] }\n"
				writeTestFile(t, filepath.Join(work, "Cargo.toml"), wsCargo)
				member := filepath.Join(work, "member")
				outDir = filepath.Join(member, "target", "debug", "build", "demo-012345", "out")
				writeRoot = outDir
				targetWriteRoot = filepath.Join(member, "target")
				androidWriteRoot = outDir
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(member, "tauri.conf.json"), oracleBaseConf("com.example.wsmem"))
				writeTestFile(t, filepath.Join(member, "Cargo.toml"), memCargo)
				writeTestFile(t, filepath.Join(member, "src", "main.rs"), "fn main() {}\n")
				if err := os.Chdir(member); err != nil {
					t.Fatal(err)
				}
				envVars["OUT_DIR"] = outDir
			case "cargo_malformed_features_string":
				cargo := "[package]\nname = \"bad-feat\"\nversion = \"0.1.0\"\nedition = \"2024\"\n\n[build-dependencies]\ntauri-build = { version = \"2\", features = \"isolation\" }\n"
				setup(oracleBaseConf("com.example.badfeat"), cargo)
			case "cargo_workspace_false_rejected":
				cargo := "[package]\nname = \"bad-ws\"\nversion = \"0.1.0\"\nedition = \"2024\"\n\n[build-dependencies]\ntauri-build = { workspace = false }\n"
				setup(oracleBaseConf("com.example.badws"), cargo)
			default:
				if strings.HasPrefix(rec.Scenario, "gen_res_") {
					member := filepath.Join(work, "app")
					writeTestFile(t, filepath.Join(work, "shared", "up.txt"), "up")
					writeTestFile(t, filepath.Join(member, "a", "one.txt"), "one")
					writeTestFile(t, filepath.Join(member, "a", "two.log"), "two")
					writeTestFile(t, filepath.Join(member, "a", "sub", "three.txt"), "three")
					writeTestFile(t, filepath.Join(member, "a", "sub", "deep", "four.txt"), "four")
					if err := os.MkdirAll(filepath.Join(member, "empty"), 0o755); err != nil {
						t.Fatal(err)
					}
					writeTestFile(t, filepath.Join(member, "root.cfg"), "cfg")
					resMap := map[string]string{
						"gen_res_0":  `["a/*.txt"]`,
						"gen_res_1":  `["a/*.log"]`,
						"gen_res_2":  `["a/**/*.txt"]`,
						"gen_res_3":  `["a/sub/*.txt"]`,
						"gen_res_4":  `["a/sub"]`,
						"gen_res_5":  `["a"]`,
						"gen_res_6":  `["empty"]`,
						"gen_res_7":  `["*.cfg"]`,
						"gen_res_8":  `["../shared/up.txt"]`,
						"gen_res_9":  `["../shared"]`,
						"gen_res_10": `["../shared/*.txt"]`,
						"gen_res_11": `["./a/one.txt"]`,
						"gen_res_12": `{"a/*.txt": "out"}`,
						"gen_res_13": `{"a/*.txt": ""}`,
						"gen_res_14": `{"a/**/*.txt": "deep"}`,
						"gen_res_15": `{"a/one.txt": ""}`,
						"gen_res_16": `{"a/one.txt": "renamed.dat"}`,
						"gen_res_17": `{"a/sub": "s"}`,
						"gen_res_18": `{"a/sub": ""}`,
						"gen_res_19": `{"../shared/up.txt": ""}`,
						"gen_res_20": `{"../shared/up.txt": "sh/u.txt"}`,
						"gen_res_21": `{"./a/": "copied/"}`,
						"gen_res_22": `["a/*.nope"]`,
						"gen_res_23": `{"a/sub/*.nope": "x"}`,
					}
					resJSON, ok := resMap[rec.Scenario]
					if !ok {
						t.Fatalf("unhandled oracle scenario %q", rec.Scenario)
					}
					outDir = filepath.Join(member, "target", "debug", "build", "demo-012345", "out")
					writeRoot = outDir
					targetWriteRoot = filepath.Join(member, "target")
					androidWriteRoot = outDir
					if err := os.MkdirAll(outDir, 0o755); err != nil {
						t.Fatal(err)
					}
					idx := strings.TrimPrefix(rec.Scenario, "gen_res_")
					writeTestFile(t, filepath.Join(member, "tauri.conf.json"), `{"productName":"Demo App","version":"1.2.3","identifier":"com.example.gen`+idx+`","bundle":{"resources":`+resJSON+`}}`)
					writeTestFile(t, filepath.Join(member, "Cargo.toml"), oracleBaseCargo("", ""))
					writeTestFile(t, filepath.Join(member, "src", "main.rs"), "fn main() {}\n")
					if err := os.Chdir(member); err != nil {
						t.Fatal(err)
					}
					envVars["OUT_DIR"] = outDir
				} else {
					t.Fatalf("unhandled oracle scenario %q", rec.Scenario)
				}
			}

			cwdForEnv := work
			if rec.Scenario == "cargo_workspace_member_inherited_feature" {
				cwdForEnv = filepath.Join(work, "member")
			} else if strings.HasPrefix(rec.Scenario, "gen_res_") {
				cwdForEnv = filepath.Join(work, "app")
			}
			// Exercise real in-package defaults (no fake TOML, GlobFinder, ManifestParser,
			// ResourceResolver, or GlobalAPIScriptsSaver).
			deps := Deps{
				Env:              newFakeEnv(cwdForEnv, envVars),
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
				switch rec.Scenario {
				case "out_dir_missing_build_ancestor":
					if !strings.Contains(gotErr, "failed to resolve the target directory from") || !strings.Contains(gotErr, "flat-out") {
						t.Fatalf("error mismatch:\ngot:  %q\nwant: %q", gotErr, wantErr)
					}
				case "remove_unused_commands_nonexistent_true":
					if !strings.Contains(gotErr, "true/tauri.conf.json") {
						t.Fatalf("error mismatch:\ngot:  %q\nwant: %q", gotErr, wantErr)
					}
				case "resource_glob_no_match", "gen_res_22", "gen_res_23":
					if !strings.Contains(gotErr, "glob path not found") {
						t.Fatalf("error mismatch:\ngot:  %q\nwant: %q", gotErr, wantErr)
					}
				case "cargo_malformed_features_string":
					if !strings.Contains(gotErr, "expected a sequence") {
						t.Fatalf("error mismatch:\ngot:  %q\nwant: %q", gotErr, wantErr)
					}
				case "cargo_workspace_false_rejected":
					if !strings.Contains(gotErr, "workspace = false") {
						t.Fatalf("error mismatch:\ngot:  %q\nwant: %q", gotErr, wantErr)
					}
				default:
					if gotErr != wantErr {
						t.Fatalf("error mismatch:\ngot:  %q\nwant: %q", gotErr, wantErr)
					}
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
			if rec.Scenario == "gen_res_2" || rec.Scenario == "gen_res_14" || rec.Scenario == "gen_res_5" || rec.Scenario == "gen_res_4" || rec.Scenario == "gen_res_9" || rec.Scenario == "gen_res_17" || rec.Scenario == "gen_res_18" || rec.Scenario == "gen_res_21" {
				// Walk order for resource directories varies between walkdir and filepath.WalkDir.
				sort.Strings(gotDirs)
				sort.Strings(wantDirs)
			}
			if !reflect.DeepEqual(gotDirs, wantDirs) {
				t.Fatalf("directives mismatch:\ngot:  %v\nwant: %v", gotDirs, wantDirs)
			}

			// Verify no unexpected extra files for gen_res_* and resource_glob_star_literal_sep.
			if rec.Scenario == "resource_glob_star_literal_sep" {
				if pathExists(filepath.Join(work, "target", "debug", "assets", "nested", "b.txt")) {
					t.Fatalf("unexpected nested file copied by assets/*.txt")
				}
			}
			if rec.OK && strings.HasPrefix(rec.Scenario, "gen_res_") {
				if pathExists(filepath.Join(work, "app", "gen")) {
					t.Fatalf("safety violation: created CWD gen dir outside WriteRoot")
				}
				td := filepath.Join(work, "app", "target", "debug")
				gotFiles := make(map[string]string)
				if pathExists(td) {
					_ = filepath.WalkDir(td, func(p string, d os.DirEntry, werr error) error {
						if werr != nil || d.IsDir() {
							return nil
						}
						rel, _ := filepath.Rel(td, p)
						slash := "target/debug/" + filepath.ToSlash(rel)
						if strings.HasPrefix(slash, "target/debug/build/demo-012345/out/gen/schemas/") {
							return nil
						}
						data, _ := os.ReadFile(p)
						gotFiles[slash] = norm(string(data))
						return nil
					})
				}
				if !reflect.DeepEqual(gotFiles, rec.Files) {
					t.Fatalf("gen_res files mismatch:\ngot:  %v\nwant: %v", gotFiles, rec.Files)
				}
			}

			// Verify no unexpected allowed-commands.json when REMOVE_UNUSED_COMMANDS is unset.
			if rec.OK && expectNoAllowedCommands {
				if pathExists(filepath.Join(outDir, "allowed-commands.json")) {
					t.Fatalf("unexpected allowed-commands.json when REMOVE_UNUSED_COMMANDS is unset")
				}
			}

			for rel, wantContent := range rec.Files {
				if rec.OK && strings.HasPrefix(rec.Scenario, "gen_res_") {
					continue // already checked exact file set above
				}
				checkRel := rel
				if !rec.OK && strings.HasPrefix(rec.Scenario, "gen_res_") {
					checkRel = "app/" + checkRel
				}
				if rec.Scenario == "resource_abs_source_slice" {
					workNoVol := strings.TrimPrefix(work, filepath.VolumeName(work))
					workSlash := filepath.ToSlash(workNoVol)
					checkRel = "target/debug/_root_" + workSlash + "/abs/x.txt"
				}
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
