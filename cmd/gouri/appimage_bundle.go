package main

import (
	"bufio"
	"bytes"
	"debug/elf"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// The AppImage carries GTK 3 and WebKitGTK the way tauri-bundler's does: tauri-bundler
// runs linuxdeploy with its GTK plugin (and the GStreamer plugin with
// bundle.linux.appimage.bundleMediaFramework), which deploys every library the app's ELF
// files need except those on the AppImage excludelist, GTK's module trees and caches, and
// WebKitGTK's helper processes, binary-patches "/usr" to "././" in libwebkit* so WebKit
// finds those helpers relative to the working directory, and starts the app from
// $APPDIR/usr with the environment its AppRun and hooks set. gouri does the same with
// debug/elf instead of linuxdeploy; the host libraries are read at build time only.

// appImageExcludelist is AppImageCommunity/pkg2appimage's excludelist (MIT), the libraries
// linuxdeploy assumes every host has (commit 15a64c20dc23a0154622ba25829364323903b6b5;
// license in appimage_excludelist.LICENSE).
//
//go:embed appimage_excludelist.txt
var appImageExcludelist string

// appImageExcluded reports whether soname stays on the host.
func appImageExcluded(soname string) bool {
	if strings.HasPrefix(soname, "ld-linux") || strings.HasPrefix(soname, "ld64.so") {
		return true // the ELF interpreter of every architecture
	}
	sc := bufio.NewScanner(strings.NewReader(appImageExcludelist))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if f := strings.Fields(line); len(f) > 0 && f[0] == soname {
			return true
		}
	}
	return false
}

// gouriLinuxRuntimeLibs are the libraries pkg/runtime/linux loads with dlopen, which have
// no DT_NEEDED entry in the app binary for a dependency walk to find.
var gouriLinuxRuntimeLibs = []string{
	"libglib-2.0.so.0", "libgobject-2.0.so.0", "libgio-2.0.so.0", "libgdk-3.so.0", "libgtk-3.so.0",
}

// webkitABIs are the WebKitGTK ABIs pkg/runtime/linux loads, in its order of preference.
var webkitABIs = []struct{ webkit, jsc, soup, helperDir string }{
	{"libwebkit2gtk-4.1.so.0", "libjavascriptcoregtk-4.1.so.0", "libsoup-3.0.so.0", "webkit2gtk-4.1"},
	{"libwebkit2gtk-4.0.so.0", "libjavascriptcoregtk-4.0.so.0", "libsoup-2.4.so.0", "webkit2gtk-4.0"},
}

// linuxTriplet is the Debian multiarch triplet for goarch.
func linuxTriplet(goarch string) (string, elf.Machine, error) {
	switch goarch {
	case "amd64":
		return "x86_64-linux-gnu", elf.EM_X86_64, nil
	case "arm64":
		return "aarch64-linux-gnu", elf.EM_AARCH64, nil
	}
	return "", 0, fmt.Errorf("no AppImage library layout for GOARCH %s", goarch)
}

// hostLibs finds the build host's shared libraries under sysroot ("/" outside tests).
type hostLibs struct {
	sysroot string
	triplet string
	machine elf.Machine
	dirs    []string // absolute in the sysroot, search order
	gtkDir  string   // linuxdeploy-plugin-gtk's LD_GTK_LIBRARY_PATH
}

func newHostLibs(sysroot, goarch string) (*hostLibs, error) {
	triplet, machine, err := linuxTriplet(goarch)
	if err != nil {
		return nil, err
	}
	h := &hostLibs{sysroot: sysroot, triplet: triplet, machine: machine}
	seen := map[string]bool{}
	add := func(d string) {
		d = path.Clean(d)
		if !seen[d] {
			seen[d] = true
			h.dirs = append(h.dirs, d)
		}
	}
	add("/usr/lib/" + triplet)
	add("/lib/" + triplet)
	for _, d := range h.ldSoConfDirs("/etc/ld.so.conf", 0) {
		add(d)
	}
	for _, d := range []string{"/usr/lib64", "/lib64", "/usr/lib", "/lib"} {
		add(d)
	}
	for _, d := range []string{"/usr/lib/" + triplet, "/usr/lib64", "/usr/lib"} {
		if info, err := os.Stat(h.host(d)); err == nil && info.IsDir() {
			h.gtkDir = d
			break
		}
	}
	if h.gtkDir == "" {
		return nil, errors.New("no host library directory (/usr/lib/<triplet>, /usr/lib64 or /usr/lib) to bundle GTK from")
	}
	return h, nil
}

