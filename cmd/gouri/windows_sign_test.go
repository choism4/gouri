package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

// Argument vectors recorded with tauri-cli 2.12.6 custom_sign_settings and
// tauri-bundler 2.10.6 sign_command_custom, sign_command_default and should_sign.
func TestWindowsSignArguments(t *testing.T) {
	dir := t.TempDir()
	thumb, url, digest := "sample", "https://ts.example", "sha384"
	for _, c := range []struct {
		url, alg *string
		tsp      bool
		want     []string
	}{
		{nil, nil, false, []string{"sign", "/fd", "sha256", "/sha1", "sample", "/d", "Notes Viewer", "Notes Viewer.exe"}},
		{&url, nil, false, []string{"sign", "/fd", "sha256", "/sha1", "sample", "/d", "Notes Viewer", "/t", url, "Notes Viewer.exe"}},
		{&url, &digest, true, []string{"sign", "/fd", "sha384", "/sha1", "sample", "/d", "Notes Viewer", "/tr", url, "/td", "sha384", "Notes Viewer.exe"}},
	} {
		w := &core.WindowsBundleConfig{CertificateThumbprint: &thumb, TimestampURL: c.url, DigestAlgorithm: c.alg, TSP: c.tsp}
		s := windowsSigner{args: windowsSignArgs("Notes Viewer", w)}
		if got := s.arguments("Notes Viewer.exe"); !slices.Equal(got, c.want) {
			t.Error(got)
		}
	}
	writeTestFile(t, filepath.Join(dir, "file with spaces.txt"), "fixture")
	writeTestFile(t, filepath.Join(dir, "present"), "fixture")
	for _, c := range []struct {
		command, tool string
		args          []string
	}{
		{`"wrapper sign %1"`, "wrapper", []string{"sign", "Notes Viewer.exe"}},
		{`"wrapper  --file=%1 %1 %1"`, "wrapper", []string{"", "--file=%1", "Notes Viewer.exe", "Notes Viewer.exe"}},
		{`{"cmd":"custom tool","args":["file with spaces.txt","--name","notes","%1"]}`, "custom tool", []string{filepath.Join(dir, "file with spaces.txt"), "--name", "notes", "Notes Viewer.exe"}},
		{`{"cmd":"./signer","args":["./present","missing","%1"]}`, "./signer", []string{dir + string(filepath.Separator) + "./present", "missing", "Notes Viewer.exe"}},
	} {
		cfg := core.Config{Bundle: core.BundleConfig{Windows: &core.WindowsBundleConfig{CertificateThumbprint: &thumb, SignCommand: json.RawMessage(c.command)}}}
		s, err := newWindowsSigner(dir, cfg, false)
		if err != nil || s == nil {
			t.Fatal(err)
		}
		if got := s.arguments("Notes Viewer.exe"); s.tool != c.tool || !slices.Equal(got, c.args) {
			t.Errorf("%q %q", s.tool, got)
		}
		if disabled, err := newWindowsSigner(dir, cfg, true); err != nil || disabled != nil {
			t.Fatal("--no-sign", err)
		}
	}
	for path, want := range map[string]bool{"x.exe": true, "x.dll": true, "x.DLL": false, "x.EXE": false, "a.msi": false, "x.pdb": false, "hello": false} {
		if signableWindowsResource(path) != want {
			t.Error(path)
		}
	}
	for _, version := range []string{"", "10.0.19041.0", "10.0.26000.0"} {
		file := filepath.Join(dir, version, "x64", "signtool.exe")
		writeTestFile(t, file, "fixture")
		if got := signToolInSDK(dir, "x64"); got != file {
			t.Errorf("tool = %q, want %q", got, file)
		}
	}
}

