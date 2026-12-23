// SPDX-License-Identifier: Apache-2.0 OR MIT
package android

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	ca "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	mobile "github.com/choism4/gouri/internal/port/tauricli/mobile"
)

type buildFixture struct {
	opts     BuildOptions
	dirs     BuildDirs
	meta     BuildConfigMeta
	deps     BuildDeps
	project  string
	commands []util.Command
	options  []mobile.CliOptions
	logs     []string
	tool     func(util.Command) (util.CommandOutput, error)
}

func fakeBuild(t *testing.T) *buildFixture {
	t.Helper()
	root, tauri, dist, project := makeRunnableBuildProject(t)
	f := &buildFixture{project: project, dirs: BuildDirs{Tauri: tauri, Frontend: root}, opts: BuildOptions{CI: true, Targets: []string{"aarch64"}}}
	v := "2.1.0"
	f.meta = BuildConfigMeta{Identifier: "com.ex.demo", ProductName: "demo", FrontendDistDir: dist, TauriConfig: TauriConfig{Version: &v, Bundle: BundleConfig{Android: AndroidBundleConfig{MinSDKVersion: 27}}}, RawConfigJSON: []byte(`{"identifier":"com.ex.demo"}`)}
	env := map[string]string{"HOME": root, "PATH": "/bin", "Path": "/bin", "PATHEXT": ".EXE", "ProgramData": root, "SystemRoot": root, "TEMP": root, "TMP": root, "USERPROFILE": root, "ANDROID_HOME": "/opt/sdk", "NDK_HOME": "/opt/sdk/ndk", "JAVA_HOME": "/opt/jdk", "CGO_LDFLAGS": "-lm"}
	log := func(m string) { f.logs = append(f.logs, m) }
	f.deps = BuildDeps{
		HostGOOS: "darwin", HostGOARCH: "arm64", PlatformVersion: "15.6",
		Environ: []string{"GOOS=android", "CGO_ENABLED=stale", "TAURI_ENV_DEBUG=true", "WRY_A_CLASS_EXTENSION=discard", "WRY_B_CLASS_INIT=discard", "KEEP=yes"},
		Info:    log, Warn: log, Error: log,
		EnvOpts: EnvOpts{LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok },
			Stat: func(p string) (os.FileInfo, error) {
				switch filepath.ToSlash(p) {
				case "/opt/sdk", "/opt/sdk/ndk", "/opt/jdk":
					return fakeFileInfo{isDir: true}, nil
				}
				return os.Stat(p)
			},
			ReadVer: func(string) (ca.Revision, error) { return ca.Revision{Triple: util.VersionTriple{Major: 29}}, nil }},
		Exists: func(string) bool { return true },
		WriteOptions: func(_ mobile.Target, _ string, opts mobile.CliOptions) (func(), error) {
			f.options = append(f.options, opts)
			return nil, nil
		},
		Runner: util.NewRunnerFunc(func(c util.Command) (util.CommandOutput, error) {
			f.commands = append(f.commands, c)
			if f.tool != nil {
				return f.tool(c)
			}
			return util.CommandOutput{}, nil
		}),
	}
	return f
}
func (f *buildFixture) run() error {
	_, err := RunBuild(f.opts, cm.NoiseLevelPolite, f.dirs, f.meta, f.deps)
	return err
}

