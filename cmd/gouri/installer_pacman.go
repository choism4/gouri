package main

import (
	"crypto/sha512"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/choism4/gouri/internal/port/heck"
	"github.com/choism4/gouri/pkg/core"
)

// tauri-bundler 2.11's pacman target produces inputs to makepkg. None
// of the supplied packaging scripts or source URLs run during the build.
type pacmanPackage struct {
	name, version, pkgver, release, epoch                       string
	description, maintainer, arch, url, license                 string
	install, changelog, archive                                 string
	depends, optdepends, provides, conflicts, replaces, sources []string
}

var (
	pacmanName      = regexp.MustCompile(`^[a-z0-9@_+][a-z0-9@._+-]*$`)
	pacmanRelease   = regexp.MustCompile(`^[1-9][0-9]*(\.[0-9]+)?$`)
	pacmanSourceVar = regexp.MustCompile(`\$(\{[^}]*\}|[A-Za-z0-9_]+)`)
)

func pacmanConfig(cfg core.Config) core.PacmanConfig {
	if cfg.Bundle.Linux != nil && cfg.Bundle.Linux.Pacman != nil {
		return *cfg.Bundle.Linux.Pacman
	}
	return core.PacmanConfig{}
}

func pacmanMetadata(cfg core.Config, goarch string) (pacmanPackage, error) {
	var p pacmanPackage
	switch goarch {
	case "amd64":
		p.arch = "x86_64"
	case "386":
		p.arch = "i686"
	case "arm64":
		p.arch = "aarch64"
	case "arm":
		// Go targets ARMv7 by default.
		p.arch = "armv7h"
		if v := os.Getenv("GOARM"); strings.HasPrefix(v, "5") || strings.HasSuffix(v, ",softfloat") {
			p.arch = "arm"
		}
	case "riscv64":
		p.arch = "riscv64"
	default:
		return p, fmt.Errorf("pacman is not supported for GOARCH=%s", goarch)
	}
	pc := pacmanConfig(cfg)
	p.archive = cfg.ProductName + "_" + cfg.Version + "_" + p.arch + ".tar.gz"
	if pc.Pkgname != nil {
		p.name = *pc.Pkgname
	} else {
		var b strings.Builder
		for _, c := range heck.ToKebabCase(cfg.ProductName) {
			if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("@._+-", c) {
				b.WriteRune(c)
			}
		}
		if name := strings.TrimRight(strings.TrimLeft(b.String(), "-."), "-"); name != "" {
			p.name = name + "-bin"
		}
	}
	if !pacmanName.MatchString(p.name) {
		return p, fmt.Errorf("invalid bundle.linux.pacman.pkgname %q: use lowercase ASCII letters, digits or @._+- and do not start with a dot or hyphen", p.name)
	}
	p.release = "1"
	if pc.Pkgrel != nil {
		p.release = *pc.Pkgrel
	}
	if !pacmanRelease.MatchString(p.release) {
		return p, fmt.Errorf("invalid bundle.linux.pacman.pkgrel %q: expected a positive release such as 1 or 2.1", p.release)
	}
	if pc.Epoch != nil {
		p.epoch = strconv.FormatUint(uint64(*pc.Epoch), 10)
	}
	p.version = cfg.Version
	p.pkgver = strings.Map(func(c rune) rune {
		if c == '-' || c == ':' || c == '/' || unicode.IsSpace(c) {
			return '_'
		}
		return c
	}, p.version)
	line := strings.NewReplacer("\n", " ", "\r", " ")
	p.description = line.Replace(strings.TrimSpace(cfg.Bundle.ShortDescription))
	p.maintainer = strings.Join(cfg.Build.CargoAuthors, ", ")
	if pc.Maintainer != nil {
		p.maintainer = *pc.Maintainer
	}
	p.maintainer = line.Replace(p.maintainer)
	p.license = cfg.Bundle.License
	if p.license == "" {
		p.license = "unknown"
	}
	p.url = cfg.Bundle.Homepage
	if pc.Install != "" {
		p.install = p.name + ".install"
	}
	if pc.Changelog != "" {
		p.changelog = p.name + ".changelog"
	}
	p.depends = slices.Clone(pc.Depends)
	switch linuxTrayLibrary(cfg, goarch) {
	case "libayatana-appindicator3":
		p.depends = append(p.depends, "libayatana-appindicator")
	case "libappindicator3":
		p.depends = append(p.depends, "libappindicator-gtk3")
	}
	p.depends = append(p.depends, "webkit2gtk-4.1", "gtk3")
	p.optdepends = pc.Optdepends
	p.provides = slices.Clone(pc.Provides)
	p.conflicts = slices.Clone(pc.Conflicts)
	p.replaces = pc.Replaces
	if name, bin := strings.CutSuffix(p.name, "-bin"); bin && name != "" {
		if !slices.Contains(p.provides, name) {
			p.provides = append(p.provides, name)
		}
		if !slices.Contains(p.conflicts, name) {
			p.conflicts = append(p.conflicts, name)
		}
	}
	p.sources = slices.Clone(pc.Source)
	if len(p.sources) == 0 {
		p.sources = []string{p.archive}
	} else if !strings.Contains(p.sources[0], "::") {
		p.sources[0] = p.archive + "::" + p.sources[0]
	}
	// .SRCINFO stores one field per line, even when its PKGBUILD
	// counterpart is a quoted shell value.
	for _, values := range [][]string{{p.url, p.license, p.version}, p.sources, p.depends, p.optdepends, p.provides, p.conflicts, p.replaces} {
		for _, v := range values {
			if strings.ContainsAny(v, "\x00\r\n") {
				return p, fmt.Errorf("invalid line break or NUL in pacman metadata %q", v)
			}
		}
	}
	for key, src := range pc.Files {
		if _, err := linuxFileTarget(key, "pacman"); err != nil {
			return p, err
		}
		if strings.TrimSpace(src) == "" {
			return p, fmt.Errorf("bundle.linux.pacman.files source for %q is empty", key)
		}
	}
	return p, nil
}

