package main

import (
	"archive/tar"
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/choism4/gouri/pkg/core"
)

// linuxTreeFile is one entry of the installed Linux tree (relative to /, slash-separated).
// A non-directory has exactly one of src, data or link set.
type linuxTreeFile struct {
	rel  string
	src  string
	data []byte
	link string
	dir  bool
	mode int64
}

// linuxInstallTree lays out a built Linux app the way tauri-bundler's deb and AppImage do:
// the executable and sidecars in usr/bin, bundle.resources in usr/lib/<productName> (Tauri's
// resource_dir for installed apps), the desktop entry in usr/share/applications (named
// <productName>.desktop, rendered from desktopTemplate when set) and the PNG icons in
// usr/share/icons/hicolor. Gouri's bundled shared libraries go to usr/lib/<binary name>,
// where core.ResolveFramework looks for them.
func linuxInstallTree(appDir string, cfg core.Config, app builtApp, desktopTemplate string) ([]linuxTreeFile, error) {
	var files []linuxTreeFile
	add := func(f linuxTreeFile) { files = append(files, f) }

	bins, err := app.filesOfKind(claimKindBinary)
	if err != nil {
		return nil, err
	}
	sidecars, err := app.filesOfKind(claimKindSidecar)
	if err != nil {
		return nil, err
	}
	for _, f := range append(bins, sidecars...) {
		add(linuxTreeFile{rel: "usr/bin/" + path.Base(f.rel), src: f.src, mode: 0o755})
	}
	resources, err := app.filesOfKind(claimKindResource)
	if err != nil {
		return nil, err
	}
	for _, f := range resources {
		mode := int64(0o644)
		if f.exec {
			mode = 0o755
		}
		add(linuxTreeFile{rel: "usr/lib/" + cfg.ProductName + "/" + f.rel, src: f.src, mode: mode})
	}
	libs, err := app.filesOfKind(claimKindLibrary)
	if err != nil {
		return nil, err
	}
	for _, f := range libs {
		add(linuxTreeFile{rel: "usr/lib/" + app.binaryName + "/" + path.Base(f.rel), src: f.src, mode: 0o755})
	}

	icons, err := linuxHicolorIcons(appDir, cfg)
	if err != nil {
		return nil, err
	}
	for _, ic := range icons {
		add(linuxTreeFile{rel: "usr/share/icons/hicolor/" + ic.sizeDir + "/apps/" + app.binaryName + ".png", src: ic.path, mode: 0o644})
	}
	desktop, err := installedDesktopEntry(appDir, cfg, app.binaryName, desktopTemplate)
	if err != nil {
		return nil, err
	}
	add(linuxTreeFile{rel: linuxDesktopFileRel(cfg), data: []byte(desktop), mode: 0o644})

	seen := map[string]bool{}
	for _, f := range files {
		if seen[f.rel] {
			return nil, fmt.Errorf("two bundled files would be installed at /%s; rename the resource, sidecar or library", f.rel)
		}
		seen[f.rel] = true
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	return files, nil
}

type hicolorIcon struct {
	path    string
	sizeDir string
	width   int
}

// linuxHicolorIcons follows tauri-bundler's freedesktop::copy_icon_files: every PNG in
// bundle.icon goes to hicolor/<w>x<h>[@2]/apps (the first one per size wins), falling back to
// icons/*.png when bundle.icon is empty.
func linuxHicolorIcons(appDir string, cfg core.Config) ([]hicolorIcon, error) {
	cands := cfg.Bundle.Icon
	if len(cands) == 0 {
		if src := findLinuxIconSource(appDir, nil); strings.EqualFold(filepath.Ext(src), ".png") {
			cands = []string{src}
		}
	}
	var out []hicolorIcon
	seen := map[string]bool{}
	for _, c := range cands {
		if !strings.EqualFold(filepath.Ext(c), ".png") {
			continue
		}
		p := filepath.FromSlash(c)
		if !filepath.IsAbs(p) {
			p = filepath.Join(appDir, p)
		}
		f, err := os.Open(p)
		if err != nil {
			return nil, fmt.Errorf("read icon: %w", err)
		}
		pc, err := png.DecodeConfig(f)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("decode icon %s: %w", p, err)
		}
		dir := fmt.Sprintf("%dx%d", pc.Width, pc.Height)
		if strings.Contains(filepath.Base(p), "@2x") {
			dir += "@2"
		}
		if seen[dir] {
			continue
		}
		seen[dir] = true
		out = append(out, hicolorIcon{path: p, sizeDir: dir, width: pc.Width})
	}
	return out, nil
}