// host maps an absolute host path into the sysroot.
func (h *hostLibs) host(p string) string { return filepath.Join(h.sysroot, filepath.FromSlash(p)) }

// ldSoConfDirs reads ld.so.conf and its includes.
func (h *hostLibs) ldSoConfDirs(conf string, depth int) []string {
	if depth > 8 {
		return nil
	}
	data, err := os.ReadFile(h.host(conf))
	if err != nil {
		return nil
	}
	var dirs []string
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "include"); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
			pattern := strings.TrimSpace(rest)
			if !path.IsAbs(pattern) {
				pattern = path.Join(path.Dir(conf), pattern)
			}
			matches, _ := filepath.Glob(h.host(pattern))
			sort.Strings(matches)
			for _, m := range matches {
				rel, err := filepath.Rel(h.sysroot, m)
				if err == nil {
					dirs = append(dirs, h.ldSoConfDirs("/"+filepath.ToSlash(rel), depth+1)...)
				}
			}
			continue
		}
		if path.IsAbs(line) {
			dirs = append(dirs, line)
		}
	}
	return dirs
}

// elfInfo is what the walk needs from an ELF file.
type elfInfo struct {
	machine elf.Machine
	needed  []string
	runpath []string
}

func readELF(p string) (elfInfo, bool, error) {
	f, err := elf.Open(p)
	if err != nil {
		var fe *elf.FormatError
		if errors.As(err, &fe) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return elfInfo{}, false, nil // not an ELF file
		}
		return elfInfo{}, false, err
	}
	defer f.Close()
	info := elfInfo{machine: f.Machine}
	if info.needed, err = f.ImportedLibraries(); err != nil {
		return info, true, fmt.Errorf("%s: %w", p, err)
	}
	for _, tag := range []elf.DynTag{elf.DT_RUNPATH, elf.DT_RPATH} {
		vals, err := f.DynString(tag)
		if err != nil {
			return info, true, fmt.Errorf("%s: %w", p, err)
		}
		for _, v := range vals {
			info.runpath = append(info.runpath, strings.Split(v, ":")...)
		}
	}
	return info, true, nil
}

// find resolves soname for an object at origin (its host directory) with runpath.
func (h *hostLibs) find(soname, origin string, runpath []string) (string, error) {
	dirs := make([]string, 0, len(runpath)+len(h.dirs))
	for _, r := range runpath {
		if origin == "" && strings.Contains(r, "ORIGIN") {
			continue // the app's own $ORIGIN is inside the AppDir
		}
		r = strings.ReplaceAll(strings.ReplaceAll(r, "${ORIGIN}", origin), "$ORIGIN", origin)
		if path.IsAbs(r) {
			dirs = append(dirs, r)
		}
	}
	dirs = append(dirs, h.dirs...)
	for _, d := range dirs {
		p := path.Join(d, soname)
		info, ok, err := readELF(h.host(p))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if ok && info.machine == h.machine {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s is not installed on the build host (searched %s)", soname, strings.Join(dirs, ", "))
}

// appImageDeployer copies host files into an AppDir and deploys their dependencies.
type appImageDeployer struct {
	h       *hostLibs
	appDir  string
	libDir  string          // AppDir/usr/lib
	done    map[string]bool // sonames deployed or excluded
	appLibs map[string]bool // file names the app itself put in the AppDir
	pending []pendingELF    // AppDir files whose dependencies are not walked yet
}

// pendingELF is an AppDir file and the host directory it came from ($ORIGIN); origin is
// empty for the app's own files, whose $ORIGIN is inside the AppDir.
type pendingELF struct{ path, origin string }

// deployLib copies the host library soname (found from origin/runpath) to usr/lib.
func (d *appImageDeployer) deployLib(soname, origin string, runpath []string) error {
	if d.done[soname] {
		return nil
	}
	d.done[soname] = true
	if appImageExcluded(soname) || d.appLibs[soname] {
		return nil
	}
	dst := filepath.Join(d.libDir, soname)
	if _, err := os.Lstat(dst); err == nil {
		return nil // already in the AppDir, and queued when it was put there
	}
	src, err := d.h.find(soname, origin, runpath)
	if err != nil {
		return err
	}
	if err := copyFileFollow(d.h.host(src), dst, 0o755); err != nil {
		return err
	}
	d.pending = append(d.pending, pendingELF{dst, path.Dir(src)})
	return nil
}

// walk deploys the dependencies of every pending AppDir file, transitively.
func (d *appImageDeployer) walk() error {
	for len(d.pending) > 0 {
		p := d.pending[0]
		d.pending = d.pending[1:]
		info, ok, err := readELF(p.path)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		for _, n := range info.needed {
			if err := d.deployLib(n, p.origin, info.runpath); err != nil {
				return fmt.Errorf("%s needs %w", filepath.Base(p.path), err)
			}
		}
	}
	return nil
}

// addTree queues every regular file under an AppDir directory, copied from hostDir.
func (d *appImageDeployer) addTree(dir, hostDir string) error {
	return filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.Type().IsRegular() {
			rel, err := filepath.Rel(dir, filepath.Dir(p))
			if err != nil {
				return err
			}
			d.pending = append(d.pending, pendingELF{p, path.Join(hostDir, filepath.ToSlash(rel))})
		}
		return nil
	})
}

