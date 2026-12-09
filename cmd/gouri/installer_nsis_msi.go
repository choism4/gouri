package main

import (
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
