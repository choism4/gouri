// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ios

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	u "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

func privateArtifact(t *testing.T, path string) {
	t.Helper()
	st, e := os.Stat(path)
	if e != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0600 {
		t.Fatal("missing or non-private signing file")
	}
}

func testSession(t *testing.T) (BuildDirs, BuildDeps) {
	root := t.TempDir()
	cfg, a := makeTestIOSConfig(t, root)
	env, read := makeFakeIOSEnv(t, root)
	return BuildDirs{Tauri: root}, BuildDeps{Runner: &fakeIOSRunner{}, App: a, Env: env, ReadSDKSettings: read, Config: cfg, EnsureRuntime: func() error { return nil }, SigningDeps: SigningDeps{HomeDir: func() (string, error) { return root, nil }}}
}
func TestSessionInputs(t *testing.T) {
	dirs, d := testSession(t)
	const marker = "PROCESS_ONLY_MARKER"
	t.Setenv("IOS_CERTIFICATE_PASSWORD", marker)
	opts := BuildOptions{Open: true, Features: []string{"sample"}, Args: []string{"--example"}, Config: []string{filepath.Join(dirs.Tauri, "other.json5")}}
	if err := os.WriteFile(opts.Config[0], []byte("{flavor:'example',}"), 0600); err != nil {
		t.Fatal(err)
	}
	d.OpenXcode = func(string, *cm.Env) error { return nil }
	b, err := RunBuild(context.Background(), opts, cm.NoiseLevelPolite, dirs, d)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	o, err := mobile.FetchOptions(mobile.TargetIos, dirs.Tauri)
	if err != nil || !slices.Equal(o.Features, opts.Features) || !slices.Equal(o.Args, opts.Args) || len(o.Config) != 1 || string(o.Config[0]) != `{"flavor":"example"}` {
		t.Fatalf("wrong features, arguments or config in options, error %v", err)
	}
	if other, e := RunBuild(context.Background(), opts, cm.NoiseLevelPolite, dirs, d); e == nil {
		other.Close()
		t.Fatal("replaced live server")
	}
	if err = b.Close(); err != nil {
		t.Fatal(err)
	}
	opts.Features = []string{marker}
	if b, err = RunBuild(context.Background(), opts, cm.NoiseLevelPolite, dirs, d); err == nil || strings.Contains(err.Error(), marker) {
		b.Close()
		t.Fatal("accepted or echoed process marker")
	}
}
func TestSessionSigning(t *testing.T) {
	dirs, d := testSession(t)
	const pass = "CERTIFICATE_TEST_PASSWORD"
	cert := makeTestCertPEM(t, "Apple Distribution: Example (TEST123)", "Example", "TEST123")
	vars := map[string]string{"IOS_CERTIFICATE": base64.StdEncoding.EncodeToString(cert), "IOS_CERTIFICATE_PASSWORD": pass, "IOS_MOBILE_PROVISION": base64.StdEncoding.EncodeToString([]byte("PROFILE_MARKER"))}
	d.EnvLookup = func(k string) (string, bool) { v, ok := vars[k]; return v, ok }
	original := []string{"/first keychain", "/second"}
	list := slices.Clone(original)
	def := list[1]
	for _, mode := range []string{"error", "cancel", "restore", "success", "again"} {
		ctx, cancel := context.WithCancel(context.Background())
		deleted, imported := false, false
		var keyPath string
		restoreFailed := false
		d.Runner = u.NewRunnerFunc(func(c u.Command) (u.CommandOutput, error) {
			if c.InheritStdio || c.Stdout != u.Capture || c.Stderr != u.Capture || !c.ReplaceEnv || strings.Contains(strings.Join(c.Argv(), " "), pass) || c.Env["IOS_CERTIFICATE_PASSWORD"] != "" {
				t.Errorf("unsafe %s command", c.Program)
			}
			if c.Program == "xcodebuild" && slices.Contains(c.Argv(), "archive") && mode == "cancel" {
				cancel()
			}
			if c.Program != "security" {
				return u.CommandOutput{}, nil
			}
			switch c.Args[0] {
			case "list-keychain":
				if len(c.Args) == 3 {
					return u.CommandOutput{Stdout: []byte("\"" + strings.Join(list, "\"\n\"") + "\"\n")}, nil
				}
				list = slices.Clone(c.Args[4:])
			case "default-keychain":
				if len(c.Args) == 3 {
					return u.CommandOutput{Stdout: []byte("\"" + def + "\"\n")}, nil
				}
				if mode == "restore" && !restoreFailed {
					restoreFailed = true
					return u.CommandOutput{ExitCode: 7}, errors.New(pass)
				}
				def = c.Args[4]
			case "-i":
				if c.Stdin != u.Capture {
					t.Fatal("missing private input")
				}
				if strings.Contains(string(c.Input), "create-keychain") {
					// The tool creates a keychain and changes the search list.
					var last string
					for line := strings.TrimSpace(string(c.Input)); line != ""; {
						q, e := strconv.QuotedPrefix(line)
						if e != nil {
							t.Fatal("bad command input")
						}
						last, e = strconv.Unquote(q)
						if e != nil {
							t.Fatal("bad quoted argument")
						}
						line = strings.TrimSpace(line[len(q):])
					}
					keyPath = last
					if !strings.HasPrefix(keyPath, dirs.Tauri+string(filepath.Separator)) {
						t.Fatal("outside fake home")
					}
					if e := os.WriteFile(keyPath, []byte("private keychain"), 0644); e != nil {
						t.Fatal(e)
					}
					def = "temporary"
					list = []string{"temporary"}
				}
				if strings.Contains(string(c.Input), "unlock-keychain") {
					privateArtifact(t, keyPath)
				}
				if strings.Contains(string(c.Input), pass) {
					imported = true
					if mode == "error" {
						return u.CommandOutput{ExitCode: 9, Stderr: []byte(pass)}, errors.New(pass)
					}
				}
			case "delete-keychain":
				if c.Args[1] != keyPath {
					t.Fatal("wrong keychain deletion")
				}
				if err := os.Remove(keyPath); err != nil {
					t.Fatal(err)
				}
				deleted = true
			case "find-certificate":
				if c.Args[4] == "Apple Distribution:" {
					return u.CommandOutput{Stdout: cert}, nil
				}
			case "cms":
				privateArtifact(t, c.Args[3])
				return u.CommandOutput{Stdout: []byte("<plist><dict><key>UUID</key><string>TEST_ID</string></dict></plist>")}, nil
			}
			return u.CommandOutput{}, nil
		})
		b, e := RunBuild(ctx, BuildOptions{ArchiveOnly: true}, cm.NoiseLevelPolite, dirs, d)
		cancel()
		if b != nil {
			defer b.Close()
		}
		if (e != nil) != (mode == "error" || mode == "cancel" || mode == "restore") || e != nil && strings.Contains(e.Error(), pass) {
			t.Fatalf("%s unexpected result %v", mode, e)
		}
		if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
			t.Fatal("temporary keychain left behind")
		}
		if !deleted || !imported || !slices.Equal(list, original) || def != original[1] {
			t.Fatalf("%s deleted=%t imported=%t list=%q default=%q", mode, deleted, imported, list, def)
		}
		if files, _ := os.ReadDir(filepath.Join(dirs.Tauri, "Library", "MobileDevice", "Provisioning Profiles")); len(files) != 0 {
			t.Fatal("profile remains")
		}
	}
}
func TestProfileCollision(t *testing.T) {
	root := t.TempDir()
	d := SigningDeps{HomeDir: func() (string, error) { return root, nil }, RandomID: func(int) (string, error) { return "same", nil }}
	p, e := NewProvisioningProfileFromBase64("YQ==", d)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	if _, e = NewProvisioningProfileFromBase64("Yg==", d); e == nil {
		t.Fatal("overwrote first profile")
	}
	b, e := os.ReadFile(p.Path())
	if e != nil || string(b) != "a" {
		t.Fatal("lost original")
	}
	if st, e := os.Stat(p.Path()); e != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0600 {
		t.Fatal("profile mode")
	}
	if err := os.Rename(p.Path(), p.Path()+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Path(), []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if data, e := os.ReadFile(p.Path()); e != nil || string(data) != "replacement" {
		t.Fatal("removed replacement profile")
	}
}

func TestSessionPreflight(t *testing.T) {
	const marker = "MARKER_ON_HOST"
	t.Setenv("IOS_CERTIFICATE_PASSWORD", marker)
	for _, field := range []string{"info", "export", "project", "argument", "feature", "config", "late", "cancel", "resource", "alias"} {
		t.Run(field, func(t *testing.T) {
			dirs, d := testSession(t)
			info := filepath.Join(d.Config.ProjectDir(), d.Config.Scheme(), "Info.plist")
			original, err := os.ReadFile(info)
			if err != nil {
				t.Fatal(err)
			}
			opts := BuildOptions{ArchiveOnly: true}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch field {
			case "info":
				d.FileAssociationsPlist = map[string]any{"bad": marker}
			case "export":
				err = os.WriteFile(filepath.Join(d.Config.ProjectDir(), "ExportOptions.plist"), []byte("<plist><dict><key>x</key><string>"+marker+"</string></dict></plist>"), 0600)
			case "project":
				name := marker
				d.ConfigMetadata.ProductName = &name
			case "argument":
				opts.Args = []string{marker}
			case "feature":
				opts.Features = []string{marker}
			case "config":
				opts.Config = []string{`{"a":"MARKER_ON_\u0048OST"}`}
			case "late":
				d.SetupBuild = func(o *RootBuildOptions, _ TauriConfig, _ BuildDirs) error { o.Args = []string{marker}; return nil }
			case "alias":
				d.Environ = []string{"WRY_COPY=" + marker}
			case "resource":
				src := filepath.Join(dirs.Tauri, "input")
				err = os.WriteFile(src, []byte(marker), 0600)
				d.Resources = []ResourceEntry{{SourcePath: src, TargetRel: "result"}}
			case "cancel":
				cancel()
			}
			if err != nil {
				t.Fatal(err)
			}
			b, e := RunBuild(ctx, opts, cm.NoiseLevelPolite, dirs, d)
			if b != nil {
				b.Close()
			}
			if e == nil || strings.Contains(e.Error(), marker) {
				t.Fatalf("wanted safe error, got %v", e)
			}
			if field != "cancel" {
				want := map[string]string{"project": "project.pbxproj", "info": "Info.plist", "export": "ExportOptions.plist", "resource": "result", "alias": "WRY_COPY"}[field]
				if !strings.Contains(e.Error(), "IOS_CERTIFICATE_PASSWORD") || !strings.Contains(e.Error(), want) {
					t.Errorf("refusal lacks source and destination: %v", e)
				}
			}
			now, _ := os.ReadFile(info)
			if string(now) != string(original) {
				t.Error("changed Info.plist on rejection")
			}
			if len(d.Runner.(*fakeIOSRunner).calls) != 0 {
				t.Fatal("started tool on rejection")
			}
		})
	}
}

func TestBuildHookRelativeCwdJoinsFrontendDir(t *testing.T) {
	var gotDir string
	h := BuildHook{Script: "echo ok", Cwd: "web", FrontendDir: "/proj", PlatformVersion: "15.0"}
	err := h.run(u.NewRunnerFunc(func(c u.Command) (u.CommandOutput, error) {
		gotDir = c.Dir
		return u.CommandOutput{}, nil
	}), "aarch64-apple-ios", true)
	if err != nil {
		t.Fatalf("BuildHook.run: %v", err)
	}
	want := filepath.Join("/proj", "web")
	if gotDir != want {
		t.Fatalf("BuildHook.run Dir = %q, want %q", gotDir, want)
	}
}

func TestSetupRunsBeforeBuildSkipsDuplicateHook(t *testing.T) {
	dirs, d := testSession(t)
	d.BeforeBuild = BuildHook{Script: "echo once", FrontendDir: dirs.Tauri, Cwd: dirs.Tauri, PlatformVersion: "15.0"}
	d.SetupRunsBeforeBuild = true
	d.OpenXcode = func(string, *cm.Env) error { return nil }
	var setupCalls, hookCalls int
	d.SetupBuild = func(*RootBuildOptions, TauriConfig, BuildDirs) error {
		setupCalls++
		return nil
	}
	d.Runner = u.NewRunnerFunc(func(c u.Command) (u.CommandOutput, error) {
		if c.Program == "sh" || c.Program == "cmd" {
			hookCalls++
		}
		return u.CommandOutput{}, nil
	})
	built, err := RunBuild(context.Background(), BuildOptions{Open: true}, cm.NoiseLevelPolite, dirs, d)
	if err != nil {
		t.Fatalf("RunBuild: %v", err)
	}
	if built != nil {
		_ = built.Close()
	}
	if setupCalls != 1 || hookCalls != 0 {
		t.Fatalf("expected SetupBuild=1 and duplicate BeforeBuild.run=0, got setup=%d hook=%d", setupCalls, hookCalls)
	}
}

func TestSessionHook(t *testing.T) {
	dirs, d := testSession(t)
	d.BeforeBuild = BuildHook{Script: "build && test", FrontendDir: "unused", Cwd: dirs.Tauri, PlatformVersion: "15.0"}
	d.Environ = []string{"TAURI_ENV_DEBUG=stale", "IOS_CERTIFICATE_PASSWORD=SECRET_HOST", "HOOK_ALIAS=SECRET_HOST", "PATH=/tools/SECRET_HOST/bin", "NPM_TOKEN=TOKEN_FOR_NPM", "VITE_MAPS_API_KEY=maps", "SENTRY_AUTH_TOKEN=sentry", "NODE_OPTIONS=--max-old-space-size=4096", "KEYCHAIN_PASSWORD=space-size=4096"}
	for _, debug := range []bool{true, false} {
		called := false
		d.Runner = u.NewRunnerFunc(func(c u.Command) (u.CommandOutput, error) {
			if !called {
				called = true
				expected := []string{"sh", "-c", "build && test"}
				if runtime.GOOS == "windows" {
					expected = []string{"cmd", "/S", "/C", "build && test"}
				}
				if !slices.Equal(c.Argv(), expected) || c.Dir != dirs.Tauri {
					t.Fatal("hook command or cwd")
				}
				for k, v := range map[string]string{"TAURI_ENV_ARCH": "aarch64", "TAURI_ENV_PLATFORM": "ios", "TAURI_ENV_PLATFORM_VERSION": "15.0", "TAURI_ENV_FAMILY": "unix", "TAURI_ENV_TARGET_TRIPLE": "aarch64-apple-ios", "TAURI_ENV_DEBUG": map[bool]string{true: "true"}[debug], "IOS_CERTIFICATE_PASSWORD": "", "HOOK_ALIAS": "SECRET_HOST", "PATH": "/tools/SECRET_HOST/bin", "NPM_TOKEN": "TOKEN_FOR_NPM", "VITE_MAPS_API_KEY": "maps", "SENTRY_AUTH_TOKEN": "sentry", "NODE_OPTIONS": "--max-old-space-size=4096", "KEYCHAIN_PASSWORD": ""} {
					if c.Env[k] != v {
						t.Errorf("unexpected environment for %s", k)
					}
				}
				return u.CommandOutput{ExitCode: 12}, nil
			}
			t.Fatal("executed after failed hook")
			return u.CommandOutput{}, nil
		})
		_, e := RunBuild(context.Background(), BuildOptions{Debug: debug}, cm.NoiseLevelPolite, dirs, d)
		if !called || e == nil || !strings.Contains(e.Error(), "12") {
			t.Fatalf("hook result %v", e)
		}
	}
}

func TestSessionCrashRecovery(t *testing.T) {
	dirs, d := testSession(t)
	d.EnvLookup = func(k string) (string, bool) {
		return base64.StdEncoding.EncodeToString([]byte("PROFILE_MARKER")), k == "IOS_MOBILE_PROVISION"
	}
	// Simulate loss of the old process after the search-list update. The
	// kernel drops its lock and the next build finds the private journal.
	base := filepath.Join(dirs.Tauri, "Library", "Application Support", "Gouri", "ios-signing", "active")
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"lost.keychain-db.state": `{"List":["/old one","/old two"],"Default":"/old two"}`, "lost.keychain-db": "test", "AuthKey.p8": "fake", "cert.p12": "fake"} {
		if err := os.WriteFile(filepath.Join(base, k), []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	b, e := RunBuild(context.Background(), BuildOptions{ArchiveOnly: true}, cm.NoiseLevelPolite, dirs, d)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	calls := d.Runner.(*fakeIOSRunner).calls
	if len(calls) < 3 || calls[0].Args[0] != "delete-keychain" || !slices.Equal(calls[1].Args, []string{"default-keychain", "-d", "user", "-s", "/old two"}) || !slices.Equal(calls[2].Args, []string{"list-keychain", "-d", "user", "-s", "/old one", "/old two"}) {
		t.Fatal("missing recovery")
	}
	if _, err := os.Stat(base); !os.IsNotExist(err) {
		t.Fatal("recovery files left behind")
	}
}

func TestSessionOpenCancel(t *testing.T) {
	dirs, d := testSession(t)
	d.OpenXcode = func(string, *cm.Env) error { return nil }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b, err := RunBuild(ctx, BuildOptions{Open: true}, cm.NoiseLevelPolite, dirs, d)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	cancel()
	deadline := time.Now().Add(5 * time.Second)
	for {
		b.mu.Lock()
		stopped := b.optionsHandle == nil && len(b.locks) == 0
		b.mu.Unlock()
		if stopped {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("server or lock still held after cancellation")
		}
		time.Sleep(time.Millisecond)
	}
	if _, err = mobile.FetchOptions(mobile.TargetIos, dirs.Tauri); err == nil {
		t.Fatal("options still served")
	}
}

func TestSessionPrivateKeyPreflight(t *testing.T) {
	dirs, d := testSession(t)
	key := filepath.Join(dirs.Tauri, "caller.p8")
	const marker = "API_KEY_DATA_MARKER"
	if err := os.WriteFile(key, []byte(marker+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	d.Environ = []string{"APPLE_API_KEY_PATH=" + key, "APPLE_API_KEY=identifier", "APPLE_API_ISSUER=issuer"}
	d.SetupBuild = func(o *RootBuildOptions, _ TauriConfig, _ BuildDirs) error { o.Features = []string{marker}; return nil }
	b, err := RunBuild(context.Background(), BuildOptions{ArchiveOnly: true}, cm.NoiseLevelPolite, dirs, d)
	if b != nil {
		defer b.Close()
	}
	if err == nil || strings.Contains(err.Error(), marker) || len(d.Runner.(*fakeIOSRunner).calls) > 0 {
		t.Fatal("private key via setup")
	}
	if _, e := os.Stat(filepath.Join(dirs.Tauri, "Library", "Application Support", "Gouri", "ios-signing", "active")); !os.IsNotExist(e) {
		t.Fatal("staging survived error")
	}
	if data, e := os.ReadFile(key); e != nil || string(data) != marker+"\n" {
		t.Fatal("original key changed")
	}
}

// Public signing metadata can legitimately match the app name and a path.
func TestSessionPublicSigningValues(t *testing.T) {
	dirs, d := testSession(t)
	key := filepath.Join(dirs.Tauri, "caller.p8")
	if err := os.WriteFile(key, []byte("PRIVATE_BYTES"), 0600); err != nil {
		t.Fatal(err)
	}
	d.Environ = []string{"APPLE_API_KEY_PATH=" + key, "APPLE_API_KEY=" + d.App.StylizedName(), "APPLE_API_ISSUER=release", "KEYCHAIN_PASSWORD=toolset-4096", "PATH=/tools/toolset-4096/bin"}
	b, e := RunBuild(context.Background(), BuildOptions{ArchiveOnly: true, Features: []string{d.App.StylizedName(), "release", key}}, cm.NoiseLevelPolite, dirs, d)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
}

func TestPartialKeychainSnapshot(t *testing.T) {
	for _, stream := range []string{"stdout", "stderr", "default"} {
		t.Run(stream, func(t *testing.T) {
			dirs, d := testSession(t)
			d.Environ = []string{"IOS_CERTIFICATE=Q0VSVElGSUNBVEU=", "IOS_CERTIFICATE_PASSWORD=FAKE_SECRET"}
			d.Runner = u.NewRunnerFunc(func(c u.Command) (u.CommandOutput, error) {
				if c.Program != "security" || len(c.Args) != 3 {
					t.Fatalf("modified state after partial read: %s", c.Program)
				}
				out := u.CommandOutput{Stdout: []byte("\"/first\"\n")}
				switch stream {
				case "stdout":
					out.Stdout = append(out.Stdout, []byte("SecKeychainGetPath failed")...)
				case "stderr":
					out.Stderr = []byte("SecKeychainGetPath failed")
				case "default":
					if c.Args[0] == "default-keychain" {
						out.Stderr = []byte("SecKeychainGetPath failed")
					}
				}
				return out, nil
			})
			if _, e := RunBuild(context.Background(), BuildOptions{ArchiveOnly: true}, cm.NoiseLevelPolite, dirs, d); e == nil {
				t.Fatal("accepted partial snapshot")
			}
		})
	}
}

func TestRestoreVerification(t *testing.T) {
	for _, bad := range []string{"order", "default", "status", "stderr"} {
		t.Run(bad, func(t *testing.T) {
			dirs, d := testSession(t)
			d.Environ = []string{"IOS_MOBILE_PROVISION=RkFLRQ=="}
			active := filepath.Join(dirs.Tauri, "Library", "Application Support", "Gouri", "ios-signing", "active")
			if e := os.MkdirAll(active, 0700); e != nil {
				t.Fatal(e)
			}
			journal := filepath.Join(active, "lost.keychain-db.state")
			if e := os.WriteFile(journal, []byte(`{"List":["/one","/two"],"Default":"/two"}`), 0600); e != nil {
				t.Fatal(e)
			}
			d.Runner = u.NewRunnerFunc(func(c u.Command) (u.CommandOutput, error) {
				if c.Program != "security" {
					t.Fatal("continued after failed recovery")
				}
				out := u.CommandOutput{}
				if len(c.Args) > 3 {
					if bad == "status" {
						out.ExitCode = 8
					}
				} else if c.Args[0] == "list-keychain" {
					out.Stdout = []byte("\"/one\"\n\"/two\"")
					if bad == "order" {
						out.Stdout = []byte("\"/two\"\n\"/one\"")
					}
					if bad == "stderr" {
						out.Stderr = []byte("one unreadable entry")
					}
				} else {
					out.Stdout = []byte("\"/two\"")
					if bad == "default" {
						out.Stdout = []byte("\"/one\"")
					}
				}
				return out, nil
			})
			_, e := RunBuild(context.Background(), BuildOptions{ArchiveOnly: true}, cm.NoiseLevelPolite, dirs, d)
			if e == nil || !fileExists(journal) {
				t.Fatal("failed restoration lost journal")
			}
			if bad == "status" && !strings.Contains(e.Error(), "status 8") {
				t.Errorf("wrong status: %v", e)
			}
		})
	}
}
func TestStrictInlineSettings(t *testing.T) {
	for _, raw := range []string{`{"x":"\uD800"}`, `{"x":"\uDC00"}`, `{"x":1e999}`} {
		dirs, d := testSession(t)
		if _, err := RunBuild(context.Background(), BuildOptions{Config: []string{raw}, ArchiveOnly: true}, cm.NoiseLevelPolite, dirs, d); err == nil || len(d.Runner.(*fakeIOSRunner).calls) != 0 {
			t.Errorf("accepted %s", raw)
		}
	}
	if _, err := resolveConfigs([]string{`{"x":"\uD83D\uDE00","y":1.2e30}`}); err != nil {
		t.Fatal(err)
	}
}