func TestBuildPipeline(t *testing.T) {
	for _, debug := range []bool{false, true} {
		f := fakeBuild(t)
		f.opts.Debug = debug
		f.opts.Features = []string{"arg"}
		f.opts.Args = []string{"-v", "-mod=readonly"}
		f.opts.SplitPerABI = true
		f.opts.Config = []string{`{"build":{"features":["configured"],"beforeBuildCommand":{"script":"a && b","cwd":"web"}},"bundle":{"android":{"minSdkVersion":31}}}`, "other.json"}
		f.deps.ReadFile = func(path string) ([]byte, error) {
			if path != "other.json" {
				t.Fatal(path)
			}
			return []byte("{/* project */\"bundle\":{\"android\":{\"debugApplicationIdSuffix\":\".test\"}}}"), nil
		}
		f.deps.SigningEnv = map[string]string{"ANDROID_KEY_PASSWORD": "fake-marker", "GOOS": "android"}
		f.tool = func(c util.Command) (util.CommandOutput, error) {
			return util.CommandOutput{Stdout: []byte(c.Program + " printed"), Stderr: []byte(c.Program + " diagnostic")}, nil
		}
		if err := f.run(); err != nil {
			t.Fatal(err)
		}
		if len(f.commands) != 4 || len(f.options) != 1 {
			t.Fatal(len(f.commands), len(f.options))
		}
		hook, goBuild, aab := f.commands[0], f.commands[1], f.commands[3]
		if hook.Program != "sh" || !slices.Equal(hook.Args, []string{"-c", "a && b"}) || hook.Dir != filepath.Join(f.dirs.Tauri, "web") {
			t.Fatal(hook.Args, hook.Dir)
		}
		for k, v := range map[string]string{"TAURI_ENV_TARGET_TRIPLE": "aarch64-linux-android", "TAURI_ENV_ARCH": "aarch64", "TAURI_ENV_PLATFORM": "android", "TAURI_ENV_FAMILY": "unix", "TAURI_ENV_PLATFORM_VERSION": "15.6"} {
			if hook.Env[k] != v {
				t.Errorf("%s = %s", k, hook.Env[k])
			}
		}
		if v, ok := hook.Env["TAURI_ENV_DEBUG"]; ok != debug || debug && v != "true" {
			t.Fatalf("debug=%v, got %q", debug, v)
		}
		for i, c := range f.commands {
			if !c.ReplaceEnv || c.Env["KEEP"] != "yes" || c.Env["WRY_A_CLASS_EXTENSION"] != "" || c.Env["WRY_B_CLASS_INIT"] != "" || c.Stdout != util.Capture || c.Stderr != util.Capture {
				t.Fatalf("command %d inheritance", i)
			}
			if i != 1 && (c.Env["GOOS"] != "" || c.Env["CGO_ENABLED"] != "") {
				t.Fatal("host env")
			}
			if (i >= 2) != (c.Env["ANDROID_KEY_PASSWORD"] == "fake-marker") {
				t.Fatal("signing scope")
			}
		}
		for _, msg := range []string{"go printed", "go diagnostic", "sh printed", "sh diagnostic"} {
			if !slices.Contains(f.logs, msg) {
				t.Errorf("missing %s", msg)
			}
		}
		if !slices.Contains(goBuild.Args, "arg,configured") || !slices.Equal(goBuild.Args[len(goBuild.Args)-3:], []string{"-v", "-mod=readonly", "."}) || slices.Contains(goBuild.Args, "-trimpath") == debug {
			t.Fatal(goBuild.Args)
		}
		if goBuild.Env["CC"] != "/opt/sdk/ndk/toolchains/llvm/prebuilt/darwin-x86_64/bin/aarch64-linux-android31-clang" || !strings.Contains(goBuild.Env["CGO_LDFLAGS"], "-lm") || !strings.Contains(goBuild.Env["CGO_LDFLAGS"], PageSize16KLDFlag) {
			t.Fatal("compiler or link flags")
		}
		if !strings.HasPrefix(aab.Args[2], "bundleArm64") {
			t.Fatal(aab.Args)
		}
		o := f.options[0]
		if !slices.Equal(o.Features, []string{"arg", "configured"}) || !slices.Equal(o.Args, f.opts.Args) || len(o.Config) != 2 || !strings.Contains(string(o.Config[0]), "configured") || !strings.Contains(string(o.Config[1]), ".test") {
			t.Fatal("lost IDE options")
		}
		for path, part := range map[string]string{"app/build.gradle.kts": `applicationIdSuffix = ".test"`, "app/src/main/assets/tauri.conf.json": `"minSdkVersion":31`} {
			raw, err := os.ReadFile(filepath.Join(f.project, path))
			if err != nil || !strings.Contains(string(raw), part) {
				t.Fatalf("%s: %v, missing %s", path, err, part)
			}
		}
	}
}