// linuxDesktopFileRel is where tauri-bundler's generate_desktop_file puts the entry.
func linuxDesktopFileRel(cfg core.Config) string {
	return "usr/share/applications/" + cfg.ProductName + ".desktop"
}

func (f linuxTreeFile) open() (io.ReadCloser, int64, error) {
	if f.data != nil {
		return io.NopCloser(bytes.NewReader(f.data)), int64(len(f.data)), nil
	}
	fh, err := os.Open(f.src)
	if err != nil {
		return nil, 0, err
	}
	info, err := fh.Stat()
	if err != nil {
		fh.Close()
		return nil, 0, err
	}
	return fh, info.Size(), nil
}

// debPackageName is heck's kebab case of productName (tauri-bundler's Package field),
// restricted to the characters Debian allows.
func debPackageName(productName string) string {
	runes := []rune(productName)
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = nil
		}
	}
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if len(cur) > 0 && unicode.IsUpper(r) {
			prev := cur[len(cur)-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	name := strings.Join(words, "-")
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '+' || r == '.' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// linuxTrayLibrary matches the tray selected by tauri-cli. A Go build
// can use runtime libraries without the corresponding development files,
// so also check the loader paths when neither pkg-config module exists.
func linuxTrayLibrary(cfg core.Config, goarch string) string {
	if _, tray := cfg.Build.TauriForArch(goarch); !tray && cfg.App.TrayIcon == nil {
		return ""
	}
	const modern, legacy = "libayatana-appindicator3", "libappindicator3"
	if v, ok := os.LookupEnv("TAURI_LINUX_AYATANA_APPINDICATOR"); ok {
		if v == "true" || v == "1" {
			return modern
		}
		return legacy
	}
	for _, lib := range []string{modern, legacy} {
		module := strings.TrimPrefix(lib, "lib") + "-0.1"
		if exec.Command("pkg-config", "--exists", module).Run() == nil {
			return lib
		}
	}
	if h, err := newHostLibs("/", goarch); err == nil {
		for _, lib := range []string{modern, legacy} {
			if _, err := h.find(lib+".so.1", "", nil); err == nil {
				return lib
			}
		}
	}
	// A cross build need not have either library installed locally.
	return modern
}

// Imported projects follow tauri-cli's ordering. Preserve the order of
// existing Gouri projects without changing the caller's configuration.
func linuxDependencies(cfg core.Config, configured, defaults []string) []string {
	if cfg.Build.CargoPackageName != "" {
		return append(append([]string{}, configured...), defaults...)
	}
	return append(append([]string{}, defaults...), configured...)
}

// defaultDebDepends are the runtime libraries Gouri's Linux backend loads (GTK 3 and
// WebKitGTK 4.1), the same packages tauri-cli adds to every .deb.
var defaultDebDepends = []string{"libwebkit2gtk-4.1-0", "libgtk-3-0"}

func renderDebControl(cfg core.Config, goarch string, installedKiB int64) (string, error) {
	arch, err := debArch(goarch)
	if err != nil {
		return "", err
	}
	pkg := debPackageName(cfg.ProductName)
	if len(pkg) < 2 {
		return "", fmt.Errorf("productName %q gives the Debian package name %q; it needs at least two letters or digits", cfg.ProductName, pkg)
	}
	deb := debConfig(cfg)
	var b strings.Builder
	fmt.Fprintf(&b, "Package: %s\n", pkg)
	fmt.Fprintf(&b, "Version: %s\n", cfg.Version)
	fmt.Fprintf(&b, "Architecture: %s\n", arch)
	fmt.Fprintf(&b, "Installed-Size: %d\n", installedKiB)
	maintainer := installerManufacturer(cfg)
	if len(cfg.Build.CargoAuthors) > 0 {
		maintainer = strings.Join(cfg.Build.CargoAuthors, ", ")
	}
	fmt.Fprintf(&b, "Maintainer: %s\n", oneLine(maintainer))
	if deb.Section != "" {
		fmt.Fprintf(&b, "Section: %s\n", oneLine(deb.Section))
	}
	priority := "optional"
	if deb.Priority != "" {
		priority = oneLine(deb.Priority)
	}
	fmt.Fprintf(&b, "Priority: %s\n", priority)
	if h := strings.TrimSpace(cfg.Bundle.Homepage); h != "" {
		fmt.Fprintf(&b, "Homepage: %s\n", oneLine(h))
	}
	defaults := defaultDebDepends
	if lib := linuxTrayLibrary(cfg, goarch); lib != "" {
		defaults = append([]string{lib + "-1"}, defaults...)
	}
	deb.Depends = linuxDependencies(cfg, deb.Depends, defaults)
	if cfg.Build.CargoPackageName == "" {
		deb.Depends = dedupe(deb.Depends)
	}
	for _, field := range debRelations(deb) {
		if len(field.values) > 0 {
			fmt.Fprintf(&b, "%s: %s\n", field.key, strings.Join(field.values, ", "))
		}
	}
	short := oneLine(cfg.Bundle.ShortDescription)
	if short == "" {
		short = "(none)"
	}
	long := strings.TrimSpace(cfg.Bundle.LongDescription)
	if long == "" {
		long = "(none)"
	}
	fmt.Fprintf(&b, "Description: %s\n", short)
	for _, line := range strings.Split(long, "\n") {
		if line = strings.TrimSpace(line); line == "" {
			b.WriteString(" .\n")
		} else {
			fmt.Fprintf(&b, " %s\n", line)
		}
	}
	return b.String(), nil
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func dedupe(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// sourceDateEpoch honours SOURCE_DATE_EPOCH for reproducible archives.
func sourceDateEpoch() time.Time {
	if v, err := strconv.ParseInt(os.Getenv("SOURCE_DATE_EPOCH"), 10, 64); err == nil {
		return time.Unix(v, 0).UTC()
	}
	return time.Now().UTC().Truncate(time.Second)
}

// writeLinuxTar writes files (plus their parent directories) as root-owned
// entries under the root expected by dpkg or makepkg.
func writeLinuxTar(w io.Writer, files []linuxTreeFile, mtime time.Time, root string) error {
	tw := tar.NewWriter(w)
	dirs := map[string]bool{}
	var addDir func(d string) error
	addDir = func(d string) error {
		if d == "." || d == "" || dirs[d] {
			return nil
		}
		if err := addDir(path.Dir(d)); err != nil {
			return err
		}
		dirs[d] = true
		return tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: root + "/" + d + "/", Mode: 0o755, ModTime: mtime, Uname: "root", Gname: "root", Format: tar.FormatGNU})
	}
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: root + "/", Mode: 0o755, ModTime: mtime, Uname: "root", Gname: "root", Format: tar.FormatGNU}); err != nil {
		return err
	}
	for _, f := range files {
		if f.dir {
			if err := addDir(f.rel); err != nil {
				return err
			}
			continue
		}
		if err := addDir(path.Dir(f.rel)); err != nil {
			return err
		}
		if f.link != "" {
			if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeSymlink, Name: root + "/" + f.rel, Linkname: f.link, Mode: 0o777, ModTime: mtime, Uname: "root", Gname: "root", Format: tar.FormatGNU}); err != nil {
				return err
			}
			continue
		}
		rc, size, err := f.open()
		if err != nil {
			return err
		}
		err = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: root + "/" + f.rel, Size: size, Mode: f.mode, ModTime: mtime, Uname: "root", Gname: "root", Format: tar.FormatGNU})
		if err == nil {
			_, err = io.CopyN(tw, rc, size)
		}
		rc.Close()
		if err != nil {
			return fmt.Errorf("archive %s: %w", f.rel, err)
		}
	}
	return tw.Close()
}

