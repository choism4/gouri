package deps

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/cargomobile2/util/git"
)

type fakeRunner struct {
	calls []util.Command
	fn    func(util.Command) (util.CommandOutput, error)
}

func (f *fakeRunner) Run(cmd util.Command) (util.CommandOutput, error) {
	f.calls = append(f.calls, cmd)
	out, err := f.fn(cmd)
	return util.CheckExitCode(cmd, out, err)
}

func TestFormulaFromGemOutdatedStrPreservesUpstreamQuirk(t *testing.T) {
	// Upstream regex names group `latest_version` but looks up `current_version`.
	_, err := FormulaFromGemOutdatedStr("cocoapods (1.14.0 < 1.15.0)")
	if err == nil || !strings.Contains(err.Error(), `Capture group "current_version" missing`) {
		t.Fatalf("expected upstream capture group quirk error, got %v", err)
	}
	_, err = FormulaFromGemOutdatedStr("not matching")
	if err == nil || !strings.Contains(err.Error(), "Failed to match regex") {
		t.Fatalf("expected regex search failure, got %v", err)
	}
}

func TestLoadOutdatedAndPrintNotice(t *testing.T) {
	r := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		switch cmd.Program {
		case "gem":
			if cmd.Args[0] == "list" {
				return util.CommandOutput{Stdout: []byte("cocoapods (1.15.2, 1.14.0)\nother (1.0.0)\n")}, nil
			}
			return util.CommandOutput{Stdout: []byte("")}, nil
		case "brew":
			if cmd.Args[0] == "outdated" {
				return util.CommandOutput{Stdout: []byte(`{"formulae":[{"name":"xcodegen","installed_versions":["2.38.0"],"current_version":"2.40.0"},{"name":"cocoapods","installed_versions":["1.14.0","1.14.1"],"current_version":"1.15.0"},{"name":"unrelated","installed_versions":["1.0"],"current_version":"2.0"}]}`)}, nil
			}
		}
		return util.CommandOutput{}, nil
	}}
	gc := NewGemCache(r)
	if err := gc.Initialize(); err != nil {
		t.Fatal(err)
	}
	if !gc.ContainsUnchecked("cocoapods") || !gc.ContainsUnchecked("other") || gc.ContainsUnchecked("missing") {
		t.Fatalf("unexpected gem cache contents")
	}
	outdated, err := LoadOutdated(r, gc)
	if err != nil {
		t.Fatal(err)
	}
	names := outdated.PackageNames()
	if len(names) != 2 || names[0] != "xcodegen" || names[1] != "cocoapods" {
		t.Fatalf("PackageNames = %v", names)
	}
	var buf bytes.Buffer
	outdated.PrintNotice(&buf)
	got := buf.String()
	if !strings.Contains(got, "`xcodegen` is at 2.38.0; latest version is 2.40.0") {
		t.Fatalf("missing single notice: %s", got)
	}
	if !strings.Contains(got, "`cocoapods` is at [1.14.0, 1.14.1]; latest version is 1.15.0") {
		t.Fatalf("missing multi notice: %s", got)
	}

	buf.Reset()
	(&Outdated{}).PrintNotice(&buf)
	if strings.TrimSpace(buf.String()) != "Apple dependencies are up to date" {
		t.Fatalf("empty notice = %q", buf.String())
	}
}