func TestBuildRefusesSecretsBeforeHandoff(t *testing.T) {
	const marker = "fake-sign-8592"
	for _, stage := range []string{"arg", "feature", "script", "program", "device", "config", "properties", "gradle", "resource", "inline", "process", "supplied", "short", "escaped", "decoded", "overlay"} {
		t.Run(stage, func(t *testing.T) {
			f := fakeBuild(t)
			secret := marker
			if stage == "short" {
				secret = "@%"
			} else if stage == "escaped" {
				secret = `p"w<&12345`
			}
			f.deps.SigningEnv = map[string]string{"ANDROID_KEY_PASSWORD": secret}
			path := "app/src/main/assets/tauri.conf.json"
			switch stage {
			case "arg":
				f.opts.Args = []string{"-x=" + secret}
			case "short", "feature":
				f.opts.Features = []string{secret}
			case "process":
				f.deps.SigningEnv = nil
				t.Setenv("ANDROID_KEYSTORE_PASSWORD", secret)
				f.opts.Features = []string{secret}
			case "supplied":
				f.deps.SigningEnv = nil
				f.deps.Environ = append(f.deps.Environ, "ANDROID_KEYSTORE_PASSWORD="+secret)
				f.opts.Features = []string{secret}
			case "script":
				f.meta.BeforeBuildCommand = []string{"echo " + secret}
			case "program":
				f.deps.GoBin = secret
			case "device":
				f.opts.TargetDevice = &mobile.TargetDevice{Name: secret}
			case "properties":
				path = "app/tauri.properties"
				v := "1.2.3-" + secret
				f.meta.TauriConfig.Version = &v
			case "gradle":
				path = "app/build.gradle.kts"
				f.meta.TauriConfig.Bundle.Android.DebugApplicationIDSuffix = &secret
			case "inline":
				f.opts.Config = []string{`{"x":"` + secret}
			case "overlay":
				f.opts.Config = []string{`{"x":"` + secret + `"}`, `{"x":null}`}
			case "decoded":
				f.meta.RawConfigJSON = []byte(`{"x":"fake-sign-859\u0032"}`)
			case "config", "escaped":
				f.meta.RawConfigJSON, _ = json.Marshal(map[string]string{"x": secret})
			case "resource":
				path = "app/src/main/assets/file"
				f.meta.TauriConfig.Bundle.Resources = &BundleResources{List: []string{"asset"}}
				if err := os.WriteFile(filepath.Join(f.dirs.Tauri, "asset"), []byte(secret), 0600); err != nil {
					t.Fatal(err)
				}
				f.deps.Resources = fixtureResource{}
			}
			before, _ := os.ReadFile(filepath.Join(f.project, path))
			err := f.run()
			if err == nil || strings.Contains(err.Error(), secret) || strings.Contains(strings.Join(f.logs, " "), secret) {
				t.Fatal("expected safe refusal")
			}
			after, _ := os.ReadFile(filepath.Join(f.project, path))
			if string(before) != string(after) {
				t.Fatal("unsafe write occurred")
			}
			if stage != "resource" && stage != "config" && stage != "escaped" && stage != "decoded" && (len(f.commands) != 0 || len(f.options) != 0) {
				t.Fatal("tool/options reached before refusal")
			}
		})
	}
}

type fixtureResource struct{}

func (fixtureResource) Resolve(string, *BundleResources) ([]ResourceEntry, error) {
	return []ResourceEntry{{Src: "asset", Target: "file"}}, nil
}