// writeArMember appends one member to a Debian ar archive.
func writeArMember(w io.Writer, name string, data []byte, mtime time.Time) error {
	if _, err := fmt.Fprintf(w, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", name, mtime.Unix(), 0, 0, "100644", len(data)); err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if len(data)%2 == 1 {
		_, err := w.Write([]byte{'\n'})
		return err
	}
	return nil
}

// buildDeb writes <productName>_<version>_<arch>.deb into outDir: debian-binary, a
// control archive with control and md5sums, and a data archive with the install tree.
func buildDeb(appDir, outDir string, cfg core.Config, app builtApp, goarch string) (string, error) {
	kind, level, ext, err := debCompression(debConfig(cfg).Compression)
	if err != nil {
		return "", err
	}
	arch, err := debArch(goarch)
	if err != nil {
		return "", err
	}
	files, err := debInstallTree(appDir, cfg, app, true)
	if err != nil {
		return "", err
	}
	plugin, err := linuxAssetPlugin(appDir, app.dir, cfg, goarch)
	if err != nil {
		return "", err
	}
	files, err = addLinuxAssetPlugin(files, cfg.ProductName, plugin, 0o644)
	if err != nil {
		return "", err
	}
	mtime := sourceDateEpoch()

	var md5sums strings.Builder
	var total int64
	for _, f := range files {
		if f.dir {
			continue
		}
		rc, size, err := f.open()
		if err != nil {
			return "", err
		}
		h := md5.New()
		_, err = io.Copy(h, rc)
		rc.Close()
		if err != nil {
			return "", fmt.Errorf("hash %s: %w", f.rel, err)
		}
		total += size
		fmt.Fprintf(&md5sums, "%s  %s\n", hex.EncodeToString(h.Sum(nil)), f.rel)
	}
	control, err := renderDebControl(cfg, goarch, (total+1023)/1024)
	if err != nil {
		return "", err
	}
	var controlTar, dataTar bytes.Buffer
	scripts, err := debScripts(appDir, debConfig(cfg))
	if err != nil {
		return "", err
	}
	controlFiles := []linuxTreeFile{
		{rel: "control", data: []byte(control), mode: 0o644},
		{rel: "md5sums", data: []byte(md5sums.String()), mode: 0o644},
	}
	writeMember := func(w io.Writer, files []linuxTreeFile) error {
		return writeCompressedArchive(w, "deb", kind, level, func(tar io.Writer) error {
			return writeLinuxTar(tar, files, mtime, ".")
		})
	}
	if err := writeMember(&controlTar, append(controlFiles, scripts...)); err != nil {
		return "", fmt.Errorf("write control.tar%s: %w", ext, err)
	}
	if err := writeMember(&dataTar, files); err != nil {
		return "", fmt.Errorf("write data.tar%s: %w", ext, err)
	}

	debPath := filepath.Join(outDir, fmt.Sprintf("%s_%s_%s.deb", cfg.ProductName, cfg.Version, arch))
	var out bytes.Buffer
	out.WriteString("!<arch>\n")
	for _, m := range []struct {
		name string
		data []byte
	}{{"debian-binary", []byte("2.0\n")}, {"control.tar" + ext, controlTar.Bytes()}, {"data.tar" + ext, dataTar.Bytes()}} {
		if err := writeArMember(&out, m.name, m.data, mtime); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(debPath, out.Bytes(), 0o644); err != nil {
		return "", fmt.Errorf("write .deb: %w", err)
	}
	return debPath, nil
}

// AppImage type2 runtime (github.com/AppImage/type2-runtime, release 20251108), pinned by
// SHA-256. GOURI_APPIMAGE_RUNTIME points at a local copy instead of downloading.
const appImageRuntimeRelease = "20251108"

var appImageRuntimeSHA256 = map[string]string{
	"x86_64":  "2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d",
	"aarch64": "00cbdfcf917cc6c0ff6d3347d59e0ca1f7f45a6df1a428a0d6d8a78664d87444",
	"i686":    "e72ea0b140a0a16e680713238a6f30aad278b62c4ca17919c554864124515498",
	"armhf":   "e9060d37577b8a29914ec12d8740add24e19ff29012fb1fa0f60daf62db0688d",
}

func appImageRuntimeName(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "x86_64", nil
	case "arm64":
		return "aarch64", nil
	case "386":
		return "i686", nil
	case "arm":
		return "armhf", nil
	}
	return "", fmt.Errorf("no AppImage runtime for GOARCH=%s", goarch)
}