func TestWindowsSignConfig(t *testing.T) {
	root := t.TempDir()
	src, out := filepath.Join(root, "src-tauri"), filepath.Join(root, "backend")
	writeTestFile(t, filepath.Join(src, "tauri.conf.json"), `{"identifier":"org.example.notes","bundle":{"windows":{
        "certificate-thumbprint":"sample","digest-algorithm":"sha384","timestamp-url":"https://ts.example","tsp":true,
        "sign-command":{"cmd":"signer","args":["./options.txt","%1"]}}}}`)
	writeTestFile(t, filepath.Join(src, "options.txt"), "example")
	project, err := migrate.TranslateProjectConfig(migrate.ProjectConfigOptions{SrcTauriDir: src, OutputDir: out})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range project.Warnings {
		if strings.Contains(w, "bundle.windows") {
			t.Error(w)
		}
	}
	cfg, err := core.ParseConfig(project.ConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	w := cfg.Bundle.Windows
	if w == nil || !w.TSP || w.CertificateThumbprint == nil || *w.CertificateThumbprint != "sample" || w.TimestampURL == nil || *w.TimestampURL != "https://ts.example" || w.DigestAlgorithm == nil || *w.DigestAlgorithm != "sha384" {
		t.Fatal("lost Windows signing settings")
	}
	signer, err := newWindowsSigner(out, cfg, false)
	if err != nil || signer == nil || signer.dir != src || filepath.Clean(signer.args[0]) != filepath.Join(src, "options.txt") {
		t.Fatal("lost relative command paths", err)
	}
	for _, invalid := range []string{`null`, `"false"`, `1`} {
		_, _, err := migrate.TranslateConfigBytes([]byte(`{"identifier":"org.example.notes","bundle":{"windows":{"tsp":`+invalid+`}}}`), "Notes")
		if err == nil || !strings.Contains(err.Error(), "bundle.windows.tsp") {
			t.Errorf("invalid tsp %s: %v", invalid, err)
		}
	}
	for _, invalid := range []string{`{"cmd":"no-args"}`, `{"cmd":"test","args":["%1"],"unknown":true}`, `["command"]`} {
		_, _, err := migrate.TranslateConfigBytes([]byte(`{"identifier":"org.example.notes","bundle":{"windows":{"signCommand":`+invalid+`}}}`), "Notes")
		if err == nil || !strings.Contains(err.Error(), "bundle.windows.signCommand") {
			t.Errorf("invalid signer %s: %v", invalid, err)
		}
	}
}

func TestBuildInLinkedWorkspace(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	physical, link := filepath.Join(root, "work"), filepath.Join(root, "workspace")
	writeTestFile(t, filepath.Join(physical, core.ConfigFileName), `{"bundle":{"windows":{"signCommand":"tool %1"}}}`)
	if err := os.Symlink(physical, link); err != nil {
		t.Skipf("directory symlinks unavailable: %v", err)
	}
	path, clean, err := projectBuildOverlay(link, core.Config{}, "")
	if err != nil || clean == nil {
		t.Fatalf("overlay: %q %v", path, err)
	}
	defer clean()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var overlay struct{ Replace map[string]string }
	if err := json.Unmarshal(raw, &overlay); err != nil {
		t.Fatal(err)
	}
	one, two := overlay.Replace[filepath.Join(link, core.ConfigFileName)], overlay.Replace[filepath.Join(physical, core.ConfigFileName)]
	if one == "" || one != two {
		t.Fatal(overlay.Replace)
	}
	tool := filepath.Join(link, "target", ".tauri", "tool")
	if err := saveInstallerTool(tool, []byte("data")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(physical, "target", ".tauri", "tool")); err != nil || string(got) != "data" {
		t.Fatalf("cache: %q %v", got, err)
	}
}

func TestWindowsSigningBuildOnly(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "go.mod"), "module example.org/notes\n\ngo 1.25\n")
	writeTestFile(t, filepath.Join(root, "main.go"), "package main\nimport (\"embed\";\"fmt\")\n//go:embed gouri*.conf.json\nvar config embed.FS\nfunc main(){fmt.Println(config.ReadDir(\".\"))}\n")
	files := map[string]string{
		core.ConfigFileName:            `{"bundle":{"windows":{"signCommand":"tool packaging-marker-abc %1","minimumWebview2Version":"visible-marker"}}}`,
		"gouri.windows.conf.json":      `{"bundle":{"windows":{"signCommand":{"cmd":"tool","args":["packaging-marker-def","%1"]}}}}`,
		core.CLIOverrideConfigFileName: `{"bundle":{"windows":{"timestampUrl":"packaging-marker-ghi","nsis":null}}}`,
	}
	for k, v := range files {
		writeTestFile(t, filepath.Join(root, k), v)
	}
	bin := filepath.Join(t.TempDir(), "app"+hostExeSuffix())
	if err := runGoBuild(root, bin, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("packaging-marker-")) || !bytes.Contains(data, []byte("visible-marker")) || !bytes.Contains(data, []byte(`"nsis":null`)) {
		t.Fatal("incorrect embedded runtime configuration")
	}
	for file, want := range files {
		src, err := os.ReadFile(filepath.Join(root, file))
		if err != nil || string(src) != want {
			t.Fatal("source changed", file, err)
		}
	}
}