// copyLibTree is the GTK plugin's copy_lib_tree: a host directory under gtkDir is copied
// to the same path under usr/lib, keeping symlinks.
func (d *appImageDeployer) copyLibTree(hostDir string) (string, error) {
	rel, ok := strings.CutPrefix(hostDir, d.h.gtkDir+"/")
	if !ok {
		return "", fmt.Errorf("%s is outside %s", hostDir, d.h.gtkDir)
	}
	dst := filepath.Join(d.libDir, filepath.FromSlash(rel))
	return dst, copyTreeArchive(d.h.host(hostDir), dst)
}

// copyTreeArchive copies a directory tree like cp --archive (symlinks kept as links).
func copyTreeArchive(src, dst string) error {
	return filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case e.IsDir():
			return os.MkdirAll(target, 0o755)
		case e.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			return os.Symlink(link, target)
		case e.Type().IsRegular():
			info, err := e.Info()
			if err != nil {
				return err
			}
			return copyFileFollow(p, target, info.Mode().Perm())
		}
		return nil
	})
}

// copyFileFollow copies src (following symlinks) to dst with mode.
func copyFileFollow(src, dst string, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// mksquashfs records the staging directory modes even when -root-owned
// changes every owner. A restrictive umask can otherwise leave AppRun and
// its libraries readable only by root. This only visits the private AppDir
// copies. In particular, archive links have no permissions to change.
func appImageFileModes(appDirRoot string) error {
	return filepath.WalkDir(appDirRoot, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return nil
		}
		mode := info.Mode().Perm() | 0o444
		if info.IsDir() || mode&0o111 != 0 {
			mode |= 0o111
		}
		if mode == info.Mode().Perm() {
			return nil
		}
		return os.Chmod(name, mode)
	})
}

// appImageBundleOptions are bundle.linux.appimage's bundling settings.
type appImageBundleOptions struct {
	mediaFramework bool
	trayLibrary    string
}

