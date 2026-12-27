package main

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// synthELF returns a minimal little-endian ELF64 shared object with a dynamic section
// carrying soname, needed and runpath, and extra appended (for path-patching tests).
func synthELF(machine elf.Machine, soname string, needed []string, runpath string, extra string) []byte {
	strtab := []byte{0}
	str := func(s string) uint64 {
		off := uint64(len(strtab))
		strtab = append(strtab, s...)
		strtab = append(strtab, 0)
		return off
	}
	type dyn struct{ tag, val uint64 }
	var dyns []dyn
	for _, n := range needed {
		dyns = append(dyns, dyn{uint64(elf.DT_NEEDED), str(n)})
	}
	if soname != "" {
		dyns = append(dyns, dyn{uint64(elf.DT_SONAME), str(soname)})
	}
	if runpath != "" {
		dyns = append(dyns, dyn{uint64(elf.DT_RUNPATH), str(runpath)})
	}
	dyns = append(dyns, dyn{uint64(elf.DT_NULL), 0})
	shstr := []byte("\x00.dynstr\x00.dynamic\x00.shstrtab\x00.rodata\x00")

	le := binary.LittleEndian
	var body bytes.Buffer
	pad := func() {
		for body.Len()%8 != 0 {
			body.WriteByte(0)
		}
	}
	const ehsize = 64
	dynstrOff := uint64(ehsize)
	body.Write(strtab)
	pad()
	dynOff := uint64(ehsize + body.Len())
	for _, d := range dyns {
		binary.Write(&body, le, d.tag)
		binary.Write(&body, le, d.val)
	}
	shstrOff := uint64(ehsize + body.Len())
	body.Write(shstr)
	rodataOff := uint64(ehsize + body.Len())
	body.WriteString(extra)
	pad()
	shOff := uint64(ehsize + body.Len())

	var out bytes.Buffer
	ident := [16]byte{0x7f, 'E', 'L', 'F', byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)}
	out.Write(ident[:])
	binary.Write(&out, le, uint16(elf.ET_DYN))
	binary.Write(&out, le, uint16(machine))
	binary.Write(&out, le, uint32(elf.EV_CURRENT))
	binary.Write(&out, le, uint64(0))      // entry
	binary.Write(&out, le, uint64(0))      // phoff
	binary.Write(&out, le, shOff)          // shoff
	binary.Write(&out, le, uint32(0))      // flags
	binary.Write(&out, le, uint16(ehsize)) // ehsize
	binary.Write(&out, le, uint16(56))     // phentsize
	binary.Write(&out, le, uint16(0))      // phnum
	binary.Write(&out, le, uint16(64))     // shentsize
	binary.Write(&out, le, uint16(5))      // shnum
	binary.Write(&out, le, uint16(3))      // shstrndx
	out.Write(body.Bytes())
	sh := func(name uint32, typ elf.SectionType, off, size uint64, link uint32, entsize uint64) {
		binary.Write(&out, le, name)
		binary.Write(&out, le, uint32(typ))
		binary.Write(&out, le, uint64(0)) // flags
		binary.Write(&out, le, uint64(0)) // addr
		binary.Write(&out, le, off)
		binary.Write(&out, le, size)
		binary.Write(&out, le, link)
		binary.Write(&out, le, uint32(0)) // info
		binary.Write(&out, le, uint64(1)) // addralign
		binary.Write(&out, le, entsize)
	}
	sh(0, elf.SHT_NULL, 0, 0, 0, 0)
	sh(1, elf.SHT_STRTAB, dynstrOff, uint64(len(strtab)), 0, 0)
	sh(9, elf.SHT_DYNAMIC, dynOff, uint64(16*len(dyns)), 1, 16)
	sh(18, elf.SHT_STRTAB, shstrOff, uint64(len(shstr)), 0, 0)
	sh(28, elf.SHT_PROGBITS, rodataOff, uint64(len(extra)), 0, 0)
	return out.Bytes()
}

type fakeHost struct {
	t    *testing.T
	root string
}