// Exercise the actual installer compilers with a recording command. No
// certificate, store or timestamp service is involved.
func TestBuildNSISAllOptionsSigning(t *testing.T) {
	if _, err := exec.LookPath("makensis"); err != nil {
		t.Skip("makensis not installed")
	}
	exerciseWindowsSigning(t, core.BundleTargetNSIS)
}
func TestBuildMSIAllOptionsSigning(t *testing.T) {
	if _, _, err := findWix(); err != nil {
		t.Skip("WiX not installed")
	}
	exerciseWindowsSigning(t, core.BundleTargetMSI)
}

func exerciseWindowsSigning(t *testing.T, target string) {
	t.Helper()
	dir, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	src := filepath.Join(dir, "record.go")
	writeTestFile(t, src, `package main
import("fmt";"os";"path/filepath")
func main(){
 if os.Args[1]=="verify"{os.Exit(1)}
 if len(os.Args)!=3 || os.Args[1]!="record file"{os.Exit(2)}
 path:=os.Args[2]
 if _,err:=os.Stat(path);err!=nil{os.Exit(3)}
 f,err:=os.OpenFile(os.Getenv("GOURI_TEST_SIGN_LOG"),os.O_CREATE|os.O_APPEND|os.O_WRONLY,0600)
 if err!=nil{os.Exit(4)}
 defer f.Close()
 fmt.Fprintln(f,filepath.Base(path))
}
`)
	tool := filepath.Join(dir, "test signer"+hostExeSuffix())
	build := exec.Command("go", "build", "-o", tool, src)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v %s", err, out)
	}
	log := filepath.Join(dir, "observed.txt")
	t.Setenv("GOURI_TEST_SIGN_LOG", log)
	t.Setenv("TAURI_WINDOWS_SIGNTOOL_PATH", tool)
	t.Setenv("TAURI_SKIP_SIDECAR_SIGNATURE_CHECK", "")
	cfg := installerTestConfig()
	raw, _ := json.Marshal(map[string]any{"cmd": tool, "args": []string{"record file", "%1"}})
	cfg.Bundle.Windows = &core.WindowsBundleConfig{SignCommand: raw}
	opts := platformBuildOpts{installers: []string{target}}
	paths, _, err := buildInstallers(dir, t.TempDir(), cfg, app, "windows", opts, io.Discard)
	if err != nil || len(paths) != 1 {
		t.Fatalf("%s: %v", target, err)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(string(b)), "\n")
	want := []string{"helper.exe", "x.dll", "Demo App.exe"}
	if target == core.BundleTargetNSIS {
		if len(got) != 6 || got[4] == "" {
			t.Fatalf("missing NSIS uninstaller call on %s: %q", runtime.GOOS, got)
		}
		want = append(want, "nsis_tauri_utils.dll", got[4])
	}
	want = append(want, filepath.Base(paths[0]))
	if !slices.Equal(got, want) {
		t.Errorf("sign calls %q, want %q", got, want)
	}
	opts.noSign = true
	if _, _, err := buildInstallers(dir, t.TempDir(), cfg, app, "windows", opts, io.Discard); err != nil {
		t.Fatal(err)
	}
	if again, err := os.ReadFile(log); err != nil || !bytes.Equal(b, again) {
		t.Error("--no-sign ran a signing command")
	}
}