// appImageRuntime returns the type2 runtime bytes for goarch, from GOURI_APPIMAGE_RUNTIME,
// the user cache, or a verified download.
func appImageRuntime(goarch, tools string) ([]byte, error) {
	if p := strings.TrimSpace(os.Getenv("GOURI_APPIMAGE_RUNTIME")); p != "" {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read GOURI_APPIMAGE_RUNTIME: %w", err)
		}
		return data, nil
	}
	name, err := appImageRuntimeName(goarch)
	if err != nil {
		return nil, err
	}
	want := appImageRuntimeSHA256[name]
	check := func(data []byte) bool {
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:]) == want
	}
	cached := filepath.Join(tools, "runtime-"+appImageRuntimeRelease+"-"+name)
	if data, err := os.ReadFile(cached); err == nil && check(data) {
		return data, nil
	}
	url := "https://github.com/AppImage/type2-runtime/releases/download/" + appImageRuntimeRelease + "/runtime-" + name
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("download the AppImage runtime (set GOURI_APPIMAGE_RUNTIME to use a local copy): %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download the AppImage runtime from %s: HTTP %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("download the AppImage runtime: %w", err)
	}
	if !check(data) {
		return nil, fmt.Errorf("the AppImage runtime from %s does not match its pinned SHA-256 %s", url, want)
	}
	_ = saveInstallerTool(cached, data)
	return data, nil
}