// bundleAppImageLibraries deploys GTK 3, WebKitGTK (and with mediaFramework, GStreamer's
// plugins) from the build host into appDir and returns the AppRun environment script.
func bundleAppImageLibraries(appDir, goarch, sysroot string, opts appImageBundleOptions, warn io.Writer) (string, error) {
	h, err := newHostLibs(sysroot, goarch)
	if err != nil {
		return "", err
	}
	d := &appImageDeployer{h: h, appDir: appDir, libDir: filepath.Join(appDir, "usr", "lib"), done: map[string]bool{}, appLibs: map[string]bool{}}
	if err := os.MkdirAll(d.libDir, 0o755); err != nil {
		return "", err
	}
	// Like linuxdeploy, deploy the dependencies of every ELF file the app already put in
	// the AppDir (its binary, sidecars, libraries and bundle.linux.appimage.files). A
	// library the app ships itself satisfies its own soname.
	if err := filepath.WalkDir(appDir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		d.appLibs[e.Name()] = true
		d.pending = append(d.pending, pendingELF{path: p})
		return nil
	}); err != nil {
		return "", err
	}
	gtk := h.gtkDir
	hook := &strings.Builder{}
	hook.WriteString(appImageGTKHook)

	// GLib schemas, GIRepository typelibs, Gio modules, GTK 3 modules, GDK pixbuf loaders.
	schemas := "/usr/share/glib-2.0/schemas"
	if _, err := os.Stat(h.host(schemas)); err == nil {
		if err := copyTreeArchive(h.host(schemas), filepath.Join(appDir, filepath.FromSlash(schemas))); err != nil {
			return "", err
		}
		if _, err := os.Stat(filepath.Join(appDir, filepath.FromSlash(schemas), "gschemas.compiled")); err != nil {
			fmt.Fprintf(warn, "gouri build: warning: the build host has no compiled GLib schemas (%s/gschemas.compiled); GSettings will not work in the AppImage\n", schemas)
		}
		fmt.Fprintf(hook, "export GSETTINGS_SCHEMA_DIR=\"$APPDIR%s\"\n", schemas)
	} else {
		fmt.Fprintf(warn, "gouri build: warning: the build host has no %s; GSettings will not work in the AppImage\n", schemas)
	}
	type tree struct{ host, env, rel string }
	for _, t := range []tree{
		{gtk + "/girepository-1.0", "GI_TYPELIB_PATH", "/usr/lib/girepository-1.0"},
		{gtk + "/gio/modules", "GIO_MODULE_DIR", "/usr/lib/gio/modules"},
	} {
		if _, err := os.Stat(h.host(t.host)); err != nil {
			continue // the plugin copies what exists
		}
		dst, err := d.copyLibTree(t.host)
		if err != nil {
			return "", err
		}
		if err := d.addTree(dst, t.host); err != nil {
			return "", err
		}
		fmt.Fprintf(hook, "export %s=\"$APPDIR%s\"\n", t.env, t.rel)
	}
	gtk3 := gtk + "/gtk-3.0"
	if _, err := os.Stat(h.host(gtk3)); err != nil {
		return "", fmt.Errorf("GTK 3 is not installed on the build host (%s): install libgtk-3-0 to build the AppImage", gtk3)
	}
	gtk3Dst, err := d.copyLibTree(gtk3)
	if err != nil {
		return "", err
	}
	if err := d.addTree(gtk3Dst, gtk3); err != nil {
		return "", err
	}
	hook.WriteString("export GTK_EXE_PREFIX=\"$APPDIR/usr\"\n")
	hook.WriteString("export GTK_PATH=\"$APPDIR/usr/lib/gtk-3.0\"\n")
	hook.WriteString("export GTK_IM_MODULE_FILE=\"$APPDIR/usr/lib/gtk-3.0/3.0.0/immodules.cache\"\n")
	if err := rewriteModuleCache(filepath.Join(gtk3Dst, "3.0.0", "immodules.cache"), gtk3+"/3.0.0/immodules/", warn); err != nil {
		return "", err
	}
	pixbuf := gtk + "/gdk-pixbuf-2.0/2.10.0"
	if _, err := os.Stat(h.host(pixbuf)); err == nil {
		dst, err := d.copyLibTree(pixbuf)
		if err != nil {
			return "", err
		}
		if err := d.addTree(dst, pixbuf); err != nil {
			return "", err
		}
		hook.WriteString("export GDK_PIXBUF_MODULE_FILE=\"$APPDIR/usr/lib/gdk-pixbuf-2.0/2.10.0/loaders.cache\"\n")
		if err := rewriteModuleCache(filepath.Join(dst, "loaders.cache"), pixbuf+"/loaders/", warn); err != nil {
			return "", err
		}
	} else {
		fmt.Fprintf(warn, "gouri build: warning: %s not found, not bundling gdk-pixbuf loaders\n", pixbuf)
	}
	// The plugin links GTK's modules into usr/lib, where the rewritten caches name them.
	for _, dir := range []string{"gtk-3.0/3.0.0/immodules", "gtk-3.0/3.0.0/printbackends", "gdk-pixbuf-2.0/2.10.0/loaders"} {
		entries, err := os.ReadDir(filepath.Join(d.libDir, filepath.FromSlash(dir)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".so") {
				continue
			}
			link := filepath.Join(d.libDir, e.Name())
			if _, err := os.Lstat(link); err == nil {
				continue // a library of the same name is already deployed
			}
			if err := os.Symlink(dir+"/"+e.Name(), link); err != nil {
				return "", err
			}
		}
	}

	// GStreamer's plugins and helpers (bundleMediaFramework).
	if opts.mediaFramework {
		if err := deployGStreamer(d, hook); err != nil {
			return "", err
		}
	}

	// WebKitGTK: the ABI the runtime loads first that the host has, and its helpers.
	var abi = webkitABIs[0]
	found := false
	for _, a := range webkitABIs {
		if _, err := h.find(a.webkit, gtk, nil); err == nil {
			abi, found = a, true
			break
		}
	}
	if !found {
		return "", errors.New("WebKitGTK is not installed on the build host: install libwebkit2gtk-4.1-0 (or libwebkit2gtk-4.0-37) to build the AppImage")
	}
	helpers := 0
	for _, f := range []string{"WebKitNetworkProcess", "WebKitWebProcess", "injected-bundle/libwebkit2gtkinjectedbundle.so"} {
		for _, dir := range []string{"/usr/lib/" + h.triplet, "/usr/lib64", "/usr/lib", "/usr/libexec"} {
			src := dir + "/" + abi.helperDir + "/" + f
			if _, err := os.Stat(h.host(src)); err != nil {
				continue
			}
			dst := filepath.Join(appDir, filepath.FromSlash(strings.TrimPrefix(src, "/")))
			if err := copyFileFollow(h.host(src), dst, 0o755); err != nil {
				return "", err
			}
			d.pending = append(d.pending, pendingELF{dst, path.Dir(src)})
			helpers++
		}
	}
	if helpers == 0 {
		return "", fmt.Errorf("WebKitGTK's helper processes (%s/WebKitWebProcess) are not installed on the build host", abi.helperDir)
	}

	// Libraries: the runtime's dlopen set, the GTK plugin's extra libraries, and every
	// dependency of the AppDir's ELF files.
	libs := append(append([]string{}, gouriLinuxRuntimeLibs...), abi.webkit, abi.jsc, abi.soup)
	if opts.trayLibrary != "" {
		libs = append(libs, opts.trayLibrary+".so.1")
	}
	for _, soname := range libs {
		if err := d.deployLib(soname, gtk, nil); err != nil {
			return "", err
		}
	}
	for _, pattern := range []string{"libgdk_pixbuf-*.so*", "libgobject-*.so*", "libgio-*.so*", "librsvg-*.so*", "libpango-*.so*", "libpangocairo-*.so*", "libpangoft2-*.so*"} {
		matches, err := filepath.Glob(filepath.Join(h.host(gtk), pattern))
		if err != nil {
			return "", err
		}
		for _, m := range matches {
			name := filepath.Base(m)
			// Deploy by soname (what DT_NEEDED and dlopen name), not the dev symlink.
			if strings.HasSuffix(name, ".so") {
				continue
			}
			soname, err := sonameOf(m)
			if err != nil {
				return "", err
			}
			if soname != "" {
				if err := d.deployLib(soname, gtk, nil); err != nil {
					return "", err
				}
			}
		}
	}
	if err := d.walk(); err != nil {
		return "", err
	}

	// The GTK plugin's last step: WebKit's absolute helper paths, made relative to the
	// working directory AppRun sets ($APPDIR/usr).
	if err := patchWebKitPaths(appDir); err != nil {
		return "", err
	}
	return hook.String(), nil
}

