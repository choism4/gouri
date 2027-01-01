package main

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestRenderMSITemplate(t *testing.T) {
	appDir, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	writeTestFile(t, filepath.Join(appDir, "LICENSE"), "Terms {1} \\ ü\nLine 2")
	writeTestFile(t, filepath.Join(appDir, "ko.wxl"), `<WixLocalization Culture="ko-kr" xmlns="http://schemas.microsoft.com/wix/2006/localization"><String Id="LaunchApp">실행</String></WixLocalization>`)
	cfg := installerTestConfig()
	cfg.ProductName = `Demo & "Co"`
	cfg.Version = "1.2.3+7"
	cfg.Bundle.LicenseFile = "LICENSE"
	var lang core.WixLanguage
	if err := json.Unmarshal([]byte(`{"ko-KR":{"localePath":"ko.wxl"},"en-US":{}}`), &lang); err != nil {
		t.Fatal(err)
	}
	cfg.Bundle.Windows = &core.WindowsBundleConfig{
		AllowDowngrades:        new(bool),
		MinimumWebview2Version: "110.0.1531.0",
		Wix: &core.WixConfig{
			UpgradeCode: "{2F5C1A9E-0B1D-4C7E-9F3A-6D8E2B4C1A70}", Language: lang,
			ComponentRefs: []string{"Extra"}, FeatureRefs: []string{"MoreFeature"}, EnableElevatedUpdateTask: true,
		},
	}
	cfg.Plugins = &core.PluginsConfig{Other: map[string]json.RawMessage{"deep-link": json.RawMessage(`{"desktop":{"schemes":["demo"]}}`)}}
	opts, err := resolveMSIOptions(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if opts.version != "1.2.3.7" || len(opts.languages) != 2 || opts.languages[0].Language != "en-US" || opts.languages[1].LocalePath != "ko.wxl" {
		t.Fatalf("options = %+v", opts)
	}
	work := t.TempDir()
	tpl, d, err := msiTemplateData(appDir, work, cfg, app, "x64", opts)
	if err != nil {
		t.Fatal(err)
	}
	src, err := renderMSITemplate(tpl, d, work, opts)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Product struct {
			Name        string `xml:"Name,attr"`
			UpgradeCode string `xml:"UpgradeCode,attr"`
			Version     string `xml:"Version,attr"`
			Language    string `xml:"Language,attr"`
		} `xml:"Product"`
	}
	if err := xml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatalf("WiX source is not XML: %v\n%s", err, src)
	}
	if doc.Product.Name != cfg.ProductName || doc.Product.Version != "1.2.3.7" || doc.Product.Language != "!(loc.TauriLanguage)" ||
		doc.Product.UpgradeCode != "2f5c1a9e-0b1d-4c7e-9f3a-6d8e2b4c1a70" {
		t.Fatalf("product = %+v", doc.Product)
	}
	for _, want := range []string{
		`DowngradeErrorMessage="!(loc.DowngradeErrorMessage)"`,
		`<WixVariable Id="WixUILicenseRtf" Value="` + filepath.Join(work, "LICENSE.rtf") + `" />`,
		`<Property Id="ARPURLINFOABOUT" Value="https://example.com/demo"/>`,
		`<RegistryKey Root="HKLM" Key="Software\Classes\demo">`,
		`Name="a$b.txt"`,
		`<Directory Id="I`,
		`<ComponentRef Id="Extra"/>`,
		`<FeatureRef Id="MoreFeature"/>`,
		`<Property Id="MINIMUM_WEBVIEW2_VERSION" Value="110.0.1531.0" />`,
		`-ArgumentList (&apos;/silent&apos;, &apos;/install&apos;)`,
		`<File Id="UpdateTask" Source="update.xml"`,
		`<File Id="Path" Source="` + filepath.Join(work, "main", "Demo App.exe") + `"`,
		`<File Id="Bin_helper.exe" Source="` + filepath.Join(work, "bin", "helper.exe") + `"`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("main.wxs lacks %q", want)
		}
	}
	// Every resource and library has a component, referenced from the feature.
	if n, refs := strings.Count(src, `<File Id="PathFile_`), len(d.data["resource_file_ids"].([]string)); n != 2 || refs != 2 {
		t.Errorf("%d resource File elements, %d ids; want 2 (the data file and lib\\x.dll)", n, refs)
	}
	for _, f := range []string{"update.xml", "install-task.ps1", "uninstall-task.ps1", "LICENSE.rtf", "icon.ico"} {
		if _, err := os.Stat(filepath.Join(work, f)); err != nil {
			t.Errorf("work dir lacks %s", f)
		}
	}
	task, _ := os.ReadFile(filepath.Join(work, "update.xml"))
	if !strings.Contains(string(task), `\Update Demo &amp; &quot;Co&quot; - Skip UAC`) || !strings.Contains(string(task), "/passive /promptrestart") {
		t.Errorf("update.xml:\n%s", task)
	}
	rtf, _ := os.ReadFile(filepath.Join(work, "LICENSE.rtf"))
	if !strings.Contains(string(rtf), `Terms \{1\} \\ \u252?\par Line 2`) {
		t.Errorf("LICENSE.rtf:\n%s", rtf)
	}

	table, err := wixLanguageTable()
	if err != nil {
		t.Fatal(err)
	}
	ko, err := wixLocale(appDir, opts.languages[1], table["ko-KR"], cfg.ProductName)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ko, `<String Id="TauriLanguage">1042</String>`) || !strings.Contains(ko, `<String Id="TauriCodepage">949</String>`) ||
		strings.Count(ko, `Id="LaunchApp"`) != 1 || !strings.Contains(ko, "실행") || !strings.Contains(ko, "A newer version of Demo &amp; &quot;Co&quot;") {
		t.Errorf("ko-KR locale:\n%s", ko)
	}
	en, err := wixLocale(appDir, opts.languages[0], table["en-US"], "Demo")
	if err != nil || !strings.Contains(en, `Culture="en-us"`) || !strings.Contains(en, `<String Id="LaunchApp">Launch Demo</String>`) {
		t.Errorf("en-US locale: %v\n%s", err, en)
	}
	// light keeps ICE validation: no -sval or -sice.
	args := strings.Join(msiLightArgs([]string{"WixUIExtension.dll"}, "ko-KR", "out.msi", []string{"main.wixobj"}), " ")
	if args != "-nologo -ext WixUIExtension.dll -o out.msi -cultures:ko-kr;en-US -loc locale.wxl main.wixobj" {
		t.Errorf("light args = %s", args)
	}

	for name, mutate := range map[string]func(w *core.WixConfig){
		"unknown language": func(w *core.WixConfig) { w.Language = core.NewWixLanguage(core.WixLanguageEntry{Language: "xx-XX"}) },
		"bad version":      func(w *core.WixConfig) { w.Version = "1.2.70000" },
		"bad upgradeCode":  func(w *core.WixConfig) { w.UpgradeCode = "nope" },
	} {
		c := cfg
		w := *cfg.Bundle.Windows
		x := *w.Wix
		mutate(&x)
		w.Wix = &x
		c.Bundle.Windows = &w
		if _, err := resolveMSIOptions(c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestWixLanguageForms(t *testing.T) {
	for in, want := range map[string]string{
		`"de-DE"`:           "de-DE:",
		`["en-US","fr-FR"]`: "en-US:,fr-FR:",
		`{"ja-JP":{"localePath":"j.wxl"},"en-US":{}}`: "en-US:,ja-JP:j.wxl",
	} {
		var l core.WixLanguage
		if err := json.Unmarshal([]byte(in), &l); err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		var got []string
		for _, e := range l.Entries() {
			got = append(got, e.Language+":"+e.LocalePath)
		}
		if strings.Join(got, ",") != want {
			t.Errorf("%s: entries %v, want %s", in, got, want)
		}
		out, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		var back core.WixLanguage
		if err := json.Unmarshal(out, &back); err != nil || len(back.Entries()) != len(l.Entries()) {
			t.Errorf("%s: round trip %s: %v", in, out, err)
		}
	}
	var unset core.WixLanguage
	if e := unset.Entries(); len(e) != 1 || e[0].Language != "en-US" {
		t.Errorf("default language = %v", e)
	}
	for _, bad := range []string{`42`, `{"en-US":{"localePth":"x.wxl"}}`} {
		if err := json.Unmarshal([]byte(bad), &unset); err == nil {
			t.Errorf("%s was accepted as wix.language", bad)
		}
	}
}

func TestMSIVersion(t *testing.T) {
	for in, want := range map[string]string{"1.2.3": "1.2.3", "1.2.3-4": "1.2.3.4", "1.2.3+7": "1.2.3.7", "255.255.65535": "255.255.65535"} {
		if got, err := msiVersion(in); err != nil || got != want {
			t.Errorf("msiVersion(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"1.2.3-beta", "256.0.0", "1.2.3+70000", "1.2"} {
		if _, err := msiVersion(bad); err == nil {
			t.Errorf("msiVersion(%q) accepted", bad)
		}
	}
	for v, ok := range map[string]bool{"1.2.3": true, "1.2.3.4": true, "1.2": false, "256.0.0": false, "1.2.3.65536": false, "1.2.x": false} {
		if (validateWixVersion(v) == nil) != ok {
			t.Errorf("validateWixVersion(%q) ok = %v", v, !ok)
		}
	}
	if got := wixIdentifier("9-my app.exe"); got != "_9_myapp.exe" {
		t.Errorf("wixIdentifier = %q", got)
	}
}

// TestBuildMSIAllOptions builds MSIs with WiX v3 (light's ICE validation on) for two
// languages with a license, WixUI bitmaps, a fragment using a WiX extension, component and
// feature refs, the elevated update task and a deep link. It needs WiX (the Windows
// installer CI job has it); GOURI_REQUIRE_WIX=1 turns a missing toolset into a failure.
func TestBuildMSIAllOptions(t *testing.T) {
	if _, _, err := findWix(); err != nil {
		if os.Getenv("GOURI_REQUIRE_WIX") != "" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	appDir, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	writeTestFile(t, filepath.Join(appDir, "LICENSE.txt"), "Terms ü {x}")
	writeTestBMP(t, filepath.Join(appDir, "banner.bmp"), 493, 58)
	writeTestBMP(t, filepath.Join(appDir, "dialog.bmp"), 493, 312)
	writeTestFile(t, filepath.Join(appDir, "extra.wxs"), `<?xml version="1.0" encoding="utf-8"?>
<Wix xmlns="http://schemas.microsoft.com/wix/2006/wi" xmlns:util="http://schemas.microsoft.com/wix/UtilExtension">
  <Fragment>
    <DirectoryRef Id="INSTALLDIR">
      <Component Id="Extra" Guid="6E1A4F3C-2B7D-4E8A-9C1F-0D2E3B4A5C6D" Win64="yes">
        <RegistryValue Root="HKMU" Key="Software\GouriTest\Extra" Name="Installed" Type="integer" Value="1" KeyPath="yes"/>
        <util:RemoveFolderEx On="uninstall" Property="EXTRADIR"/>
      </Component>
    </DirectoryRef>
    <Property Id="EXTRADIR" Value="unused"/>
  </Fragment>
</Wix>
`)
	writeTestFile(t, filepath.Join(appDir, "ko.wxl"), `<?xml version="1.0" encoding="utf-8"?>
<WixLocalization Culture="ko-kr" xmlns="http://schemas.microsoft.com/wix/2006/localization"><String Id="LaunchApp">실행</String></WixLocalization>`)
	cfg := installerTestConfig()
	cfg.Version = "1.2.3+9"
	cfg.Bundle.FileAssociations = json.RawMessage(`[{"ext":[".note","nb"],"name":"Demo.Note","description":"Notes & comments"}]`)
	cfg.Bundle.LicenseFile = "LICENSE.txt"
	cfg.Plugins = &core.PluginsConfig{Other: map[string]json.RawMessage{"deep-link": json.RawMessage(`{"desktop":{"schemes":["demo-app"]}}`)}}
	var lang core.WixLanguage
	if err := json.Unmarshal([]byte(`{"en-US":{},"ko-KR":{"localePath":"ko.wxl"}}`), &lang); err != nil {
		t.Fatal(err)
	}
	cfg.Bundle.Windows = &core.WindowsBundleConfig{
		AllowDowngrades:        new(bool),
		MinimumWebview2Version: "110.0.1531.0",
		Wix: &core.WixConfig{
			Language: lang, BannerPath: "banner.bmp", DialogImagePath: "dialog.bmp",
			FragmentPaths: []string{"extra.wxs"}, ComponentRefs: []string{"Extra"}, EnableElevatedUpdateTask: true,
		},
	}
	out := t.TempDir()
	paths, err := buildMSI(appDir, out, cfg, app, "amd64", nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range paths {
		names = append(names, filepath.Base(p))
		if b, err := os.ReadFile(p); err != nil || len(b) < 8 || string(b[:8]) != "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1" {
			t.Errorf("%s is not an MSI (OLE compound file): %v", p, err)
		}
	}
	if strings.Join(names, ",") != "Demo App_1.2.3+9_x64_en-US.msi,Demo App_1.2.3+9_x64_ko-KR.msi" {
		t.Errorf("MSIs = %v", names)
	}
	if entries, _ := os.ReadDir(out); len(entries) != 2 {
		t.Errorf("output dir has %d entries, want the two MSIs (work dir removed)", len(entries))
	}
}

func TestMSIWithoutAppIconUsesTheExecutable(t *testing.T) {
	appDir, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	cfg := installerTestConfig()
	cfg.Bundle.Icon = nil
	if err := os.RemoveAll(filepath.Join(appDir, "icons")); err != nil {
		t.Fatal(err)
	}
	opts, err := resolveMSIOptions(cfg)
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	tpl, d, err := msiTemplateData(appDir, work, cfg, app, "x64", opts)
	if err != nil {
		t.Fatal(err)
	}
	src, err := renderMSITemplate(tpl, d, work, opts)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<Icon Id="ProductIcon" SourceFile="` + filepath.Join(work, "main", "Demo App.exe") + `"/>`; !strings.Contains(src, want) {
		t.Errorf("main.wxs lacks %q", want)
	}
}

func TestMSIConsumesUpdaterRelaunchProperties(t *testing.T) {
	appDir, app := newInstallerFixture(t, "z Demo.exe", "x.dll")
	cfg := installerTestConfig()
	opts, err := resolveMSIOptions(cfg)
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	tpl, d, err := msiTemplateData(appDir, work, cfg, app, "x64", opts)
	if err != nil {
		t.Fatal(err)
	}
	src, err := renderMSITemplate(tpl, d, work, opts)
	if err != nil {
		t.Fatal(err)
	}
	type action struct {
		ID          string `xml:"Id,attr"`
		File        string `xml:"FileKey,attr"`
		Args        string `xml:"ExeCommand,attr"`
		Return      string `xml:"Return,attr"`
		Impersonate string `xml:"Impersonate,attr"`
	}
	var doc struct {
		Actions []action `xml:"Product>CustomAction"`
		Step    struct {
			Action    string `xml:"Action,attr"`
			After     string `xml:"After,attr"`
			Condition string `xml:",chardata"`
		} `xml:"Product>InstallExecuteSequence>Custom"`
	}
	if err := xml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	s := doc.Step
	i := slices.IndexFunc(doc.Actions, func(a action) bool { return a.ID == s.Action })
	if i < 0 {
		t.Fatalf("no action for the launch step %+v", s)
	}
	a := doc.Actions[i]
	if !strings.Contains(src, `<File Id="`+a.File+`" Source="`+filepath.Join(work, "main", "z Demo.exe")+`"`) ||
		a.Args != "[LAUNCHAPPARGS]" || a.Return != "asyncNoWait" || a.Impersonate != "yes" {
		t.Errorf("MSI launch action = %+v", a)
	}
	if s.After != "InstallFinalize" || s.Condition != "AUTOLAUNCHAPP AND NOT Installed" {
		t.Errorf("MSI launch step = %+v", s)
	}
}

// tauri-bundler's get_merge_modules uses *.msm in project_out_directory,
// retaining periods and removing punctuation and spaces from the WiX ID.
func TestRenderMSITemplateMergeModules(t *testing.T) {
	dir, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	cfg := installerTestConfig()
	opts, err := resolveMSIOptions(cfg)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{"VC-14 x64.msm": "VC14x64.msm", "Extra & helpers_v2.msm": "Extrahelpers_v2.msm"}
	for name := range names {
		writeTestFile(t, filepath.Join(app.dir, name), "fixture")
	}
	writeTestFile(t, filepath.Join(app.dir, "nested/unused.msm"), "nested")
	writeTestFile(t, filepath.Join(app.dir, "old.msm.bak"), "unrelated")
	work := t.TempDir()
	tpl, d, err := msiTemplateData(dir, work, cfg, app, "x64", opts)
	if err != nil {
		t.Fatal(err)
	}
	src, err := renderMSITemplate(tpl, d, work, opts)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(src, "<Merge ") != len(names) || strings.Contains(src, "unused.msm") || strings.Contains(src, "old.msm") {
		t.Fatal("included unexpected modules")
	}
	for name, id := range names {
		for _, line := range []string{
			`<Merge Id="` + id + `" SourceFile="` + xmlText(filepath.Join(app.dir, name)) + `"`,
			`<MergeRef Id="` + id + `"`,
		} {
			if !strings.Contains(src, line) {
				t.Errorf("missing %s", line)
			}
		}
	}
}

// Build a real merge module and check its file appears in the resulting MSI.
// No installer or application is executed.
func TestBuildMSIAllOptionsMergeModule(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows Installer")
	}
	candle, light, err := findWix()
	if err != nil {
		t.Skip(err)
	}
	appDir, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	work := t.TempDir()
	writeTestFile(t, filepath.Join(work, "probe.txt"), "merge module payload")
	writeTestFile(t, filepath.Join(work, "probe.wxs"), `<?xml version="1.0" encoding="utf-8"?>
<Wix xmlns="http://schemas.microsoft.com/wix/2006/wi">
 <Module Id="ProbeModule" Language="1033" Version="1.0.0">
  <Package Id="D0E4B070-14AA-48D6-80EA-E46B68E5C591" Manufacturer="Example" InstallerVersion="200"/>
  <Directory Id="TARGETDIR" Name="SourceDir">
   <Directory Id="ProgramFiles64Folder">
    <Directory Id="ProbeFolder" Name="Probe">
     <Component Id="ProbeComponent" Guid="D0D9901E-B9F4-4E5B-8656-1EACE0F6A1E0" Win64="yes">
      <File Id="ProbeFile" Source="probe.txt" KeyPath="yes"/>
     </Component>
    </Directory>
   </Directory>
  </Directory>
 </Module>
</Wix>`)
	for _, cmd := range []*exec.Cmd{
		exec.Command(candle, "-arch", "x64", "probe.wxs"),
		exec.Command(light, "-out", filepath.Join(app.dir, "Probe-1.0.msm"), "probe.wixobj"),
	} {
		cmd.Dir = work
		cmd.Env = wixEnv()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", cmd.Path, err, out)
		}
	}
	packages, err := buildMSI(appDir, t.TempDir(), installerTestConfig(), app, "amd64", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) != 1 {
		t.Fatalf("unexpected packages %v", packages)
	}
	// Use the Windows Installer COM API, as in scripts/installers_smoke.sh.
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `
$ErrorActionPreference = 'Stop'
function Invoke-InstallerMember($obj, $member, $argsList) {
  $obj.GetType().InvokeMember($member, 'InvokeMethod', $null, $obj, $argsList)
}
$i = New-Object -ComObject WindowsInstaller.Installer
$db = Invoke-InstallerMember $i 'OpenDatabase' @($env:GOURI_TEST_MSI, 0)
$v = Invoke-InstallerMember $db 'OpenView' @("SELECT FileName FROM File WHERE FileName='probe.txt'")
Invoke-InstallerMember $v 'Execute' $null | Out-Null
$r = Invoke-InstallerMember $v 'Fetch' $null
if ($null -eq $r) { throw 'Missing merge module payload' }
`)
	cmd.Env = append(os.Environ(), "GOURI_TEST_MSI="+packages[0])
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("read MSI: %v\n%s", err, out)
	}
}
