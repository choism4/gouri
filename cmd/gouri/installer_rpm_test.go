package main

import (
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

type parsedRPMHeader struct {
	raw  []byte
	tags map[uint32]parsedRPMTag
}

type parsedRPMTag struct {
	typ, count uint32
	data       []byte // from the entry's offset to the end of the store
}

func (h parsedRPMHeader) strings(t *testing.T, tag uint32) []string {
	t.Helper()
	e, ok := h.tags[tag]
	if !ok {
		t.Fatalf("tag %d missing", tag)
	}
	parts := strings.SplitN(string(e.data), "\x00", int(e.count)+1)
	return parts[:e.count]
}

func (h parsedRPMHeader) str(t *testing.T, tag uint32) string {
	t.Helper()
	return h.strings(t, tag)[0]
}

func (h parsedRPMHeader) ints(t *testing.T, tag uint32) []uint32 {
	t.Helper()
	e, ok := h.tags[tag]
	if !ok {
		t.Fatalf("tag %d missing", tag)
	}
	out := make([]uint32, e.count)
	for i := range out {
		switch e.typ {
		case rpmTypeInt32:
			out[i] = binary.BigEndian.Uint32(e.data[4*i:])
		case rpmTypeInt16:
			out[i] = uint32(binary.BigEndian.Uint16(e.data[2*i:]))
		default:
			t.Fatalf("tag %d has type %d", tag, e.typ)
		}
	}
	return out
}

// parseRPMHeader reads one header structure and checks its region trailer and alignment.
func parseRPMHeader(t *testing.T, data []byte, regionTag uint32) (parsedRPMHeader, int) {
	t.Helper()
	if !bytes.HasPrefix(data, []byte{0x8e, 0xad, 0xe8, 0x01, 0, 0, 0, 0}) {
		t.Fatalf("bad header magic % x", data[:8])
	}
	n := int(binary.BigEndian.Uint32(data[8:]))
	size := int(binary.BigEndian.Uint32(data[12:]))
	index := data[16 : 16+16*n]
	store := data[16+16*n : 16+16*n+size]
	h := parsedRPMHeader{raw: data[:16+16*n+size], tags: map[uint32]parsedRPMTag{}}
	var prev uint32
	for i := 0; i < n; i++ {
		e := index[16*i:]
		tag, typ := binary.BigEndian.Uint32(e), binary.BigEndian.Uint32(e[4:])
		off, count := int(int32(binary.BigEndian.Uint32(e[8:]))), binary.BigEndian.Uint32(e[12:])
		if i == 0 {
			if tag != regionTag || typ != rpmTypeBin || count != 16 || off != size-16 {
				t.Fatalf("region entry = %d %d %d %d", tag, typ, off, count)
			}
			trailer := store[off:]
			if binary.BigEndian.Uint32(trailer) != regionTag || int32(binary.BigEndian.Uint32(trailer[8:])) != int32(-16*n) {
				t.Fatalf("region trailer = % x", trailer)
			}
			continue
		}
		if tag <= prev {
			t.Fatalf("tags not sorted: %d after %d", tag, prev)
		}
		prev = tag
		if (typ == rpmTypeInt32 && off%4 != 0) || (typ == rpmTypeInt16 && off%2 != 0) {
			t.Fatalf("tag %d misaligned at %d", tag, off)
		}
		h.tags[tag] = parsedRPMTag{typ: typ, count: count, data: store[off:]}
	}
	return h, 16 + 16*n + size
}

type cpioFile struct {
	mode uint32
	data []byte
}

func readCpioNewc(t *testing.T, data []byte) map[string]cpioFile {
	t.Helper()
	out := map[string]cpioFile{}
	for {
		if string(data[:6]) != "070701" {
			t.Fatalf("bad cpio magic %q", data[:6])
		}
		field := func(i int) uint32 {
			v, err := strconv.ParseUint(string(data[6+8*i:14+8*i]), 16, 32)
			if err != nil {
				t.Fatal(err)
			}
			return uint32(v)
		}
		mode, size, nameSize := field(1), int(field(6)), int(field(11))
		name := string(data[110 : 110+nameSize-1])
		off := (110 + nameSize + 3) &^ 3
		if name == "TRAILER!!!" {
			return out
		}
		out[name] = cpioFile{mode: mode, data: data[off : off+size]}
		data = data[(off+size+3)&^3:]
	}
}

func TestBuildRpm(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1700000000")
	t.Setenv("TAURI_SIGNING_RPM_KEY", "")
	appDir, app := newInstallerFixture(t, "demo-app", "libx.so")
	cfg := installerTestConfig()
	cfg.Version = "1.2.3-beta-1+build-7"
	cfg.Bundle.License = "MIT"
	cfg.Bundle.Publisher = "Example Co"
	writeTestFile(t, filepath.Join(appDir, "extra", "conf", "a.conf"), "a=1")
	writeTestFile(t, filepath.Join(appDir, "post.sh"), "echo installed\n")
	writeTestFile(t, filepath.Join(appDir, "desktop.hbs"), "[Desktop Entry]\nName={{name}}\n{{#if comment}}\nComment={{comment}}\n{{/if}}\nExec={{exec}}{{exec_arg}}\nType=Application\n")
	cfg.Bundle.Linux = &core.LinuxBundleConfig{Rpm: &core.RpmConfig{
		Depends:           []string{"libfoo >= 1.2", "(bar or baz)"},
		Recommends:        []string{"qux"},
		Provides:          []string{"demo-virtual"},
		Conflicts:         []string{"old-demo < 1.0"},
		Obsoletes:         []string{"demo-legacy"},
		Release:           "3",
		Epoch:             2,
		Files:             map[string]string{"/etc/demo/main.conf": "extra/conf/a.conf", "/usr/share/demo-extra": "extra"},
		DesktopTemplate:   "desktop.hbs",
		PostInstallScript: "post.sh",
	}}
	rpmPath, err := buildRpm(appDir, t.TempDir(), cfg, app, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(rpmPath) != "Demo App-1.2.3-beta-1+build-7-3.x86_64.rpm" {
		t.Fatalf("rpm name = %s", filepath.Base(rpmPath))
	}
	raw, err := os.ReadFile(rpmPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, []byte{0xed, 0xab, 0xee, 0xdb, 3, 0}) || string(raw[10:18]) != "demo-app" {
		t.Fatalf("bad lead % x", raw[:20])
	}
	sig, sigLen := parseRPMHeader(t, raw[96:], rpmTagHeaderSignatures)
	sigLen = (sigLen + 7) &^ 7
	hdr, hdrLen := parseRPMHeader(t, raw[96+sigLen:], rpmTagHeaderImmutable)
	headerBytes := raw[96+sigLen : 96+sigLen+hdrLen]
	payload := raw[96+sigLen+hdrLen:]

	sum1, sum256 := sha1.Sum(headerBytes), sha256.Sum256(headerBytes)
	if sig.str(t, rpmSigTagSHA1) != hex.EncodeToString(sum1[:]) || sig.str(t, rpmSigTagSHA256) != hex.EncodeToString(sum256[:]) {
		t.Error("header digests in the signature header do not match")
	}
	md := md5.Sum(raw[96+sigLen:])
	if !bytes.Equal(sig.tags[rpmSigTagMD5].data[:16], md[:]) || sig.ints(t, rpmSigTagSize)[0] != uint32(len(raw)-96-sigLen) {
		t.Error("MD5 or size of header+payload is wrong")
	}

	for tag, want := range map[uint32]string{
		rpmTagName: "demo-app", rpmTagVersion: "1.2.3~beta.1+build.7", rpmTagRelease: "3", rpmTagArch: "x86_64",
		rpmTagOS: "linux", rpmTagLicense: "MIT", rpmTagURL: "https://example.com/demo", rpmTagSummary: "A demo",
		rpmTagDescription: "Line one\n\nLine two", rpmTagVendor: "Example Co", rpmTagPayloadCompressor: "gzip",
		rpmTagPayloadFlags: "6", rpmTagPayloadFormat: "cpio", rpmTagSourceRPM: "(none)", rpmTagPostIn: "echo installed\n",
		rpmTagPostInProg: "/bin/sh",
	} {
		if got := hdr.str(t, tag); got != want {
			t.Errorf("tag %d = %q, want %q", tag, got, want)
		}
	}
	if hdr.ints(t, rpmTagEpoch)[0] != 2 || hdr.ints(t, rpmTagBuildTime)[0] != 1700000000 {
		t.Error("epoch or build time")
	}
	deps := func(nameTag, versionTag, flagsTag uint32) string {
		names, versions, flags := hdr.strings(t, nameTag), hdr.strings(t, versionTag), hdr.ints(t, flagsTag)
		var out []string
		for i := range names {
			out = append(out, names[i]+" "+strconv.Itoa(int(flags[i]))+" "+versions[i])
		}
		return strings.Join(out, "\n")
	}
	requires := deps(rpmTagRequireName, rpmTagRequireVersion, rpmTagRequireFlags)
	for _, want := range []string{
		"(bar or baz) 0 ", "/bin/sh 1280 ", "libfoo 12 1.2", "libgtk-3.so.0()(64bit) 0 ", "libwebkit2gtk-4.1.so.0()(64bit) 0 ",
		"rpmlib(CompressedFileNames) 16777226 3.0.4-1", "rpmlib(RichDependencies) 16777226 4.12.0-1",
	} {
		if !strings.Contains(requires+"\n", want+"\n") {
			t.Errorf("requires lack %q:\n%s", want, requires)
		}
	}
	if got := deps(rpmTagProvideName, rpmTagProvideVersion, rpmTagProvideFlags); got != "demo-app 8 2:1.2.3~beta.1+build.7-3\ndemo-app(x86-64) 8 2:1.2.3~beta.1+build.7-3\ndemo-virtual 0 " {
		t.Errorf("provides:\n%s", got)
	}
	if got := deps(rpmTagConflictName, rpmTagConflictVersion, rpmTagConflictFlags); got != "old-demo 2 1.0" {
		t.Errorf("conflicts: %s", got)
	}
	if got := deps(rpmTagRecommendName, rpmTagRecommendVersion, rpmTagRecommendFlags); got != "qux 0 " {
		t.Errorf("recommends: %s", got)
	}

	gz, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	archive, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	payloadSum, archiveSum := sha256.Sum256(payload), sha256.Sum256(archive)
	if hdr.str(t, rpmTagPayloadSHA256) != hex.EncodeToString(payloadSum[:]) || hdr.str(t, rpmTagPayloadSHA256Alt) != hex.EncodeToString(archiveSum[:]) {
		t.Error("payload digests do not match")
	}
	if sig.ints(t, rpmSigTagPayloadSize)[0] != uint32(len(archive)) {
		t.Error("payload size")
	}
	cpio := readCpioNewc(t, archive)
	for name, mode := range map[string]uint32{
		"./usr/bin/demo-app":                                  0o100755,
		"./usr/lib/Demo App":                                  0o40755,
		"./usr/lib/Demo App/assets/data":                      0o40755,
		"./usr/lib/Demo App/assets/data/a$b.txt":              0o100644,
		"./usr/lib/demo-app":                                  0o40755,
		"./usr/lib/demo-app/libx.so":                          0o100755,
		"./usr/share/applications/Demo App.desktop":           0o100644,
		"./usr/share/icons/hicolor/128x128/apps/demo-app.png": 0o100644,
		"./etc/demo/main.conf":                                0o100644,
		"./usr/share/demo-extra":                              0o40755,
		"./usr/share/demo-extra/conf/a.conf":                  0o100644,
	} {
		f, ok := cpio[name]
		if !ok {
			t.Errorf("payload lacks %s", name)
			continue
		}
		if f.mode != mode {
			t.Errorf("%s mode = %o, want %o", name, f.mode, mode)
		}
	}
	if string(cpio["./etc/demo/main.conf"].data) != "a=1" {
		t.Error("files entry content")
	}
	if got := string(cpio["./usr/share/applications/Demo App.desktop"].data); got != "[Desktop Entry]\nName=Demo App\nComment=A demo\nExec=demo-app\nType=Application\n" {
		t.Errorf("desktop entry from desktopTemplate:\n%q", got)
	}

	// The header's file list must describe the payload exactly.
	baseNames, dirNames, dirIdx := hdr.strings(t, rpmTagBaseNames), hdr.strings(t, rpmTagDirNames), hdr.ints(t, rpmTagDirIndexes)
	digests, sizes, modes := hdr.strings(t, rpmTagFileDigests), hdr.ints(t, rpmTagFileSizes), hdr.ints(t, rpmTagFileModes)
	if len(baseNames) != len(cpio) {
		t.Fatalf("%d header files, %d payload files", len(baseNames), len(cpio))
	}
	var total uint32
	for i, b := range baseNames {
		name := "." + dirNames[dirIdx[i]] + b
		f, ok := cpio[name]
		if !ok {
			t.Errorf("header lists %s, not in the payload", name)
			continue
		}
		if modes[i] != f.mode&0xffff || sizes[i] != uint32(len(f.data)) {
			t.Errorf("%s: header mode/size %o/%d, payload %o/%d", name, modes[i], sizes[i], f.mode, len(f.data))
		}
		want := ""
		if f.mode&0o170000 == 0o100000 {
			s := sha256.Sum256(f.data)
			want = hex.EncodeToString(s[:])
		}
		if digests[i] != want {
			t.Errorf("%s digest %q, want %q", name, digests[i], want)
		}
		total += sizes[i]
	}
	if hdr.ints(t, rpmTagSize)[0] != total {
		t.Error("SIZE is not the sum of the file sizes")
	}

	// rpm itself (Fedora/RHEL hosts, Debian with the rpm package, CI) must accept it.
	rpmBin, err := exec.LookPath("rpm")
	if err != nil {
		t.Log("rpm not installed; skipping the rpm CLI checks")
		return
	}
	dbDir := t.TempDir()
	for _, args := range [][]string{{"-qip"}, {"-qlvp"}, {"-qp", "--requires"}, {"-qp", "--provides"}, {"-qp", "--scripts"}, {"-K"}, {"--checksig", "-v"}} {
		cmd := exec.Command(rpmBin, append(append([]string{"--dbpath", dbDir}, args...), rpmPath)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("rpm %v: %v\n%s", args, err, out)
		}
		t.Logf("rpm %v:\n%s", args, out)
		if args[0] == "-K" && (!strings.Contains(string(out), "digests") || strings.Contains(string(out), "NOT OK")) {
			t.Fatalf("rpm -K: %s", out)
		}
	}
	out, err := exec.Command(rpmBin, "--dbpath", dbDir, "-qp", "--qf", "%{NAME} %{EPOCH} %{VERSION} %{RELEASE} %{ARCH} %{LICENSE}", rpmPath).CombinedOutput()
	if err != nil || string(out) != "demo-app 2 1.2.3~beta.1+build.7 3 x86_64 MIT" {
		t.Fatalf("rpm --qf: %v %q", err, out)
	}

	// As root (containers), install into a scratch root and erase again: every file must
	// land and the package must own, and so remove, the directories it creates.
	if os.Geteuid() != 0 {
		return
	}
	root := t.TempDir()
	rpmRoot := func(args ...string) string {
		out, err := exec.Command(rpmBin, append([]string{"--root", root}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("rpm %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	rpmRoot("-i", "--ignorearch", "--nodeps", "--noscripts", rpmPath)
	for _, p := range []string{"usr/bin/demo-app", "usr/lib/Demo App/assets/data/a$b.txt", "usr/lib/demo-app/libx.so", "etc/demo/main.conf", "usr/share/demo-extra/conf/a.conf"} {
		if _, err := os.Stat(filepath.Join(root, p)); err != nil {
			t.Errorf("installed tree lacks %s: %v", p, err)
		}
	}
	rpmRoot("-V", "--nodeps", "demo-app")
	rpmRoot("-e", "--nodeps", "--noscripts", "demo-app")
	for _, p := range []string{"usr/bin/demo-app", "usr/lib/Demo App", "usr/lib/demo-app", "usr/share/demo-extra", "usr/share/applications/Demo App.desktop"} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			t.Errorf("%s left after rpm -e", p)
		}
	}
}

func TestBuildRpmCompressionAndSigning(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1700000000")
	rpmBin, err := exec.LookPath("rpm")
	if err != nil {
		t.Skip("rpm not installed")
	}
	appDir, app := newInstallerFixture(t, "demo-app", "libx.so")
	cases := []*core.RpmCompression{{Type: "none"}, {Type: "gzip", Level: intPtr(42)}}
	for _, tool := range []string{"zstd", "xz", "bzip2"} {
		if _, err := exec.LookPath(tool); err == nil {
			cases = append(cases, &core.RpmCompression{Type: tool, Level: intPtr(3)})
		}
	}
	gpg, gpgErr := exec.LookPath("gpg")
	var key, pubFile string
	if gpgErr == nil {
		home := t.TempDir()
		run := func(args ...string) []byte {
			out, err := exec.Command(gpg, append([]string{"--homedir", home, "--batch", "--pinentry-mode", "loopback", "--passphrase", "pw"}, args...)...).CombinedOutput()
			if err != nil {
				t.Fatalf("gpg %v: %v\n%s", args, err, out)
			}
			return out
		}
		run("--quick-gen-key", "Rpm Test <rpm@example.com>", "rsa2048", "sign", "never")
		key = string(run("--armor", "--export-secret-keys"))
		pubFile = filepath.Join(home, "pub.asc")
		if err := os.WriteFile(pubFile, run("--armor", "--export"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = exec.Command("gpgconf", "--homedir", home, "--kill", "all").Run() })
	}
	for _, c := range cases {
		t.Run(c.Type, func(t *testing.T) {
			cfg := installerTestConfig()
			cfg.Bundle.Linux = &core.LinuxBundleConfig{Rpm: &core.RpmConfig{Compression: c}}
			signed := key != "" && c.Type == "gzip"
			if signed {
				t.Setenv("TAURI_SIGNING_RPM_KEY", key)
				t.Setenv("TAURI_SIGNING_RPM_KEY_PASSPHRASE", "pw")
			} else {
				t.Setenv("TAURI_SIGNING_RPM_KEY", "")
			}
			p, err := buildRpm(appDir, t.TempDir(), cfg, app, "arm64")
			if err != nil {
				t.Fatal(err)
			}
			dbDir := t.TempDir()
			if signed {
				if out, err := exec.Command(rpmBin, "--dbpath", dbDir, "--import", pubFile).CombinedOutput(); err != nil {
					t.Fatalf("rpm --import: %v\n%s", err, out)
				}
			}
			out, err := exec.Command(rpmBin, "--dbpath", dbDir, "-Kv", p).CombinedOutput()
			if err != nil || strings.Contains(string(out), "NOT OK") || strings.Contains(string(out), "BAD") {
				t.Fatalf("rpm -Kv: %v\n%s", err, out)
			}
			if signed && !strings.Contains(strings.ToLower(string(out)), "signature, key id") {
				t.Fatalf("rpm -Kv shows no verified signature:\n%s", out)
			}
			// Unpack with rpm2cpio when present: the compressed payload must decode.
			if r2c, err := exec.LookPath("rpm2cpio"); err == nil {
				out, err := exec.Command(r2c, p).Output()
				if err != nil || !bytes.HasPrefix(out, []byte("070701")) {
					t.Fatalf("rpm2cpio: %v", err)
				}
			}
			t.Logf("%s:\n%s", c.Type, out)
		})
	}
}

func intPtr(v int) *int { return &v }

func TestRpmVersionAndDeps(t *testing.T) {
	for in, want := range map[string]string{
		"1.0.0": "1.0.0", "1.0.0-alpha": "1.0.0~alpha", "1.0.0-rc-1": "1.0.0~rc.1",
		"0.1.11-nightly.20261019.2": "0.1.11~nightly.20261019.2", "1.0.0+build-5": "1.0.0+build.5",
		"1.0.0-beta+exp.sha.5114f85": "1.0.0~beta+exp.sha.5114f85", "2024.1": "2024.1",
	} {
		if got := rpmVersion(in); got != want {
			t.Errorf("rpmVersion(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]rpmDep{
		"foo":             {name: "foo"},
		"foo >= 1.2-3":    {name: "foo", version: "1.2-3", flags: rpmSenseGreater | rpmSenseEqual},
		"foo = 1":         {name: "foo", version: "1", flags: rpmSenseEqual},
		"(a if b else c)": {name: "(a if b else c)"},
	} {
		if got, err := parseRpmDep(in); err != nil || got != want {
			t.Errorf("parseRpmDep(%q) = %+v, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "foo >=", "foo ~ 1", "(open", "a\nb"} {
		if _, err := parseRpmDep(bad); err == nil {
			t.Errorf("parseRpmDep(%q) accepted", bad)
		}
	}
	for _, c := range []struct {
		in    *core.RpmCompression
		kind  string
		level int
	}{
		{nil, "gzip", 6}, {&core.RpmCompression{Type: "gzip"}, "gzip", 9}, {&core.RpmCompression{Type: "zstd", Level: intPtr(99)}, "zstd", 22},
		{&core.RpmCompression{Type: "bzip2", Level: intPtr(0)}, "bzip2", 1}, {&core.RpmCompression{Type: "none"}, "none", 0},
	} {
		kind, level, err := rpmCompression(core.RpmConfig{Compression: c.in})
		if err != nil || kind != c.kind || level != c.level {
			t.Errorf("rpmCompression(%+v) = %s %d %v", c.in, kind, level, err)
		}
	}
	if _, _, err := rpmCompression(core.RpmConfig{Compression: &core.RpmCompression{Type: "lz4"}}); err == nil {
		t.Error("unknown compression accepted")
	}

	cfg := installerTestConfig()
	for _, bad := range []func(*core.Config){
		func(c *core.Config) { c.Version = "1.0-1" },
		func(c *core.Config) { c.Bundle.Linux = &core.LinuxBundleConfig{Rpm: &core.RpmConfig{Release: "1-2"}} },
		func(c *core.Config) {
			c.Bundle.Linux = &core.LinuxBundleConfig{Rpm: &core.RpmConfig{Depends: []string{"a b"}}}
		},
		func(c *core.Config) {
			c.Bundle.Linux = &core.LinuxBundleConfig{Rpm: &core.RpmConfig{Files: map[string]string{"etc/x": "x"}}}
		},
	} {
		c := cfg
		bad(&c)
		if err := validateRpmConfig(c); err == nil {
			t.Errorf("validateRpmConfig accepted %+v", c.Bundle.Linux)
		}
		if _, err := resolveInstallerTargets(c, "rpm", false, "linux"); err == nil {
			t.Error("resolveInstallerTargets must run the rpm checks")
		}
	}
}

func TestRenderHandlebars(t *testing.T) {
	vars := map[string]string{"a": "A", "empty": "", "x": "X"}
	for tpl, want := range map[string]string{
		tauriMainDesktopTemplate:                             "",
		"{{a}}-{{{x}}}":                                      "A-X",
		"{{#if a}}\nyes\n{{else}}\nno\n{{/if}}\nend\n":       "yes\nend\n",
		"{{#unless empty}}u{{/unless}}{{#if empty}}e{{/if}}": "u",
		"  {{#if a}}  \nin\n  {{/if}}\n":                     "in\n",
		"{{! comment }}x{{#if a}}{{x}}{{/if}}":               "xX",
	} {
		if tpl == tauriMainDesktopTemplate {
			continue
		}
		got, err := renderHandlebars(tpl, vars)
		if err != nil || got != want {
			t.Errorf("render(%q) = %q, %v; want %q", tpl, got, err, want)
		}
	}
	for _, bad := range []string{"{{nope}}", "{{#each a}}{{/each}}", "{{#if a}}", "{{/if}}", "{{a", "{{#if a}}{{else}}{{else}}{{/if}}"} {
		if _, err := renderHandlebars(bad, vars); err == nil {
			t.Errorf("render(%q) accepted", bad)
		}
	}

	cfg := installerTestConfig()
	cfg.Plugins = &core.PluginsConfig{Other: map[string]json.RawMessage{"deep-link": json.RawMessage(`{"desktop":{"schemes":["demo","demo-alt"]}}`)}}
	got, err := installedDesktopEntry(t.TempDir(), cfg, "demo app", "")
	if err != nil {
		t.Fatal(err)
	}
	want := "[Desktop Entry]\nCategories=Utility;\nComment=A demo\nExec=\"demo app\" %U\nStartupWMClass=\"demo app\"\nIcon=demo app\nName=Demo App\nTerminal=false\nType=Application\nMimeType=x-scheme-handler/demo;x-scheme-handler/demo-alt\n"
	if got != want {
		t.Errorf("desktop entry:\n%q\nwant\n%q", got, want)
	}
	cfg.Bundle.ShortDescription = ""
	cfg.Plugins = &core.PluginsConfig{Other: map[string]json.RawMessage{"deep-link": json.RawMessage(`{"desktop":[{"schemes":["one"]},{"schemes":["two"]}]}`)}}
	got, err = installedDesktopEntry(t.TempDir(), cfg, "demo", "")
	if err != nil || strings.Contains(got, "Comment=") || !strings.Contains(got, "MimeType=x-scheme-handler/one;x-scheme-handler/two\n") {
		t.Errorf("list form / no comment: %q %v", got, err)
	}
}