// sonameOf returns a library's DT_SONAME, or "" for a file that is not an ELF library or
// has none.
func sonameOf(p string) (string, error) {
	f, err := elf.Open(p)
	if err != nil {
		var fe *elf.FormatError
		if errors.As(err, &fe) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return "", nil
		}
		return "", err
	}
	defer f.Close()
	s, err := f.DynString(elf.DT_SONAME)
	if err != nil {
		return "", fmt.Errorf("%s: %w", p, err)
	}
	if len(s) == 0 {
		return "", nil
	}
	return s[0], nil
}

// rewriteModuleCache strips the host module directory from a GTK/pixbuf module cache, as
// the GTK plugin's sed does, so entries name the modules linked into usr/lib.
func rewriteModuleCache(p, hostModuleDir string, warn io.Writer) error {
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(warn, "gouri build: warning: %s is missing on the build host\n", filepath.Base(p))
		return nil
	}
	if err != nil {
		return err
	}
	return os.WriteFile(p, bytes.ReplaceAll(data, []byte(hostModuleDir), nil), 0o644)
}

// patchWebKitPaths replaces "/usr" with "././" in every libwebkit* file under usr/lib*.
func patchWebKitPaths(appDir string) error {
	usr := filepath.Join(appDir, "usr")
	entries, err := os.ReadDir(usr)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "lib") {
			continue
		}
		err := filepath.WalkDir(filepath.Join(usr, e.Name()), func(p string, de fs.DirEntry, err error) error {
			if err != nil || !de.Type().IsRegular() || !strings.HasPrefix(de.Name(), "libwebkit") {
				return err
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(p, bytes.ReplaceAll(data, []byte("/usr"), []byte("././")), 0o755)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// deployGStreamer is linuxdeploy-plugin-gstreamer: GStreamer's plugins in
// usr/lib/gstreamer-1.0, its helpers in usr/lib/gstreamer1.0/gstreamer-1.0, and the hook
// pointing GStreamer at them.
func deployGStreamer(d *appImageDeployer, hook *strings.Builder) error {
	h := d.h
	var pluginsDir string
	for _, dir := range []string{h.gtkDir + "/gstreamer-1.0", "/usr/lib/gstreamer-1.0", "/usr/lib64/gstreamer-1.0"} {
		if info, err := os.Stat(h.host(dir)); err == nil && info.IsDir() {
			pluginsDir = dir
			break
		}
	}
	if pluginsDir == "" {
		return errors.New("bundle.linux.appimage.bundleMediaFramework: GStreamer's plugins are not installed on the build host (install gstreamer1.0-plugins-base and gstreamer1.0-plugins-good)")
	}
	copyFlat := func(src, dst string) error {
		entries, err := os.ReadDir(h.host(src))
		if err != nil {
			return err
		}
		for _, e := range entries {
			p := filepath.Join(h.host(src), e.Name())
			info, err := os.Stat(p)
			if errors.Is(err, fs.ErrNotExist) {
				continue // a dangling symlink, which cp skips too
			}
			if err != nil {
				return err
			}
			if info.IsDir() {
				continue
			}
			target := filepath.Join(dst, e.Name())
			if err := copyFileFollow(p, target, info.Mode().Perm()); err != nil {
				return err
			}
			d.pending = append(d.pending, pendingELF{target, src})
		}
		return nil
	}
	if err := copyFlat(pluginsDir, filepath.Join(d.libDir, "gstreamer-1.0")); err != nil {
		return err
	}
	for _, dir := range []string{h.gtkDir + "/gstreamer1.0/gstreamer-1.0", "/usr/libexec/gstreamer-1.0"} {
		if info, err := os.Stat(h.host(dir)); err == nil && info.IsDir() {
			if err := copyFlat(dir, filepath.Join(d.libDir, "gstreamer1.0", "gstreamer-1.0")); err != nil {
				return err
			}
			break
		}
	}
	hook.WriteString(appImageGStreamerHook)
	return nil
}

// appImageGTKHook is linuxdeploy-plugin-gtk's AppRun hook preamble (theme from the
// desktop's color scheme, GTK data and XDG paths).
const appImageGTKHook = `COLOR_SCHEME="$(dbus-send --session --dest=org.freedesktop.portal.Desktop --type=method_call --print-reply --reply-timeout=1000 /org/freedesktop/portal/desktop org.freedesktop.portal.Settings.Read 'string:org.freedesktop.appearance' 'string:color-scheme' 2> /dev/null | tail -n1 | cut -b35- | cut -d' ' -f2 || printf '')"
if [ -z "$COLOR_SCHEME" ]; then
    COLOR_SCHEME="$(gsettings get org.gnome.desktop.interface color-scheme 2> /dev/null || printf '')"
fi
case "$COLOR_SCHEME" in
    "1"|"'prefer-dark'")  GTK_THEME_VARIANT="dark";;
    "2"|"'prefer-light'") GTK_THEME_VARIANT="light";;
    *)                    GTK_THEME_VARIANT="light";;
esac
APPIMAGE_GTK_THEME="${APPIMAGE_GTK_THEME:-"Adwaita:$GTK_THEME_VARIANT"}"
export GTK_DATA_PREFIX="$APPDIR"
export GTK_THEME="$APPIMAGE_GTK_THEME"
export XDG_DATA_DIRS="$APPDIR/usr/share:/usr/share:$XDG_DATA_DIRS"
`

// appImageGStreamerHook is linuxdeploy-plugin-gstreamer's AppRun hook.
const appImageGStreamerHook = `export GST_REGISTRY_REUSE_PLUGIN_SCANNER="no"
export GST_PLUGIN_SYSTEM_PATH_1_0="${APPDIR}/usr/lib/gstreamer-1.0"
export GST_PLUGIN_PATH_1_0="${APPDIR}/usr/lib/gstreamer-1.0"
export GST_PLUGIN_SCANNER_1_0="${APPDIR}/usr/lib/gstreamer1.0/gstreamer-1.0/gst-plugin-scanner"
export GST_PTP_HELPER_1_0="${APPDIR}/usr/lib/gstreamer1.0/gstreamer-1.0/gst-ptp-helper"
`

// appImageAppRun is the AppRun linuxdeploy's hooks and AppImageKit's AppRun amount to:
// the hooks' environment, AppRun's library and data paths, the working directory
// $APPDIR/usr (which WebKit's patched helper paths are relative to), and the app.
func appImageAppRun(hook, binaryName string) string {
	return `#!/bin/sh
# Generated by gouri build; mirrors the AppRun and hooks of tauri-bundler's linuxdeploy.
APPDIR="${APPDIR:-"$(dirname "$(readlink -f "$0")")"}"
export APPDIR
` + hook + `export PATH="$APPDIR/usr/bin/:$APPDIR/usr/sbin/:$APPDIR/usr/games/:$APPDIR/bin/:$APPDIR/sbin/:$PATH"
export LD_LIBRARY_PATH="$APPDIR/usr/lib/:$APPDIR/usr/lib/i386-linux-gnu/:$APPDIR/usr/lib/x86_64-linux-gnu/:$APPDIR/usr/lib/aarch64-linux-gnu/:$APPDIR/usr/lib32/:$APPDIR/usr/lib64/:$APPDIR/lib/:$APPDIR/lib/i386-linux-gnu/:$APPDIR/lib/x86_64-linux-gnu/:$APPDIR/lib/aarch64-linux-gnu/:$APPDIR/lib32/:$APPDIR/lib64/${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
export XDG_DATA_DIRS="$APPDIR/usr/share/:${XDG_DATA_DIRS:-/usr/local/share:/usr/share}"
export GSETTINGS_SCHEMA_DIR="${GSETTINGS_SCHEMA_DIR:-$APPDIR/usr/share/glib-2.0/schemas/}"
cd "$APPDIR/usr" || exit 1
exec "$APPDIR/usr/bin/` + binaryName + `" "$@"
`
}

// appImageFileTarget is a bundle.linux.appimage.files key as a slash path inside the
// AppDir. Like tauri-bundler, a leading "/" is dropped; ".." may not leave the AppDir.
func appImageFileTarget(key string) (string, error) {
	rel := path.Clean(strings.TrimLeft(filepath.ToSlash(key), "/"))
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", fmt.Errorf("bundle.linux.appimage.files key %q is not a path inside the AppImage", key)
	}
	if rel == "AppRun" {
		return "", fmt.Errorf("bundle.linux.appimage.files key %q would replace the AppImage's AppRun", key)
	}
	return rel, nil
}

// copyAppImageFiles copies bundle.linux.appimage.files (sources relative to appDir) into
// the AppDir, a directory source recursively.
func copyAppImageFiles(appDir, appDirRoot string, files map[string]string) error {
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		rel, err := appImageFileTarget(k)
		if err != nil {
			return err
		}
		src := files[k]
		if !filepath.IsAbs(src) {
			src = filepath.Join(appDir, src)
		}
		dst := filepath.Join(appDirRoot, filepath.FromSlash(rel))
		info, err := os.Stat(src)
		if err != nil {
			return fmt.Errorf("bundle.linux.appimage.files %q: %w", k, err)
		}
		if info.IsDir() {
			err = copyTreeArchive(src, dst)
		} else {
			err = copyFileFollow(src, dst, info.Mode().Perm())
		}
		if err != nil {
			return fmt.Errorf("bundle.linux.appimage.files %q: %w", k, err)
		}
	}
	return nil
}