func TestBuildFiltersOutputsAndFailures(t *testing.T) {
	for _, step := range []string{"sh", "go", "gradlew", "options", "callback"} {
		t.Run(step, func(t *testing.T) {
			f := fakeBuild(t)
			f.meta.BeforeBuildCommand = []string{"compile"}
			const secret = `fake-"marker`
			t.Setenv("ANDROID_KEY_PASSWORD", secret)
			f.deps.SigningEnv = map[string]string{"STORE_PASSWORD": secret + "-suffix"}
			line := `problem fake-\"marker fake-"marker-suffix`
			f.tool = func(c util.Command) (util.CommandOutput, error) {
				out := util.CommandOutput{Stdout: []byte("printed " + line), Stderr: []byte("stderr " + line)}
				if filepath.Base(c.Program) == step {
					out.ExitCode = 3
				}
				return out, nil
			}
			if step == "options" {
				f.deps.WriteOptions = func(mobile.Target, string, mobile.CliOptions) (func(), error) { return nil, errors.New(line) }
			}
			if step == "callback" {
				f.deps.CheckMismatchedPackages = func(string, string) error { return errors.New(line) }
			}
			err := f.run()
			if err == nil {
				t.Fatal("failure hidden")
			}
			all := strings.Join(f.logs, "\n") + err.Error()
			if strings.Contains(all, "marker") || strings.Contains(all, "suffix") {
				t.Fatal("redaction failed")
			}
			if step != "callback" && (!strings.Contains(all, "printed") || !strings.Contains(all, "stderr")) {
				t.Fatal("missing diagnostics")
			}
		})
	}
}

func TestBuildFrontendDist(t *testing.T) {
	for _, kind := range []string{"src-tauri", "symlink", "children", "target"} {
		t.Run(kind, func(t *testing.T) {
			f := fakeBuild(t)
			want := "is the `src-tauri` folder"
			switch kind {
			case "src-tauri":
				f.meta.FrontendDistDir = f.dirs.Tauri
			case "symlink":
				link := filepath.Join(f.dirs.Frontend, "web")
				if err := os.Symlink(f.dirs.Tauri, link); err != nil {
					t.Skip(err)
				}
				f.meta.FrontendDistDir = link
			case "children":
				for _, name := range []string{"node_modules", "src-tauri"} {
					if err := os.Mkdir(filepath.Join(f.meta.FrontendDistDir, name), 0755); err != nil {
						t.Fatal(err)
					}
				}
				want = "[\"node_modules\", \"src-tauri\"]"
			case "target":
				p := filepath.Join(f.meta.FrontendDistDir, "output")
				if err := os.Mkdir(p, 0755); err != nil {
					t.Fatal(err)
				}
				f.opts.Args = []string{"--target-dir", p}
				want = "[\"output\"]"
			}
			if err := f.run(); err == nil || !strings.Contains(err.Error(), want) || len(f.commands) != 0 {
				t.Fatalf("wanted %s before compilation, got %v", want, err)
			}
		})
	}
}

func TestBuildOverlayComposition(t *testing.T) {
	f := fakeBuild(t)
	f.meta.RawConfigJSON = []byte(`{"a":{"b":{},"a":{"a":[]}},"build":{"features":["old"],"beforeBuildCommand":"old"}}`)
	f.meta.BeforeBuildCommand = []string{"old"}
	f.meta.BuildFeatures = []string{"old"}
	f.opts.Config = []string{`{"a":null,"build":null}`, `{"a":{"b":{"c":true}}}`}
	if err := f.run(); err != nil {
		t.Fatal(err)
	}
	if f.commands[0].Program != "go" || slices.Contains(f.commands[0].Args, "-tags") || len(f.options[0].Config) != 2 {
		t.Fatal("deleted metadata survived")
	}
	b, err := os.ReadFile(filepath.Join(f.project, "app/src/main/assets/tauri.conf.json"))
	if err != nil || string(b) != `{"a":{"a":{"a":[]},"b":{"c":true}}}` {
		t.Fatal(string(b), err)
	}
}