func (f fakeHost) write(rel string, data []byte) {
	f.t.Helper()
	p := filepath.Join(f.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (f fakeHost) lib(rel string, needed ...string) {
	f.write(rel, synthELF(elf.EM_X86_64, filepath.Base(rel), needed, "", ""))
}

func (f fakeHost) symlink(target, rel string) {
	f.t.Helper()
	if err := os.Symlink(target, filepath.Join(f.root, filepath.FromSlash(rel))); err != nil {
		f.t.Fatal(err)
	}
}

// newFakeGTKHost lays out a Debian-style x86_64 sysroot with GTK 3 and WebKitGTK 4.1.
func newFakeGTKHost(t *testing.T) fakeHost {
	f := fakeHost{t, t.TempDir()}
	const L = "usr/lib/x86_64-linux-gnu/"
	f.lib(L + "libc.so.6")
	f.lib(L+"libglib-2.0.so.0", "libc.so.6", "libpcre2-8.so.0")
	f.lib(L+"libpcre2-8.so.0", "libc.so.6")
	f.lib(L+"libgobject-2.0.so.0", "libglib-2.0.so.0", "libffi.so.8")
	f.lib(L+"libffi.so.8", "libc.so.6")
	f.lib(L+"libgio-2.0.so.0", "libgobject-2.0.so.0")
	f.lib(L+"libgdk-3.so.0", "libpango-1.0.so.0", "libX11.so.6")
	f.lib(L+"libgtk-3.so.0", "libgdk-3.so.0", "libpangocairo-1.0.so.0")
	f.lib(L+"libpango-1.0.so.0", "libglib-2.0.so.0")
	f.lib(L+"libpangocairo-1.0.so.0", "libpango-1.0.so.0")
	f.lib(L+"libpangoft2-1.0.so.0", "libpango-1.0.so.0")
	f.symlink("libpangoft2-1.0.so.0", L+"libpangoft2-1.0.so") // a dev symlink, not deployed by name
	f.lib(L + "libX11.so.6")                                  // on the excludelist
	f.lib(L+"libsoup-3.0.so.0", "libgio-2.0.so.0")
	f.lib(L+"libjavascriptcoregtk-4.1.so.0", "libglib-2.0.so.0")
	// WebKit has a private library found through its $ORIGIN RUNPATH.
	f.write(L+"libwebkit2gtk-4.1.so.0", synthELF(elf.EM_X86_64, "libwebkit2gtk-4.1.so.0",
		[]string{"libjavascriptcoregtk-4.1.so.0", "libsoup-3.0.so.0", "libwpe-private.so.1"},
		"$ORIGIN/webkit2gtk-4.1/private", "/usr/lib/x86_64-linux-gnu/webkit2gtk-4.1"))
	f.lib(L+"webkit2gtk-4.1/private/libwpe-private.so.1", "libc.so.6")
	f.write(L+"webkit2gtk-4.1/WebKitWebProcess", synthELF(elf.EM_X86_64, "", []string{"libwebkit2gtk-4.1.so.0"}, "", ""))
	f.write(L+"webkit2gtk-4.1/WebKitNetworkProcess", synthELF(elf.EM_X86_64, "", []string{"libwebkit2gtk-4.1.so.0"}, "", ""))
	f.lib(L+"webkit2gtk-4.1/injected-bundle/libwebkit2gtkinjectedbundle.so", "libwebkit2gtk-4.1.so.0")
	// GTK's module trees and caches.
	f.lib(L+"gtk-3.0/3.0.0/immodules/im-test.so", "libgtk-3.so.0", "libimdep.so.1")
	f.lib(L + "libimdep.so.1")
	f.write(L+"gtk-3.0/3.0.0/immodules.cache", []byte("\"/usr/lib/x86_64-linux-gnu/gtk-3.0/3.0.0/immodules/im-test.so\"\n"))
	f.lib(L+"gdk-pixbuf-2.0/2.10.0/loaders/libpixbufloader-png.so", "libgdk_pixbuf-2.0.so.0")
	f.lib(L+"libgdk_pixbuf-2.0.so.0", "libgio-2.0.so.0")
	f.write(L+"gdk-pixbuf-2.0/2.10.0/loaders.cache", []byte("\"/usr/lib/x86_64-linux-gnu/gdk-pixbuf-2.0/2.10.0/loaders/libpixbufloader-png.so\"\n"))
	f.lib(L+"gio/modules/libgiognutls.so", "libgio-2.0.so.0")
	f.write("usr/share/glib-2.0/schemas/gschemas.compiled", []byte("schemas"))
	// A 32-bit library of the same soname earlier on the search path is skipped.
	f.write("lib/x86_64-linux-gnu/libffi.so.8", synthELF(elf.EM_386, "libffi.so.8", nil, "", ""))
	return f
}

func newFakeAppDir(t *testing.T) string {
	dir := filepath.Join(t.TempDir(), "App.AppDir")
	// The Go binary has no DT_NEEDED (purego), a sidecar links an app-shipped library.
	for rel, data := range map[string][]byte{
		"usr/bin/app":                      synthELF(elf.EM_X86_64, "", nil, "", ""),
		"usr/bin/helper":                   synthELF(elf.EM_X86_64, "", []string{"libapp.so.1", "libc.so.6"}, "$ORIGIN/../lib/app", ""),
		"usr/lib/app/libapp.so.1":          synthELF(elf.EM_X86_64, "libapp.so.1", []string{"libglib-2.0.so.0"}, "", ""),
		"usr/share/applications/a.desktop": []byte("[Desktop Entry]\n"),
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestBundleAppImageLibrariesDeploysGTKAndWebKit(t *testing.T) {
	host := newFakeGTKHost(t)
	appDir := newFakeAppDir(t)
	var warn bytes.Buffer
	hook, err := bundleAppImageLibraries(appDir, "amd64", host.root, appImageBundleOptions{}, &warn)
	if err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(appDir, "usr", "lib")
	for _, name := range []string{
		"libglib-2.0.so.0", "libgobject-2.0.so.0", "libgio-2.0.so.0", "libgdk-3.so.0", "libgtk-3.so.0",
		"libwebkit2gtk-4.1.so.0", "libjavascriptcoregtk-4.1.so.0", "libsoup-3.0.so.0",
		"libpcre2-8.so.0", "libffi.so.8", "libpango-1.0.so.0", "libpangocairo-1.0.so.0", "libpangoft2-1.0.so.0",
		"libwpe-private.so.1", "libimdep.so.1", "libgdk_pixbuf-2.0.so.0",
	} {
		if _, err := os.Stat(filepath.Join(lib, name)); err != nil {
			t.Errorf("%s not deployed: %v", name, err)
		}
	}
	for _, name := range []string{"libc.so.6", "libX11.so.6", "libpangoft2-1.0.so", "libapp.so.1"} {
		if _, err := os.Lstat(filepath.Join(lib, name)); err == nil {
			t.Errorf("%s deployed to usr/lib, want it left out", name)
		}
	}
	if f, err := elf.Open(filepath.Join(lib, "libffi.so.8")); err != nil || f.Machine != elf.EM_X86_64 {
		t.Errorf("libffi.so.8 is not the x86_64 build: %v", err)
	}
	for _, rel := range []string{
		"usr/lib/x86_64-linux-gnu/webkit2gtk-4.1/WebKitWebProcess",
		"usr/lib/x86_64-linux-gnu/webkit2gtk-4.1/WebKitNetworkProcess",
		"usr/lib/x86_64-linux-gnu/webkit2gtk-4.1/injected-bundle/libwebkit2gtkinjectedbundle.so",
		"usr/lib/gtk-3.0/3.0.0/immodules/im-test.so",
		"usr/lib/gdk-pixbuf-2.0/2.10.0/loaders/libpixbufloader-png.so",
		"usr/lib/gio/modules/libgiognutls.so",
		"usr/share/glib-2.0/schemas/gschemas.compiled",
	} {
		if _, err := os.Stat(filepath.Join(appDir, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s missing: %v", rel, err)
		}
	}
	if target, err := os.Readlink(filepath.Join(lib, "im-test.so")); err != nil || target != "gtk-3.0/3.0.0/immodules/im-test.so" {
		t.Errorf("im-test.so link = %q, %v", target, err)
	}
	for rel, want := range map[string]string{
		"gtk-3.0/3.0.0/immodules.cache":       "\"im-test.so\"\n",
		"gdk-pixbuf-2.0/2.10.0/loaders.cache": "\"libpixbufloader-png.so\"\n",
	} {
		data, err := os.ReadFile(filepath.Join(lib, filepath.FromSlash(rel)))
		if err != nil || string(data) != want {
			t.Errorf("%s = %q, %v; want %q", rel, data, err, want)
		}
	}
	webkit, err := os.ReadFile(filepath.Join(lib, "libwebkit2gtk-4.1.so.0"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(webkit, []byte("/usr/lib")) || !bytes.Contains(webkit, []byte("././/lib/x86_64-linux-gnu/webkit2gtk-4.1")) {
		t.Errorf("libwebkit2gtk paths not made relative to $APPDIR/usr")
	}
	for _, want := range []string{"GTK_PATH=", "GTK_IM_MODULE_FILE=", "GDK_PIXBUF_MODULE_FILE=", "GIO_MODULE_DIR=", "GSETTINGS_SCHEMA_DIR="} {
		if !strings.Contains(hook, want) {
			t.Errorf("hook lacks %s:\n%s", want, hook)
		}
	}
	if strings.Contains(hook, "GST_") {
		t.Errorf("GStreamer hook without bundleMediaFramework")
	}
	if warn.Len() != 0 {
		t.Errorf("unexpected warnings: %s", warn.String())
	}
	run := appImageAppRun(hook, "app")
	for _, want := range []string{"#!/bin/sh\n", "export LD_LIBRARY_PATH=\"$APPDIR/usr/lib/:", `cd "$APPDIR/usr"`, `exec "$APPDIR/usr/bin/app" "$@"`} {
		if !strings.Contains(run, want) {
			t.Errorf("AppRun lacks %q", want)
		}
	}
}

func TestBundleAppImageLibrariesMediaFramework(t *testing.T) {
	host := newFakeGTKHost(t)
	host.lib("usr/lib/x86_64-linux-gnu/gstreamer-1.0/libgstplayback.so", "libgstreamer-1.0.so.0")
	host.lib("usr/lib/x86_64-linux-gnu/libgstreamer-1.0.so.0", "libglib-2.0.so.0")
	host.write("usr/lib/x86_64-linux-gnu/gstreamer1.0/gstreamer-1.0/gst-plugin-scanner", synthELF(elf.EM_X86_64, "", []string{"libgstreamer-1.0.so.0"}, "", ""))
	appDir := newFakeAppDir(t)
	hook, err := bundleAppImageLibraries(appDir, "amd64", host.root, appImageBundleOptions{mediaFramework: true}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		"usr/lib/gstreamer-1.0/libgstplayback.so",
		"usr/lib/gstreamer1.0/gstreamer-1.0/gst-plugin-scanner",
		"usr/lib/libgstreamer-1.0.so.0",
	} {
		if _, err := os.Stat(filepath.Join(appDir, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s missing: %v", rel, err)
		}
	}
	if !strings.Contains(hook, `GST_PLUGIN_SYSTEM_PATH_1_0="${APPDIR}/usr/lib/gstreamer-1.0"`) {
		t.Errorf("hook lacks the GStreamer paths:\n%s", hook)
	}

	// Without GStreamer on the host, the option fails rather than shipping without media.
	bare := newFakeGTKHost(t)
	if _, err := bundleAppImageLibraries(newFakeAppDir(t), "amd64", bare.root, appImageBundleOptions{mediaFramework: true}, io.Discard); err == nil || !strings.Contains(err.Error(), "GStreamer") {
		t.Fatalf("err = %v, want a missing-GStreamer error", err)
	}
}

func TestBundleAppImageLibrariesMissingHostLibraries(t *testing.T) {
	host := newFakeGTKHost(t)
	if err := os.Remove(filepath.Join(host.root, "usr/lib/x86_64-linux-gnu/libpcre2-8.so.0")); err != nil {
		t.Fatal(err)
	}
	_, err := bundleAppImageLibraries(newFakeAppDir(t), "amd64", host.root, appImageBundleOptions{}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "libpcre2-8.so.0 is not installed on the build host") {
		t.Fatalf("err = %v", err)
	}

	noWebKit := newFakeGTKHost(t)
	if err := os.Remove(filepath.Join(noWebKit.root, "usr/lib/x86_64-linux-gnu/libwebkit2gtk-4.1.so.0")); err != nil {
		t.Fatal(err)
	}
	_, err = bundleAppImageLibraries(newFakeAppDir(t), "amd64", noWebKit.root, appImageBundleOptions{}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "WebKitGTK is not installed") {
		t.Fatalf("err = %v", err)
	}
}

func TestAppImageExcluded(t *testing.T) {
	for _, n := range []string{"libc.so.6", "libX11.so.6", "libGL.so.1", "ld-linux-x86-64.so.2", "ld-linux-aarch64.so.1"} {
		if !appImageExcluded(n) {
			t.Errorf("%s not excluded", n)
		}
	}
	for _, n := range []string{"libgtk-3.so.0", "libwebkit2gtk-4.1.so.0", "libpcre2-8.so.0"} {
		if appImageExcluded(n) {
			t.Errorf("%s excluded", n)
		}
	}
}

func TestAppImageFileModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permissions")
	}
	root := filepath.Join(t.TempDir(), "App.AppDir")
	lib := filepath.Join(root, "usr", "lib")
	if err := os.MkdirAll(lib, 0o700); err != nil {
		t.Fatal(err)
	}
	run, data := filepath.Join(root, "AppRun"), filepath.Join(lib, "data")
	external := filepath.Join(t.TempDir(), "outside")
	for file, mode := range map[string]os.FileMode{run: 0o700, data: 0o600, external: 0o600} {
		if err := os.WriteFile(file, []byte("test"), mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(external, filepath.Join(lib, "link")); err != nil {
		t.Fatal(err)
	}
	if err := appImageFileModes(root); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]os.FileMode{root: 0o755, lib: 0o755, run: 0o755, data: 0o644, external: 0o600} {
		fi, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s got %o want %o", file, got, want)
		}
	}
}

func TestCopyAppImageFiles(t *testing.T) {
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "data", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, body := range map[string]string{"notes.txt": "n", "data/sub/x.json": "{}"} {
		if err := os.WriteFile(filepath.Join(src, filepath.FromSlash(rel)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	err := copyAppImageFiles(src, root, map[string]string{
		"/usr/share/app/notes.txt": "notes.txt",
		"usr/share/app/data":       "data",
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			rel, _ := filepath.Rel(root, p)
			got = append(got, filepath.ToSlash(rel))
		}
		return err
	})
	slices.Sort(got)
	if want := []string{"usr/share/app/data/sub/x.json", "usr/share/app/notes.txt"}; !slices.Equal(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
	for _, bad := range []string{"../escape", "/", "AppRun", "usr/../../x"} {
		if _, err := appImageFileTarget(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if err := copyAppImageFiles(src, root, map[string]string{"usr/x": "missing"}); err == nil {
		t.Error("missing source accepted")
	}
}

// TestBundleAppImageLibrariesOnHost bundles the build host's real GTK, WebKitGTK and (with
// bundleMediaFramework) GStreamer. CI sets GOURI_REQUIRE_APPIMAGE_HOST on Linux runners
// that have them installed; the self-contained launch is in scripts/installers_smoke.sh.
func TestBundleAppImageLibrariesOnHost(t *testing.T) {
	if os.Getenv("GOURI_REQUIRE_APPIMAGE_HOST") == "" {
		t.Skip("set GOURI_REQUIRE_APPIMAGE_HOST=1 on a Linux host with WebKitGTK and GStreamer")
	}
	appDir := filepath.Join(t.TempDir(), "Host.AppDir")
	bin, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := copyFileFollow(bin, filepath.Join(appDir, "usr", "bin", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	hook, err := bundleAppImageLibraries(appDir, runtime.GOARCH, "/", appImageBundleOptions{mediaFramework: true}, &warn)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("warnings:\n%s", warn.String())
	for _, rel := range []string{"usr/lib/libgtk-3.so.0", "usr/lib/libgstreamer-1.0.so.0", "usr/lib/gstreamer-1.0", "usr/lib/gstreamer1.0/gstreamer-1.0/gst-plugin-scanner"} {
		if _, err := os.Stat(filepath.Join(appDir, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s missing: %v", rel, err)
		}
	}
	if !strings.Contains(hook, "GST_PLUGIN_SCANNER_1_0") {
		t.Errorf("hook lacks GStreamer:\n%s", hook)
	}
	// Every ELF file in the AppDir resolves inside it, or is on the excludelist.
	err = filepath.WalkDir(appDir, func(p string, e os.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		info, ok, err := readELF(p)
		if err != nil || !ok {
			return err
		}
		for _, n := range info.needed {
			if appImageExcluded(n) {
				continue
			}
			if _, err := os.Stat(filepath.Join(appDir, "usr", "lib", n)); err != nil {
				t.Errorf("%s needs %s, which is neither bundled nor excluded", p, n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBundleAppImageTray(t *testing.T) {
	for _, lib := range []string{"libappindicator3", "libayatana-appindicator3"} {
		host := newFakeGTKHost(t)
		appDir := newFakeAppDir(t)
		opts := appImageBundleOptions{trayLibrary: lib}
		host.lib("usr/lib/x86_64-linux-gnu/"+lib+".so.1", "libindicator-dep.so.1")
		host.lib("usr/lib/x86_64-linux-gnu/libindicator-dep.so.1")
		if _, err := bundleAppImageLibraries(appDir, "amd64", host.root, opts, io.Discard); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{lib + ".so.1", "libindicator-dep.so.1"} {
			if _, err := os.Stat(filepath.Join(appDir, "usr", "lib", name)); err != nil {
				t.Fatal(err)
			}
		}
	}
}
