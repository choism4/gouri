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

func winPath(rel string) string { return strings.ReplaceAll(rel, "/", `\`) }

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