func TestBuildArgumentForms(t *testing.T) {
	o, e := ParseBuildArgs([]string{"-dt", "-taarch64", "-t=x86_64", "-fa,b", "--features=", "-cx.json", "--config=y.json", "--", "-do"}, nil)
	if e != nil || !o.Debug || o.Open || !slices.Equal(o.Targets, []string{"aarch64", "x86_64"}) || !slices.Equal(o.Config, []string{"x.json", "y.json"}) || !slices.Equal(o.Features, []string{"a", "b", ""}) || !slices.Equal(o.Args, []string{"-do"}) {
		t.Fatal(o, e)
	}
	for _, args := range [][]string{{"--config", "--target=x"}, {"-dd"}, {"--open", "-o"}} {
		if _, err := ParseBuildArgs(args, nil); err == nil {
			t.Fatal(args)
		}
	}
	for _, ci := range []string{"1", "yes"} {
		if _, err := ParseBuildArgs(nil, func(string) (string, bool) { return ci, true }); err == nil {
			t.Fatal(ci)
		}
	}
}

func TestBuildWindowsHookAndWarning(t *testing.T) {
	f := fakeBuild(t)
	f.deps.HostGOOS = "windows"
	f.opts.IgnoreVersionMismatches = true
	f.deps.SigningEnv = map[string]string{"SIGNING_KEY": "fake-warning"}
	f.deps.CheckMismatchedPackages = func(string, string) error { return errors.New("ignored fake-warning") }
	if err := os.MkdirAll(filepath.Join(f.project, "app/src/main/java/com/ex/app"), 0755); err != nil {
		t.Fatal(err)
	}
	f.meta.RawConfigJSON = []byte(`{"identifier":"com.ex.app","build":{"beforeBuildCommand":"a && b"}}`)
	f.meta.BundleIdentifierSource = "fake-warning"
	f.tool = func(c util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{}, errors.New("stop at hook")
	}
	err := f.run()
	if err == nil || !strings.Contains(err.Error(), "stop at hook") || len(f.commands) != 1 {
		t.Fatal(err)
	}
	c := f.commands[0]
	if c.Program != "cmd" || !slices.Equal(c.Args, []string{"/S", "/C", "a && b"}) || c.Dir != f.dirs.Frontend {
		t.Fatal(c.Program, c.Args, c.Dir)
	}
	logs := strings.Join(f.logs, "\n")
	if strings.Contains(logs, "fake-warning") || !strings.Contains(logs, "ignored") || !strings.Contains(logs, "ends with") {
		t.Fatal("missing or unfiltered warnings")
	}
}

// Setup uses Rust's Unicode predicate. cargo-mobile2 separately restricts app identifiers.
func TestSetupBuildUnicode(t *testing.T) {
	if err := SetupAndroidBuild(BuildOptions{}, BuildDirs{}, BuildConfigMeta{Identifier: "com.예시.demo"}, BuildDeps{}); err != nil {
		t.Fatal(err)
	}
}

func TestBuildRefusesSecretLockPath(t *testing.T) {
	f := fakeBuild(t)
	f.deps.SigningEnv = map[string]string{"STORE_PASSWORD": "lock-marker"}
	f.deps.OutDir = filepath.Join(f.dirs.Tauri, "lock-marker")
	f.deps.AcquireLock = func(string) (func(), error) { t.Fatal("unsafe lock path"); return nil, nil }
	if err := f.run(); err == nil || strings.Contains(err.Error(), "lock-marker") || len(f.options) > 0 {
		t.Fatal("expected refusal before lock and options")
	}
}

