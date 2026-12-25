package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// windowsPayload returns every file the Windows build wrote (executable, DLLs, resources,
// sidecars) with its path relative to the install directory.
func windowsPayload(app builtApp) ([]installEntry, error) {
	var out []installEntry
	for _, kind := range []string{claimKindBinary, claimKindLibrary, claimKindResource, claimKindSidecar} {
		files, err := app.filesOfKind(kind)
		if err != nil {
			return nil, err
		}
		out = append(out, files...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out, nil
}

// stagePayload copies the payload into dir under neutral names (0001.bin, ...), so source
// paths reach makensis and candle verbatim: NSIS does not unescape "$$" in File sources and
// WiX would expand "$(...)" in Source attributes. The installed names come from rel.
func stagePayload(payload []installEntry, dir string) ([]installEntry, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	out := make([]installEntry, len(payload))
	for i, f := range payload {
		dst := filepath.Join(dir, fmt.Sprintf("%04d.bin", i+1))
		if err := os.Link(f.src, dst); err != nil {
			if err := copyRegularFile(f.src, dst); err != nil {
				return nil, fmt.Errorf("stage %s: %w", f.rel, err)
			}
		}
		out[i] = installEntry{src: dst, rel: f.rel, exec: f.exec}
	}
	return out, nil
}

// nsisString quotes s for an NSIS script: "$" starts a variable and "\"" ends the string.
func nsisString(s string) string {
	return `"` + nsisEscape(s) + `"`
}

func nsisEscape(s string) string {
	// A raw line break would end the NSIS command and start a new one from the rest of
	// the value; NSIS spells line breaks and tabs inside strings as $\r, $\n and $\t.
	return strings.NewReplacer("$", "$$", `"`, `$\"`, "\r", `$\r`, "\n", `$\n`, "\t", `$\t`).Replace(s)
}

// nsisInstPath is the quoted NSIS path $INSTDIR\<rel>.
func nsisInstPath(rel string) string {
	return `"$INSTDIR\` + nsisEscape(winPath(rel)) + `"`
}

func winPath(rel string) string { return strings.ReplaceAll(rel, "/", `\`) }

// renderNSIS renders the installer script. It follows tauri-bundler's template: the
// currentUser install mode (the default) installs in $LOCALAPPDATA\<productName> with the
// uninstall entry and install-dir key in HKCU; perMachine installs in Program Files with
// them in HKLM and asks for elevation. Both add a Start menu shortcut, check for the WebView2
// runtime, and accept the /P (passive), /R (relaunch), /ARGS and /UPDATE switches
// tauri-plugin-updater passes.
func renderNSIS(cfg core.Config, app builtApp, payload []installEntry, outFile, iconPath, arch string) (string, error) {
	mode, err := nsisInstallMode(cfg)
	if err != nil {
		return "", err
	}
	perMachine := mode == core.NSISInstallPerMachine
	q := winVersionQuad(cfg.Version)
	manufacturer := installerManufacturer(cfg)
	exe := app.binaryName
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }

	w("Unicode true")
	w("ManifestDPIAware true")
	w("SetCompressor /SOLID lzma")
	w(`!include "MUI2.nsh"`)
	w(`!include "FileFunc.nsh"`)
	w(`!include "LogicLib.nsh"`)
	w(`!define PRODUCTNAME %s`, nsisString(cfg.ProductName))
	w(`!define MANUPRODUCTKEY %s`, nsisString(`Software\`+manufacturer+`\`+cfg.ProductName))
	w(`!define UNINSTKEY %s`, nsisString(`Software\Microsoft\Windows\CurrentVersion\Uninstall\`+cfg.ProductName))
	w(`!define MAINEXE %s`, nsisString(exe))
	w(`Name "${PRODUCTNAME}"`)
	w(`OutFile %s`, nsisString(outFile))
	// makensis builds a 32-bit installer, so HKLM\Software is redirected to WOW6432Node
	// unless it switches to the 64-bit view the way tauri-bundler's SetContext does.
	regView64 := arch == "x64" || arch == "arm64"
	defaultDir := `$LOCALAPPDATA\${PRODUCTNAME}`
	if perMachine {
		defaultDir = `$PROGRAMFILES64\${PRODUCTNAME}`
		if arch == "x86" {
			defaultDir = `$PROGRAMFILES\${PRODUCTNAME}`
		}
		w(`InstallDir "%s"`, defaultDir)
		if !regView64 {
			w(`InstallDirRegKey HKLM "${MANUPRODUCTKEY}" ""`)
		}
		w("RequestExecutionLevel admin")
	} else {
		w(`InstallDir "$LOCALAPPDATA\${PRODUCTNAME}"`)
		w(`InstallDirRegKey HKCU "${MANUPRODUCTKEY}" ""`)
		w("RequestExecutionLevel user")
	}
	w(`VIProductVersion "%d.%d.%d.%d"`, q[0], q[1], q[2], q[3])
	w(`VIAddVersionKey "ProductName" %s`, nsisString(cfg.ProductName))
	w(`VIAddVersionKey "FileDescription" %s`, nsisString(cfg.ProductName))
	w(`VIAddVersionKey "FileVersion" %s`, nsisString(cfg.Version))
	w(`VIAddVersionKey "ProductVersion" %s`, nsisString(cfg.Version))
	w(`VIAddVersionKey "CompanyName" %s`, nsisString(manufacturer))
	if cfg.Bundle.Copyright != "" {
		w(`VIAddVersionKey "LegalCopyright" %s`, nsisString(cfg.Bundle.Copyright))
	}
	if iconPath != "" {
		w(`!define MUI_ICON %s`, nsisString(iconPath))
		w(`!define MUI_UNICON %s`, nsisString(iconPath))
	}
	w("Var PassiveMode")
	w("Var UpdateMode")
	w(`!define MUI_PAGE_CUSTOMFUNCTION_PRE SkipIfPassive`)
	w("!insertmacro MUI_PAGE_DIRECTORY")
	w("!insertmacro MUI_PAGE_INSTFILES")
	w(`!define MUI_PAGE_CUSTOMFUNCTION_PRE SkipIfPassive`)
	w(`!define MUI_FINISHPAGE_RUN "$INSTDIR\${MAINEXE}"`)
	w("!insertmacro MUI_PAGE_FINISH")
	w("!insertmacro MUI_UNPAGE_CONFIRM")
	w("!insertmacro MUI_UNPAGE_INSTFILES")
	w(`!insertmacro MUI_LANGUAGE "English"`)
	w("")
	shellContext := "current"
	if perMachine {
		shellContext = "all"
	}
	w("Function .onInit")
	w("  SetShellVarContext %s", shellContext)
	if regView64 {
		w("  SetRegView 64")
	}
	if perMachine && regView64 {
		// InstallDirRegKey is read before .onInit, in the 32-bit view; read the previous
		// install dir from the 64-bit view instead, unless /D= chose one.
		w(`  ${If} $INSTDIR == "%s"`, defaultDir)
		w(`    ReadRegStr $R9 HKLM "${MANUPRODUCTKEY}" ""`)
		w(`    ${If} $R9 != ""`)
		w(`      StrCpy $INSTDIR $R9`)
		w("    ${EndIf}")
		w("  ${EndIf}")
	}
	w("  ${GetParameters} $R0")
	w("  ClearErrors")
	w(`  ${GetOptions} $R0 "/P" $R1`)
	w("  ${IfNot} ${Errors}")
	w("    StrCpy $PassiveMode 1")
	w("  ${EndIf}")
	w("  ClearErrors")
	w(`  ${GetOptions} $R0 "/UPDATE" $R1`)
	w("  ${IfNot} ${Errors}")
	w("    StrCpy $UpdateMode 1")
	w("  ${EndIf}")
	w("FunctionEnd")
	w("")
	w("Function un.onInit")
	w("  SetShellVarContext %s", shellContext)
	if regView64 {
		w("  SetRegView 64")
	}
	w("FunctionEnd")
	w("")
	w("Function SkipIfPassive")
	w("  ${If} $PassiveMode = 1")
	w("    Abort")
	w("  ${EndIf}")
	w("FunctionEnd")
	w("")
	// WebView2: tauri-bundler's default downloadBootstrapper mode.
	w(`Section "WebView2"`)
	w(`  ReadRegStr $R0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"`)
	w(`  ${If} $R0 == ""`)
	w(`    ReadRegStr $R0 HKLM "SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"`)
	w("  ${EndIf}")
	w(`  ${If} $R0 == ""`)
	w(`    ReadRegStr $R0 HKCU "SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"`)
	w("  ${EndIf}")
	w(`  ${If} $R0 == ""`)
	w(`    DetailPrint "Downloading the WebView2 runtime bootstrapper"`)
	w(`    nsExec::ExecToLog 'powershell -NoProfile -ExecutionPolicy Bypass -Command "Invoke-WebRequest -UseBasicParsing -Uri https://go.microsoft.com/fwlink/p/?LinkId=2124703 -OutFile $\"$TEMP\MicrosoftEdgeWebview2Setup.exe$\""'`)
	w("    Pop $R1")
	w(`    ${If} $R1 != 0`)
	w(`      MessageBox MB_OK|MB_ICONSTOP "Could not download the WebView2 runtime." /SD IDOK`)
	w("      Quit")
	w("    ${EndIf}")
	w(`    ExecWait '"$TEMP\MicrosoftEdgeWebview2Setup.exe" /silent /install' $R1`)
	w(`    Delete "$TEMP\MicrosoftEdgeWebview2Setup.exe"`)
	w(`    ${If} $R1 != 0`)
	w(`      MessageBox MB_OK|MB_ICONSTOP "Could not install the WebView2 runtime." /SD IDOK`)
	w("      Quit")
	w("    ${EndIf}")
	w("  ${EndIf}")
	w("SectionEnd")
	w("")
	w(`Section "Install"`)
	dirs := map[string]bool{}
	cur := "\x00"
	for _, f := range payload {
		d := path.Dir(f.rel)
		if d != cur {
			if d == "." {
				w(`  SetOutPath "$INSTDIR"`)
			} else {
				w(`  SetOutPath %s`, nsisInstPath(d))
				for p := d; p != "."; p = path.Dir(p) {
					dirs[p] = true
				}
			}
			cur = d
		}
		w(`  File %s %s`, nsisString("/oname="+path.Base(f.rel)), nsisString(f.src))
	}
	w(`  SetOutPath "$INSTDIR"`)
	w(`  WriteUninstaller "$INSTDIR\uninstall.exe"`)
	w(`  WriteRegStr SHCTX "${MANUPRODUCTKEY}" "" "$INSTDIR"`)
	w(`  WriteRegStr SHCTX "${UNINSTKEY}" "DisplayName" "${PRODUCTNAME}"`)
	w(`  WriteRegStr SHCTX "${UNINSTKEY}" "DisplayIcon" "$\"$INSTDIR\${MAINEXE}$\""`)
	w(`  WriteRegStr SHCTX "${UNINSTKEY}" "DisplayVersion" %s`, nsisString(cfg.Version))
	w(`  WriteRegStr SHCTX "${UNINSTKEY}" "Publisher" %s`, nsisString(manufacturer))
	w(`  WriteRegStr SHCTX "${UNINSTKEY}" "InstallLocation" "$\"$INSTDIR$\""`)
	w(`  WriteRegStr SHCTX "${UNINSTKEY}" "UninstallString" "$\"$INSTDIR\uninstall.exe$\""`)
	w(`  WriteRegStr SHCTX "${UNINSTKEY}" "QuietUninstallString" "$\"$INSTDIR\uninstall.exe$\" /S"`)
	w(`  WriteRegStr SHCTX "${UNINSTKEY}" "MainBinaryName" "${MAINEXE}"`)
	w(`  WriteRegDWORD SHCTX "${UNINSTKEY}" "NoModify" 1`)
	w(`  WriteRegDWORD SHCTX "${UNINSTKEY}" "NoRepair" 1`)
	if h := strings.TrimSpace(cfg.Bundle.Homepage); h != "" {
		for _, k := range []string{"URLInfoAbout", "URLUpdateInfo", "HelpLink"} {
			w(`  WriteRegStr SHCTX "${UNINSTKEY}" "%s" %s`, k, nsisString(h))
		}
	}
	w(`  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2`)
	w(`  IntFmt $0 "0x%%08X" $0`)
	w(`  WriteRegDWORD SHCTX "${UNINSTKEY}" "EstimatedSize" "$0"`)
	w("  ${If} $UpdateMode <> 1")
	w(`    CreateShortcut "$SMPROGRAMS\${PRODUCTNAME}.lnk" "$INSTDIR\${MAINEXE}"`)
	w("  ${EndIf}")
	// Silent and passive installs started by the updater relaunch the app with /R.
	w("  ${GetParameters} $R0")
	w("  ClearErrors")
	w(`  ${GetOptions} $R0 "/R" $R1`)
	w("  ${IfNot} ${Errors}")
	w(`    ${GetOptions} $R0 "/ARGS" $R2`)
	w(`    Exec '"$INSTDIR\${MAINEXE}" $R2'`)
	w("  ${EndIf}")
	w("SectionEnd")
	w("")
	w(`Section "Uninstall"`)
	for _, f := range payload {
		w(`  Delete %s`, nsisInstPath(f.rel))
	}
	var dirList []string
	for d := range dirs {
		dirList = append(dirList, d)
	}
	sort.Slice(dirList, func(i, j int) bool { return len(dirList[i]) > len(dirList[j]) })
	for _, d := range dirList {
		w(`  RMDir %s`, nsisInstPath(d))
	}
	w(`  Delete "$INSTDIR\uninstall.exe"`)
	w(`  Delete "$SMPROGRAMS\${PRODUCTNAME}.lnk"`)
	w(`  DeleteRegKey SHCTX "${UNINSTKEY}"`)
	w(`  DeleteRegKey SHCTX "${MANUPRODUCTKEY}"`)
	// Last, so a silent uninstall (which returns before it finishes) is complete once the
	// install directory is gone.
	w(`  RMDir "$INSTDIR"`)
	w("SectionEnd")
	return b.String(), nil
}

// findWindowsTool looks for an installer toolchain executable on PATH and then in dirs.
func findWindowsTool(name string, dirs ...string) (string, error) {
	for _, n := range []string{name, name + ".exe"} {
		if p, err := exec.LookPath(n); err == nil {
			return p, nil
		}
	}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		p := filepath.Join(d, name+".exe")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", os.ErrNotExist
}

// buildNSIS writes <productName>_<version>_<arch>-setup.exe into outDir with makensis.
func buildNSIS(appDir, outDir string, cfg core.Config, app builtApp, goarch string) (string, error) {
	arch, err := windowsInstallerArch(goarch)
	if err != nil {
		return "", err
	}
	makensis, err := findWindowsTool("makensis",
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "NSIS"), filepath.Join(os.Getenv("ProgramFiles"), "NSIS"))
	if err != nil {
		return "", errors.New("building the NSIS installer needs makensis (NSIS 3) on PATH or in Program Files\\NSIS")
	}
	payload, err := windowsPayload(app)
	if err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(outDir, ".gouri-nsis-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	if payload, err = stagePayload(payload, filepath.Join(work, "payload")); err != nil {
		return "", err
	}
	icon, err := writeInstallerIcon(appDir, cfg, work)
	if err != nil {
		return "", err
	}
	outFile := filepath.Join(outDir, fmt.Sprintf("%s_%s_%s-setup.exe", cfg.ProductName, cfg.Version, arch))
	nsi, err := renderNSIS(cfg, app, payload, outFile, icon, arch)
	if err != nil {
		return "", err
	}
	script := filepath.Join(work, "installer.nsi")
	if err := os.WriteFile(script, []byte(nsi), 0o644); err != nil {
		return "", err
	}
	if out, err := exec.Command(makensis, "-V2", "-INPUTCHARSET", "UTF8", script).CombinedOutput(); err != nil {
		return "", fmt.Errorf("makensis: %v\n%s", err, out)
	}
	return outFile, nil
}

// msiVersion is tauri-bundler's convert_version: X.Y.Z, plus a numeric pre-release or build
// metadata as the fourth field. MSI limits the fields to 255.255.65535.65535.
func msiVersion(v string) (string, error) {
	core, build, _ := strings.Cut(v, "+")
	core, pre, _ := strings.Cut(core, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return "", fmt.Errorf("version %q is not semver", v)
	}
	limits := []int{255, 255, 65535}
	for i, p := range parts {
		var n int
		if _, err := fmt.Sscanf(p, "%d", &n); err != nil || fmt.Sprint(n) != p || n > limits[i] {
			return "", fmt.Errorf("version %q: MSI versions need major and minor at most 255 and patch at most 65535", v)
		}
	}
	extra := build
	if extra == "" {
		extra = pre
	}
	if extra == "" {
		return core, nil
	}
	var n int
	if _, err := fmt.Sscanf(extra, "%d", &n); err != nil || fmt.Sprint(n) != extra || n > 65535 {
		return "", fmt.Errorf("version %q: the pre-release or build metadata must be numeric and at most 65535 for the msi target", v)
	}
	return fmt.Sprintf("%s.%d", core, n), nil
}

// wixAttr escapes an XML attribute value.
func wixAttr(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return strings.ReplaceAll(b.String(), `"`, "&quot;")
}

// renderWXS renders a WiX v3 source like tauri-bundler's main.wxs: a per-machine install in
// Program Files\<productName>, MajorUpgrade with bundle.windows.wix.upgradeCode or the
// UpgradeCode tauri-bundler derives, one component per file, and a Start menu shortcut.
func renderWXS(cfg core.Config, app builtApp, payload []installEntry, version, arch, iconPath string) (string, error) {
	manufacturer := installerManufacturer(cfg)
	upgradeCode, err := wixUpgradeCode(cfg)
	if err != nil {
		return "", err
	}
	pf := "ProgramFiles64Folder"
	if arch == "x86" {
		pf = "ProgramFilesFolder"
	}
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	w(`<?xml version="1.0" encoding="utf-8"?>`)
	w(`<Wix xmlns="http://schemas.microsoft.com/wix/2006/wi">`)
	w(`  <Product Id="*" Name="%s" UpgradeCode="%s" Language="1033" Codepage="1252" Version="%s" Manufacturer="%s">`,
		wixAttr(cfg.ProductName), upgradeCode, version, wixAttr(manufacturer))
	w(`    <Package Id="*" Keywords="Installer" InstallerVersion="450" Languages="1033" Compressed="yes" InstallScope="perMachine" SummaryCodepage="1252"/>`)
	w(`    <MajorUpgrade Schedule="afterInstallInitialize" AllowDowngrades="yes"/>`)
	w(`    <Media Id="1" Cabinet="app.cab" EmbedCab="yes"/>`)
	if iconPath != "" {
		w(`    <Icon Id="ProductIcon" SourceFile="%s"/>`, wixAttr(iconPath))
		w(`    <Property Id="ARPPRODUCTICON" Value="ProductIcon"/>`)
	}
	if h := strings.TrimSpace(cfg.Bundle.Homepage); h != "" {
		w(`    <Property Id="ARPURLINFOABOUT" Value="%s"/>`, wixAttr(h))
	}
	w(`    <Property Id="ARPNOREPAIR" Value="yes" Secure="yes"/>`)
	w(`    <Property Id="ARPNOMODIFY" Value="yes" Secure="yes"/>`)

	// Directory tree from the payload.
	type dirNode struct {
		name     string
		children map[string]*dirNode
		files    []int
	}
	root := &dirNode{children: map[string]*dirNode{}}
	for i, f := range payload {
		n := root
		if d := path.Dir(f.rel); d != "." {
			for _, part := range strings.Split(d, "/") {
				c, ok := n.children[part]
				if !ok {
					c = &dirNode{name: part, children: map[string]*dirNode{}}
					n.children[part] = c
				}
				n = c
			}
		}
		n.files = append(n.files, i)
	}
	var components []string
	dirSeq := 0
	var emit func(n *dirNode, indent string)
	emit = func(n *dirNode, indent string) {
		for _, i := range n.files {
			cid := fmt.Sprintf("cmp%d", i)
			components = append(components, cid)
			w(`%s<Component Id="%s" Guid="*">`, indent, cid)
			w(`%s  <File Id="fil%d" Name="%s" Source="%s" KeyPath="yes" Checksum="yes"/>`, indent, i, wixAttr(path.Base(payload[i].rel)), wixAttr(payload[i].src))
			w(`%s</Component>`, indent)
		}
		names := make([]string, 0, len(n.children))
		for k := range n.children {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			dirSeq++
			did := fmt.Sprintf("dir%d", dirSeq)
			w(`%s<Directory Id="%s" Name="%s">`, indent, did, wixAttr(k))
			emit(n.children[k], indent+"  ")
			w(`%s</Directory>`, indent)
		}
	}
	w(`    <Directory Id="TARGETDIR" Name="SourceDir">`)
	w(`      <Directory Id="%s">`, pf)
	w(`        <Directory Id="INSTALLDIR" Name="%s">`, wixAttr(cfg.ProductName))
	emit(root, "          ")
	w(`        </Directory>`)
	w(`      </Directory>`)
	w(`      <Directory Id="ProgramMenuFolder"/>`)
	w(`    </Directory>`)
	w(`    <DirectoryRef Id="ProgramMenuFolder">`)
	w(`      <Component Id="ApplicationShortcut" Guid="%s">`, uuidV5(uuidNamespaceDNS, cfg.ProductName+".exe.app.shortcut"))
	w(`        <Shortcut Id="ApplicationStartMenuShortcut" Name="%s" Target="[INSTALLDIR]%s" WorkingDirectory="INSTALLDIR"/>`, wixAttr(cfg.ProductName), wixAttr(app.binaryName))
	w(`        <RegistryValue Root="HKCU" Key="Software\%s\%s" Name="ShortcutInstalled" Type="integer" Value="1" KeyPath="yes"/>`, wixAttr(manufacturer), wixAttr(cfg.ProductName))
	w(`      </Component>`)
	w(`    </DirectoryRef>`)
	w(`    <Feature Id="MainProgram" Title="%s" Level="1" Absent="disallow">`, wixAttr(cfg.ProductName))
	for _, c := range components {
		w(`      <ComponentRef Id="%s"/>`, c)
	}
	w(`      <ComponentRef Id="ApplicationShortcut"/>`)
	w(`    </Feature>`)

	// The updater leaves the restart and the original arguments to msiexec.
	for i, f := range payload {
		if f.rel == app.binaryName {
			w(`    <Property Id="AUTOLAUNCHAPP" Secure="yes"/>`)
			w(`    <Property Id="LAUNCHAPPARGS" Secure="yes"/>`)
			w(`    <CustomAction Id="LaunchApp" FileKey="fil%d" ExeCommand="[LAUNCHAPPARGS]" Execute="immediate" Impersonate="yes" Return="asyncNoWait"/>`, i)
			w(`    <InstallExecuteSequence>`)
			w(`      <Custom Action="LaunchApp" After="InstallFinalize">AUTOLAUNCHAPP = "True" AND NOT REMOVE</Custom>`)
			w(`    </InstallExecuteSequence>`)
			break
		}
	}
	w(`  </Product>`)
	w(`</Wix>`)
	return b.String(), nil
}

// buildMSI writes <productName>_<version>_<arch>_en-US.msi into outDir with WiX v3
// (candle and light), the toolset tauri-bundler uses.
func buildMSI(appDir, outDir string, cfg core.Config, app builtApp, goarch string) (string, error) {
	arch, err := windowsInstallerArch(goarch)
	if err != nil {
		return "", err
	}
	version, err := msiVersion(cfg.Version)
	if err != nil {
		return "", err
	}
	var wixDirs []string
	if wix := os.Getenv("WIX"); wix != "" {
		wixDirs = append(wixDirs, filepath.Join(wix, "bin"))
	}
	wixDirs = append(wixDirs, filepath.Join(os.Getenv("ProgramFiles(x86)"), "WiX Toolset v3.14", "bin"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "WiX Toolset v3.11", "bin"))
	candle, err := findWindowsTool("candle", wixDirs...)
	if err != nil {
		return "", errors.New("building the MSI installer needs WiX Toolset v3 (candle and light) on PATH or under %WIX%")
	}
	light, err := findWindowsTool("light", filepath.Dir(candle))
	if err != nil {
		return "", errors.New("building the MSI installer needs WiX Toolset v3 light next to candle")
	}
	payload, err := windowsPayload(app)
	if err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(outDir, ".gouri-msi-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	if payload, err = stagePayload(payload, filepath.Join(work, "payload")); err != nil {
		return "", err
	}
	icon, err := writeInstallerIcon(appDir, cfg, work)
	if err != nil {
		return "", err
	}
	wxs := filepath.Join(work, "main.wxs")
	src, err := renderWXS(cfg, app, payload, version, arch, icon)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(wxs, []byte(src), 0o644); err != nil {
		return "", err
	}
	wixobj := filepath.Join(work, "main.wixobj")
	if out, err := exec.Command(candle, "-nologo", "-arch", arch, "-out", wixobj, wxs).CombinedOutput(); err != nil {
		return "", fmt.Errorf("candle: %v\n%s", err, out)
	}
	outFile := filepath.Join(outDir, fmt.Sprintf("%s_%s_%s_en-US.msi", cfg.ProductName, cfg.Version, arch))
	if out, err := exec.Command(light, "-nologo", "-sval", "-out", outFile, wixobj).CombinedOutput(); err != nil {
		return "", fmt.Errorf("light: %v\n%s", err, out)
	}
	return outFile, nil
}