func (p pacmanPackage) expand(s string) string {
	return pacmanSourceVar.ReplaceAllStringFunc(s, func(token string) string {
		name := token[1:]
		if strings.HasPrefix(name, "{") {
			name = name[1 : len(name)-1]
		}
		switch name {
		case "_pkgver":
			return p.version
		case "pkgname":
			return p.name
		case "pkgver":
			return p.pkgver
		case "pkgrel":
			return p.release
		case "CARCH":
			return p.arch
		}
		return token
	})
}

func pacmanQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }

func pacmanArray(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = pacmanQuote(value)
	}
	return "(" + strings.Join(quoted, " ") + ")"
}

// Write both views of the same metadata. The first source is the archive
// built here. Tauri leaves additional sources for the maintainer to verify.
func (p pacmanPackage) render(digest string) (string, string) {
	var build, info strings.Builder
	field := func(name, value string) {
		if value != "" {
			fmt.Fprintf(&info, "\t%s = %s\n", name, value)
		}
	}
	fmt.Fprintf(&info, "pkgbase = %s\n", p.name)
	if p.maintainer != "" {
		fmt.Fprintf(&build, "# Maintainer: %s\n", p.maintainer)
	}
	fmt.Fprintf(&build, "pkgname=%s\n_pkgver=%s\npkgver=%s\npkgrel=%s\n", pacmanQuote(p.name), pacmanQuote(p.version), pacmanQuote(p.pkgver), pacmanQuote(p.release))
	if p.epoch != "" {
		fmt.Fprintf(&build, "epoch=%s\n", p.epoch)
	}
	fmt.Fprintf(&build, "pkgdesc=%s\narch=(%s)\nurl=%s\n", pacmanQuote(p.description), pacmanQuote(p.arch), pacmanQuote(p.url))
	field("pkgdesc", p.description)
	field("pkgver", p.pkgver)
	field("pkgrel", p.release)
	field("epoch", p.epoch)
	field("url", p.url)
	if p.install != "" {
		fmt.Fprintf(&build, "install=%s\n", pacmanQuote(p.install))
		field("install", p.install)
	}
	if p.changelog != "" {
		fmt.Fprintf(&build, "changelog=%s\n", pacmanQuote(p.changelog))
		field("changelog", p.changelog)
	}
	field("arch", p.arch)
	for _, list := range []struct {
		name  string
		items []string
	}{
		{"license", []string{p.license}}, {"depends", p.depends}, {"optdepends", p.optdepends},
		{"provides", p.provides}, {"conflicts", p.conflicts}, {"replaces", p.replaces},
	} {
		fmt.Fprintf(&build, "%s=%s\n", list.name, pacmanArray(list.items))
		for _, v := range list.items {
			field(list.name, v)
		}
	}
	build.WriteString("# the binaries are already built, makepkg must not strip them or split their debug symbols\noptions=('!strip' '!debug')\n")
	field("options", "!strip")
	field("options", "!debug")
	sources := make([]string, len(p.sources))
	sums := make([]string, len(p.sources))
	escape := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\x60", "\\\x60", "$(", "\\$(")
	for i, source := range p.sources {
		sources[i] = "\"" + escape.Replace(source) + "\""
		field("source_"+p.arch, p.expand(source))
		sums[i] = "SKIP"
	}
	sums[0] = digest
	for _, s := range sums {
		field("sha512sums_"+p.arch, s)
	}
	fmt.Fprintf(&build, "source_%s=(%s)\nsha512sums_%s=%s\n\n", p.arch, strings.Join(sources, " "), p.arch, pacmanArray(sums))
	build.WriteString("package() {\n  cp -a \"$srcdir/data/.\" \"$pkgdir/\"\n}\n")
	fmt.Fprintf(&info, "\npkgname = %s\n", p.name)
	return build.String(), info.String()
}

// buildPacman emits the source archive, PKGBUILD, .SRCINFO and any
// optional helper files together so makepkg can consume relative paths.
func buildPacman(appDir, outDir string, cfg core.Config, app builtApp, goarch string) ([]string, error) {
	p, err := pacmanMetadata(cfg, goarch)
	if err != nil {
		return nil, err
	}
	if !filepath.IsLocal(p.archive) || filepath.Base(p.archive) != p.archive {
		return nil, fmt.Errorf("invalid pacman archive name %q", p.archive)
	}
	pc := pacmanConfig(cfg)
	files, err := linuxInstallTree(appDir, cfg, app, pc.DesktopTemplate)
	if err != nil {
		return nil, err
	}
	plugin, err := linuxAssetPlugin(appDir, app.dir, cfg, goarch)
	if err != nil {
		return nil, err
	}
	files, err = addLinuxAssetPlugin(files, cfg.ProductName, plugin, 0644)
	if err != nil {
		return nil, err
	}
	if license := cfg.Bundle.LicenseFile; license != "" {
		src := debFileSource(appDir, license)
		rel := path.Join("usr/share/licenses", p.name, filepath.Base(src))
		files = append(files, linuxTreeFile{rel: rel, src: src, mode: 0644})
	}
	files, err = linuxCustomFiles(files, appDir, pc.Files, "pacman")
	if err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(outDir, ".gouri-pacman-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	archive, err := os.Create(filepath.Join(work, p.archive))
	if err != nil {
		return nil, err
	}
	sum := sha512.New()
	err = writeCompressedArchive(io.MultiWriter(archive, sum), "pacman", core.RpmCompressionGzip, 6, func(w io.Writer) error {
		return writeLinuxTar(w, files, sourceDateEpoch(), "data")
	})
	if closeErr := archive.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	build, info := p.render(fmt.Sprintf("%x", sum.Sum(nil)))
	names := []string{p.archive, "PKGBUILD", ".SRCINFO"}
	if err := os.WriteFile(filepath.Join(work, "PKGBUILD"), []byte(build), 0644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(work, ".SRCINFO"), []byte(info), 0644); err != nil {
		return nil, err
	}
	for _, extra := range []struct{ src, name string }{{pc.Install, p.install}, {pc.Changelog, p.changelog}} {
		if extra.name == "" {
			continue
		}
		src := debFileSource(appDir, extra.src)
		st, err := os.Stat(src)
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("expected a regular file at %s", src)
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(work, extra.name), data, st.Mode().Perm()); err != nil {
			return nil, err
		}
		names = append(names, extra.name)
	}
	dest := filepath.Join(outDir, "pacman")
	if err := os.MkdirAll(dest, 0755); err != nil {
		return nil, err
	}
	if st, err := os.Lstat(dest); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("invalid pacman output directory %q", dest)
	}
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = filepath.Join(dest, name)
		if err := os.Rename(filepath.Join(work, name), paths[i]); err != nil {
			return nil, err
		}
	}
	return paths, nil
}