func TestBuildSigningEnvironment(t *testing.T) {
	f := fakeBuild(t)
	f.meta.BeforeBuildCommand = []string{"build"}
	f.meta.RawConfigJSON = []byte(`{"bundle":{"android":{"minSdkVersion":27}}}`)
	f.opts.Open = true
	f.deps.SigningEnv = map[string]string{"ANDROID_KEY_ALIAS": "demo", "ANDROID_KEYSTORE_PATH": "app", "ANDROID_KEY_PASSWORD": "android"}
	keep := map[string]string{"PATH": "/home/u/upload-tools/bin:/usr/bin", "NODE_OPTIONS": "--max-old-space-size=4096", "NPM_TOKEN": "fake-npm", "SENTRY_AUTH_TOKEN": "fake-sentry", "VITE_MAPS_API_KEY": "fake-maps", "USE_KEYSTORE": "1", "npm_config_password_store": "a"}
	for k, v := range keep {
		f.deps.Environ = append(f.deps.Environ, k+"="+v)
	}
	f.deps.Environ = append(f.deps.Environ, "KEY_ALIAS=upload", "ANDROID_KEYSTORE_PASSWORD=4096")
	f.deps.OpenAndroidStudio = func(_ *ca.Config, e *ca.Env) error {
		for k := range e.ExplicitEnv() {
			if signingVariable(k) {
				t.Fatalf("IDE received %s", k)
			}
		}
		return nil
	}
	if err := f.run(); err != nil {
		t.Fatal(err)
	}
	for i, c := range f.commands {
		if i < 2 {
			for k, v := range keep {
				if c.Env[k] != v {
					t.Errorf("lost %s", k)
				}
			}
		}
		for _, k := range []string{"KEY_ALIAS", "ANDROID_KEYSTORE_PASSWORD", "ANDROID_KEY_ALIAS", "ANDROID_KEYSTORE_PATH", "ANDROID_KEY_PASSWORD"} {
			if _, ok := c.Env[k]; ok != (i >= 2) {
				t.Fatalf("command %d signing scope %s", i, k)
			}
		}
	}
}
func TestBuildLookupCredential(t *testing.T) {
	f := fakeBuild(t)
	old := f.deps.EnvOpts.LookupEnv
	f.deps.EnvOpts.LookupEnv = func(k string) (string, bool) {
		if k == "ANDROID_KEY_PASSWORD" {
			return "fake-sensitive", true
		}
		return old(k)
	}
	version := "2.1.0-fake-sensitive"
	f.meta.TauriConfig.Version = &version
	err := f.run()
	if err == nil || !strings.Contains(err.Error(), "ANDROID_KEY_PASSWORD") || !strings.Contains(err.Error(), "tauri.properties") || strings.Contains(err.Error(), "fake-sensitive") {
		t.Fatal("missing safe diagnosis")
	}
	f.opts.Features = []string{"fake-sensitive"}
	f.meta.TauriConfig.Version = nil
	if err := f.run(); err == nil || len(f.commands) != 0 || len(f.options) != 0 {
		t.Fatal("unsafe feature")
	}
}

func TestSigningCredentialSources(t *testing.T) {
	for _, key := range []string{"RELEASE_STORE_PASSWORD", "ANDROID_KEY_BASE64"} {
		t.Run(key, func(t *testing.T) {
			const marker = "fake-release-72319"
			f := fakeBuild(t)
			f.meta.BeforeBuildCommand = []string{"compile"}
			if key == "ANDROID_KEY_BASE64" {
				t.Setenv(key, marker)
				f.deps.Environ = nil
			} else {
				f.deps.SigningEnv = map[string]string{key: marker}
			}
			f.tool = func(c util.Command) (util.CommandOutput, error) {
				return util.CommandOutput{Stdout: []byte("tool output " + c.Env[key])}, nil
			}
			if err := f.run(); err != nil {
				t.Fatal(err)
			}
			if len(f.commands) < 3 {
				t.Fatal("missing hook, Go or Gradle")
			}
			for i, c := range f.commands {
				v, ok := c.Env[key]
				if !c.ReplaceEnv || (i < 2 && ok) || (i >= 2 && v != marker) {
					t.Fatalf("unexpected signing scope for command %d", i)
				}
			}
			logs := strings.Join(f.logs, "\n")
			if strings.Contains(logs, marker) || !strings.Contains(logs, "tool output <redacted>") {
				t.Fatal("credential was not redacted")
			}
			path := filepath.Join(f.project, "app", "tauri.properties")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			version := "2.1.0-" + marker
			f.meta.TauriConfig.Version = &version
			err = f.run()
			if err == nil || strings.Contains(err.Error(), marker) || !strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "tauri.properties") {
				t.Fatal("missing safe refusal")
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != string(before) {
				t.Fatal("refusal modified properties")
			}
		})
	}
}