func TestGemCacheReinstallQuirkAndInstallAll(t *testing.T) {
	var out bytes.Buffer
	r := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		switch cmd.Program {
		case "which":
			if cmd.Args[0] == "xcodegen" {
				return util.CommandOutput{ExitCode: 0}, nil
			}
			return util.CommandOutput{ExitCode: 1}, errors.New("exit status 1")
		case "brew":
			if cmd.Args[0] == "list" {
				return util.CommandOutput{ExitCode: 1}, errors.New("exit status 1")
			}
			if cmd.Args[0] == "outdated" {
				return util.CommandOutput{Stdout: []byte(`{"formulae":[]}`)}, nil
			}
			return util.CommandOutput{ExitCode: 0}, nil
		case "gem":
			if cmd.Args[0] == "list" {
				return util.CommandOutput{Stdout: []byte("other (1.0.0)\n")}, nil
			}
			return util.CommandOutput{Stdout: []byte("")}, nil
		case "system_profiler":
			return util.CommandOutput{Stdout: []byte("Version: 15.0\n")}, nil
		default:
			return util.CommandOutput{ExitCode: 0}, nil
		}
	}}

	err := InstallAll(InstallAllOptions{
		Runner:             r,
		Out:                &out,
		ErrOut:             &out,
		Wrapper:            util.DefaultTextWrapper(),
		GOOS:               "darwin",
		DeviceCtlAvailable: false,
		NonInteractive:     true,
		SkipDevTools:       false,
		ReinstallDeps:      false,
	})
	if err != nil {
		t.Fatalf("InstallAll error: %v", err)
	}
	sawSudoGem := false
	sawIOSDeploy := false
	sawLibimobile := false
	for _, c := range r.calls {
		if c.Program == "sudo gem install" && len(c.Args) == 1 && c.Args[0] == "cocoapods" {
			sawSudoGem = true
		}
		if c.Program == "brew" && len(c.Args) == 2 && c.Args[0] == "reinstall" && c.Args[1] == "ios-deploy" {
			sawIOSDeploy = true
		}
		if c.Program == "brew" && len(c.Args) == 2 && c.Args[0] == "reinstall" && c.Args[1] == "libimobiledevice" {
			sawLibimobile = true
		}
	}
	if !sawSudoGem || !sawIOSDeploy || !sawLibimobile {
		t.Fatalf("missing expected install calls: sudoGem=%v iosDeploy=%v libimobile=%v calls=%+v", sawSudoGem, sawIOSDeploy, sawLibimobile, r.calls)
	}
	if !strings.Contains(out.String(), "Failed to install Rust Xcode plugin") || !strings.Contains(out.String(), "retired Rust-only step") {
		t.Fatalf("expected retired xcode plugin notice in output, got:\n%s", out.String())
	}
}

func TestXcodePluginHelpersAndRetirement(t *testing.T) {
	tmp := t.TempDir()
	userDir := filepath.Join(tmp, "user")
	appDir := filepath.Join(tmp, "Xcode.app", "Contents")
	repoDir := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(filepath.Join(userDir, "Plug-ins", "Rust.ideplugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repoDir, "Plug-ins", "Rust.ideplugin", "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := filepath.Join(repoDir, "Plug-ins", "Rust.ideplugin", "Contents", "Info.plist")
	if err := os.WriteFile(plist, []byte("<string>FAKE-UUID-0001</string>"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		switch cmd.Program {
		case "xcode-select":
			return util.CommandOutput{Stdout: []byte("/Applications/Xcode.app/Contents/Developer\n")}, nil
		case "defaults":
			return util.CommandOutput{Stdout: []byte("FAKE-UUID-0001\n")}, nil
		default:
			return util.CommandOutput{}, errors.New("unexpected")
		}
	}}
	devDir, err := XcodeDeveloperDir(r)
	if err != nil || devDir != "/Applications/Xcode.app/Contents/Developer" {
		t.Fatalf("XcodeDeveloperDir = (%q, %v)", devDir, err)
	}
	parent, err := XcodeAppDir(devDir)
	if err != nil || parent != filepath.FromSlash("/Applications/Xcode.app/Contents") {
		t.Fatalf("XcodeAppDir = (%q, %v)", parent, err)
	}

	ctx := NewXcodePluginContextWithPaths(r, git.RepoFromPath(repoDir, r), userDir, appDir, 15, 0)
	if !strings.Contains(ctx.XcodeSpecDir, "LanguageSpecifications") {
		t.Fatalf("expected Xcode 11+ spec dir, got %q", ctx.XcodeSpecDir)
	}
	ctxEleven := NewXcodePluginContextWithPaths(r, git.RepoFromPath(repoDir, r), userDir, appDir, 11, 0)
	if !strings.Contains(ctxEleven.XcodeSpecDir, "LanguageSpecifications") {
		t.Fatalf("expected Xcode 11.0 boundary spec dir, got %q", ctxEleven.XcodeSpecDir)
	}
	status, err := ctx.CheckUUID()
	if err != nil || !status.Supported || status.UUID != "FAKE-UUID-0001" {
		t.Fatalf("CheckUUID = (%+v, %v)", status, err)
	}
	ctxOld := NewXcodePluginContextWithPaths(r, git.RepoFromPath(repoDir, r), userDir, appDir, 10, 3)
	if !strings.HasSuffix(ctxOld.XcodeSpecDir, "Specifications") {
		t.Fatalf("expected pre-11 spec dir, got %q", ctxOld.XcodeSpecDir)
	}

	err = InstallXcodePlugin(r, util.DefaultTextWrapper(), false, 15, 0, &bytes.Buffer{}, &bytes.Buffer{})
	var retired *RetiredError
	if !errors.As(err, &retired) {
		t.Fatalf("expected RetiredError, got %v", err)
	}
}