// buildAppImage writes <productName>_<version>_<arch>.AppImage into outDir: an AppDir with
// the same usr/ tree as the .deb, AppRun pointing at usr/bin/<binary>, the desktop entry and
// icon at its root, packed with mksquashfs behind the type2 runtime.
func buildAppImage(appDir, outDir string, cfg core.Config, app builtApp, goarch string) (string, error) {
	arch, err := appImageArch(goarch)
	if err != nil {
		return "", err
	}
	mksquashfs, err := exec.LookPath("mksquashfs")
	if err != nil {
		return "", errors.New("building an AppImage needs mksquashfs (install squashfs-tools)")
	}
	files, err := debInstallTree(appDir, cfg, app, false)
	if err != nil {
		return "", err
	}
	tools, err := installerToolsDir(appDir, app.dir, cfg.Bundle)
	if err != nil {
		return "", err
	}
	runtimeBytes, err := appImageRuntime(goarch, tools)
	if err != nil {
		return "", err
	}

	work, err := os.MkdirTemp(outDir, ".gouri-appimage-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	appDirRoot := filepath.Join(work, cfg.ProductName+".AppDir")

	var largest hicolorIcon
	for _, f := range files {
		dst := filepath.Join(appDirRoot, filepath.FromSlash(f.rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", err
		}
		if f.data != nil {
			err = os.WriteFile(dst, f.data, os.FileMode(f.mode))
		} else {
			err = copyRegularFile(f.src, dst)
			if err == nil {
				err = os.Chmod(dst, os.FileMode(f.mode))
			}
		}
		if err != nil {
			return "", fmt.Errorf("stage %s: %w", f.rel, err)
		}
	}
	icons, err := linuxHicolorIcons(appDir, cfg)
	if err != nil {
		return "", err
	}
	for _, ic := range icons {
		if ic.width > largest.width {
			largest = ic
		}
	}
	desktopRel := linuxDesktopFileRel(cfg)
	if err := copyRegularFile(filepath.Join(appDirRoot, filepath.FromSlash(desktopRel)), filepath.Join(appDirRoot, path.Base(desktopRel))); err != nil {
		return "", err
	}
	if largest.path != "" {
		if err := copyRegularFile(largest.path, filepath.Join(appDirRoot, app.binaryName+".png")); err != nil {
			return "", err
		}
		if err := os.Symlink(app.binaryName+".png", filepath.Join(appDirRoot, ".DirIcon")); err != nil {
			return "", err
		}
	}
	var opts appImageBundleOptions
	opts.trayLibrary = linuxTrayLibrary(cfg, goarch)
	if cfg.Bundle.Linux != nil && cfg.Bundle.Linux.AppImage != nil {
		ai := cfg.Bundle.Linux.AppImage
		opts.mediaFramework = ai.BundleMediaFramework
		if err := copyAppImageFiles(appDir, appDirRoot, ai.Files); err != nil {
			return "", err
		}
	}
	hook, err := bundleAppImageLibraries(appDirRoot, goarch, "/", opts, os.Stderr)
	if err != nil {
		return "", fmt.Errorf("bundle GTK and WebKitGTK into the AppImage: %w", err)
	}
	if opts.mediaFramework {
		plugin, err := linuxAssetPlugin(appDir, app.dir, cfg, goarch)
		if err != nil {
			return "", err
		}
		if len(plugin) != 0 {
			if err := saveInstallerTool(filepath.Join(appDirRoot, "usr", "lib", "gstreamer-1.0", gstAssetName), plugin); err != nil {
				return "", err
			}
		}
	}
	if err := os.WriteFile(filepath.Join(appDirRoot, "AppRun"), []byte(appImageAppRun(hook, app.binaryName)), 0o755); err != nil {
		return "", err
	}

	if err := appImageFileModes(appDirRoot); err != nil {
		return "", fmt.Errorf("prepare AppImage permissions: %w", err)
	}
	squash := filepath.Join(work, "payload.squashfs")
	cmd := exec.Command(mksquashfs, appDirRoot, squash, "-root-owned", "-noappend", "-no-xattrs", "-comp", "zstd")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("mksquashfs: %v\n%s", err, out)
	}
	payload, err := os.ReadFile(squash)
	if err != nil {
		return "", err
	}
	outPath := filepath.Join(outDir, fmt.Sprintf("%s_%s_%s.AppImage", cfg.ProductName, cfg.Version, arch))
	if err := os.WriteFile(outPath, append(runtimeBytes, payload...), 0o755); err != nil {
		return "", fmt.Errorf("write AppImage: %w", err)
	}
	return outPath, os.Chmod(outPath, 0o755)
}
