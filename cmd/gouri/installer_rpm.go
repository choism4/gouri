package main

import (
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// The .rpm writer follows the RPM v4 package format that tauri-bundler emits through the rpm
// crate: a lead, a signature header, the immutable main header and a cpio (newc) payload
// with "./"-prefixed names. Digests use the standard library; payload compressors other
// than gzip run the system's zstd, xz or bzip2; signing runs gpg.

// rpmArch is tauri-bundler's RPM architecture name for goarch.
func rpmArch(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "x86_64", nil
	case "386":
		return "i386", nil
	case "arm64":
		return "aarch64", nil
	case "arm":
		return "armhfp", nil
	case "riscv64":
		return "riscv64", nil
	}
	return "", fmt.Errorf(".rpm packages are not built for GOARCH=%s", goarch)
}

// rpmISA is rpm's %_isa suffix for arch, used for the name(isa) provide.
func rpmISA(arch string) string {
	switch arch {
	case "x86_64":
		return "x86-64"
	case "i386":
		return "x86-32"
	case "aarch64":
		return "aarch-64"
	case "riscv64":
		return "riscv-64"
	}
	return ""
}

var semverPattern = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*)(?:\.(?:0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*))*))?(?:\+([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$`)

// rpmVersion is tauri-bundler's to_rpm_version: a SemVer pre-release becomes "~pre" and
// build metadata "+build" (hyphens in either become dots); anything else is unchanged.
func rpmVersion(version string) string {
	m := semverPattern.FindStringSubmatch(version)
	if m == nil || (m[4] == "" && m[5] == "") {
		return version
	}
	out := m[1] + "." + m[2] + "." + m[3]
	if m[4] != "" {
		out += "~" + strings.ReplaceAll(m[4], "-", ".")
	}
	if m[5] != "" {
		out += "+" + strings.ReplaceAll(m[5], "-", ".")
	}
	return out
}

// rpmConfig returns bundle.linux.rpm, or the zero value.
func rpmConfig(cfg core.Config) core.RpmConfig {
	if cfg.Bundle.Linux != nil && cfg.Bundle.Linux.Rpm != nil {
		return *cfg.Bundle.Linux.Rpm
	}
	return core.RpmConfig{}
}

// rpmRelease is bundle.linux.rpm.release, "1" when empty.
func rpmRelease(rc core.RpmConfig) string {
	if r := strings.TrimSpace(rc.Release); r != "" {
		return r
	}
	return "1"
}

// RPM dependency flags (rpmds.h).
const (
	rpmSenseLess         = 1 << 1
	rpmSenseGreater      = 1 << 2
	rpmSenseEqual        = 1 << 3
	rpmSenseInterp       = 1 << 8
	rpmSenseScriptPre    = 1 << 9
	rpmSenseScriptPost   = 1 << 10
	rpmSenseScriptPreun  = 1 << 11
	rpmSenseScriptPostun = 1 << 12
	rpmSenseRpmlib       = 1 << 24
)

type rpmDep struct {
	name    string
	version string
	flags   uint32
}

var rpmDepOps = map[string]uint32{
	"=": rpmSenseEqual, "==": rpmSenseEqual, "<": rpmSenseLess, ">": rpmSenseGreater,
	"<=": rpmSenseLess | rpmSenseEqual, "=<": rpmSenseLess | rpmSenseEqual,
	">=": rpmSenseGreater | rpmSenseEqual, "=>": rpmSenseGreater | rpmSenseEqual,
}

// parseRpmDep reads one dependency: a name, "name op version", or a rich dependency in
// parentheses (passed to rpm verbatim). tauri-bundler sends the whole string as the name,
// which rpm can only match for a bare name.
func parseRpmDep(s string, imported bool) (rpmDep, error) {
	if !imported {
		s = strings.TrimSpace(s)
	}
	if strings.TrimSpace(s) == "" {
		return rpmDep{}, errors.New("empty dependency")
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return rpmDep{}, fmt.Errorf("dependency %q contains a control character", s)
		}
	}
	if imported {
		// tauri-bundler uses Dependency::any even for "name >= version".
		return rpmDep{name: s}, nil
	}
	if strings.HasPrefix(s, "(") {
		if !strings.HasSuffix(s, ")") {
			return rpmDep{}, fmt.Errorf("rich dependency %q is not closed", s)
		}
		return rpmDep{name: s}, nil
	}
	f := strings.Fields(s)
	switch len(f) {
	case 1:
		return rpmDep{name: f[0]}, nil
	case 3:
		op, ok := rpmDepOps[f[1]]
		if !ok {
			return rpmDep{}, fmt.Errorf("dependency %q: unknown operator %q (use =, <, >, <= or >=)", s, f[1])
		}
		return rpmDep{name: f[0], version: f[2], flags: op}, nil
	}
	return rpmDep{}, fmt.Errorf("dependency %q is not \"name\", \"name op version\" or a rich dependency in parentheses", s)
}

// defaultRpmRequires are the sonames Gouri's Linux backend loads (WebKitGTK 4.1 and GTK 3),
// the requirements tauri-cli adds to every .rpm, with the ()(64bit) mark on 64-bit targets.
func defaultRpmRequires(cfg core.Config, goarch string) []string {
	var libs []string
	if lib := linuxTrayLibrary(cfg, goarch); lib != "" {
		libs = append(libs, lib+".so.1")
	}
	libs = append(libs, "libwebkit2gtk-4.1.so.0", "libgtk-3.so.0")
	switch goarch {
	case "amd64", "arm64", "riscv64":
		for i := range libs {
			libs[i] += "()(64bit)"
		}
	}
	return libs
}

// validateRpmConfig checks bundle.linux.rpm before the build compiles anything.
func validateRpmConfig(cfg core.Config) error {
	rc := rpmConfig(cfg)
	if v := rpmVersion(cfg.Version); strings.ContainsAny(v, "- \t") || v == "" {
		return fmt.Errorf("version %q cannot be an RPM version (it must be SemVer or contain no hyphen or space)", cfg.Version)
	}
	if r := rpmRelease(rc); strings.ContainsAny(r, "- \t\r\n") {
		return fmt.Errorf("bundle.linux.rpm.release %q cannot contain a hyphen or whitespace", rc.Release)
	}
	if len(debPackageName(cfg.ProductName)) < 2 {
		return fmt.Errorf("productName %q gives the RPM package name %q; it needs at least two letters or digits", cfg.ProductName, debPackageName(cfg.ProductName))
	}
	for field, list := range map[string][]string{"depends": rc.Depends, "recommends": rc.Recommends, "provides": rc.Provides, "conflicts": rc.Conflicts, "obsoletes": rc.Obsoletes} {
		for _, d := range list {
			if _, err := parseRpmDep(d, cfg.Build.CargoPackageName != ""); err != nil {
				return fmt.Errorf("bundle.linux.rpm.%s: %w", field, err)
			}
		}
	}
	for dest := range rc.Files {
		if !strings.HasPrefix(dest, "/") || path.Clean(dest) == "/" {
			return fmt.Errorf("bundle.linux.rpm.files key %q must be an absolute path below /", dest)
		}
	}
	if _, _, err := rpmCompression(rc); err != nil {
		return err
	}
	for _, f := range []string{cfg.Bundle.License, cfg.Bundle.Homepage, cfg.Bundle.ShortDescription} {
		if strings.ContainsAny(f, "\x00") {
			return errors.New("bundle metadata cannot contain NUL characters")
		}
	}
	return nil
}

// rpmCompression resolves bundle.linux.rpm.compression to the payload compressor name and
// level, clamped to the algorithm's range like tauri-bundler (default gzip 6).
func rpmCompression(rc core.RpmConfig) (string, int, error) {
	c := rc.Compression
	if c == nil {
		return core.RpmCompressionGzip, 6, nil
	}
	var lo, hi, def int
	switch c.Type {
	case core.RpmCompressionNone:
		return core.RpmCompressionNone, 0, nil
	case core.RpmCompressionGzip:
		lo, hi, def = 0, 9, 9
	case core.RpmCompressionXz:
		lo, hi, def = 0, 9, 9
	case core.RpmCompressionBzip2:
		lo, hi, def = 1, 9, 9
	case core.RpmCompressionZstd:
		lo, hi, def = -131072, 22, 19
	default:
		return "", 0, fmt.Errorf("bundle.linux.rpm.compression.type %q is invalid (gzip, zstd, xz, bzip2 or none)", c.Type)
	}
	level := def
	if c.Level != nil {
		level = min(max(*c.Level, lo), hi)
	}
	return c.Type, level, nil
}

// rpmFile is one payload entry: a regular file, a directory or a symlink.
type rpmFile struct {
	path string // absolute, slash-separated, without a trailing slash
	src  string
	data []byte
	mode uint32 // permission bits
	dir  bool
}

func (f rpmFile) open() (io.ReadCloser, int64, error) {
	return linuxTreeFile{src: f.src, data: f.data}.open()
}

// rpmPayloadFiles starts with the shared Linux install tree. The Rust
// bundler owns the top resource directory and adds only regular files
// from custom source trees. Native projects also own intermediate directories.
func rpmPayloadFiles(appDir string, cfg core.Config, app builtApp, rc core.RpmConfig) ([]rpmFile, error) {
	tree, err := linuxInstallTree(appDir, cfg, app, rc.DesktopTemplate)
	if err != nil {
		return nil, err
	}
	imported := cfg.Build.CargoPackageName != ""
	byPath := map[string]rpmFile{}
	owned := map[string]bool{}
	ownBelow := func(root, p string) {
		for d := path.Dir(p); d != root && strings.HasPrefix(d, root+"/"); d = path.Dir(d) {
			owned[d] = true
		}
		owned[root] = true
	}
	resRoot := "/usr/lib/" + cfg.ProductName
	libRoot := "/usr/lib/" + app.binaryName
	for _, f := range tree {
		p := "/" + f.rel
		mode := uint32(f.mode)
		if imported && runtime.GOOS != "windows" {
			// rpm::FileOptions inherits the source permissions. Use the
			// generated launcher as the mode source for the installed entry.
			src := f.src
			if src == "" && f.rel == linuxDesktopFileRel(cfg) {
				src = filepath.Join(app.dir, app.binaryName+".desktop")
			}
			info, err := os.Stat(src)
			if err != nil {
				return nil, fmt.Errorf("permissions of %s: %w", p, err)
			}
			mode = uint32(info.Mode().Perm())
		}
		byPath[p] = rpmFile{path: p, src: f.src, data: f.data, mode: mode}
		for _, root := range []string{resRoot, libRoot} {
			if strings.HasPrefix(p, root+"/") {
				if imported {
					owned[root] = true
				} else {
					ownBelow(root, p)
				}
			}
		}
	}
	dests := make([]string, 0, len(rc.Files))
	for d := range rc.Files {
		dests = append(dests, d)
	}
	sort.Strings(dests)
	for _, dest := range dests {
		src := filepath.FromSlash(rc.Files[dest])
		if !filepath.IsAbs(src) {
			src = filepath.Join(appDir, src)
		}
		dest = path.Clean(dest)
		info, err := os.Stat(src)
		if err != nil {
			return nil, fmt.Errorf("bundle.linux.rpm.files %q: %w", dest, err)
		}
		addFile := func(p, s string, fi fs.FileInfo) error {
			if _, dup := byPath[p]; dup {
				return fmt.Errorf("bundle.linux.rpm.files would install a second file at %s", p)
			}
			mode := uint32(0o644)
			if !fi.Mode().IsRegular() {
				return fmt.Errorf("%s is not a regular file", s)
			}
			if imported && runtime.GOOS != "windows" {
				mode = uint32(fi.Mode().Perm())
			} else if fi.Mode()&0o111 != 0 {
				mode = 0o755
			}
			byPath[p] = rpmFile{path: p, src: s, mode: mode}
			return nil
		}
		if !info.IsDir() {
			if err := addFile(dest, src, info); err != nil {
				return nil, err
			}
			continue
		}
		if !imported {
			owned[dest] = true
		}
		err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(src, p)
			if err != nil || rel == "." {
				return err
			}
			target := dest + "/" + filepath.ToSlash(rel)
			if d.IsDir() {
				if !imported {
					owned[target] = true
				}
				return nil
			}
			fi, err := os.Stat(p)
			if err != nil {
				return err
			}
			return addFile(target, p, fi)
		})
		if err != nil {
			return nil, fmt.Errorf("bundle.linux.rpm.files %q: %w", dest, err)
		}
	}
	for d := range owned {
		if f, clash := byPath[d]; clash && !f.dir {
			return nil, fmt.Errorf("%s is both a file and a directory in the package", d)
		}
		byPath[d] = rpmFile{path: d, mode: 0o755, dir: true}
	}
	out := make([]rpmFile, 0, len(byPath))
	for _, f := range byPath {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out, nil
}

// RPM header tags (rpmtag.h).
const (
	rpmTagHeaderSignatures  = 62
	rpmTagHeaderImmutable   = 63
	rpmTagHeaderI18nTable   = 100
	rpmSigTagDSA            = 267
	rpmSigTagRSA            = 268
	rpmSigTagSHA1           = 269
	rpmSigTagSHA256         = 273
	rpmSigTagSize           = 1000
	rpmSigTagMD5            = 1004
	rpmSigTagPayloadSize    = 1007
	rpmSigTagReservedSpace  = 1008
	rpmTagName              = 1000
	rpmTagVersion           = 1001
	rpmTagRelease           = 1002
	rpmTagEpoch             = 1003
	rpmTagSummary           = 1004
	rpmTagDescription       = 1005
	rpmTagBuildTime         = 1006
	rpmTagBuildHost         = 1007
	rpmTagSize              = 1009
	rpmTagVendor            = 1011
	rpmTagLicense           = 1014
	rpmTagPackager          = 1015
	rpmTagGroup             = 1016
	rpmTagURL               = 1020
	rpmTagOS                = 1021
	rpmTagArch              = 1022
	rpmTagPreIn             = 1023
	rpmTagPostIn            = 1024
	rpmTagPreUn             = 1025
	rpmTagPostUn            = 1026
	rpmTagFileSizes         = 1028
	rpmTagFileModes         = 1030
	rpmTagFileRdevs         = 1033
	rpmTagFileMtimes        = 1034
	rpmTagFileDigests       = 1035
	rpmTagFileLinkTos       = 1036
	rpmTagFileFlags         = 1037
	rpmTagFileUserName      = 1039
	rpmTagFileGroupName     = 1040
	rpmTagSourceRPM         = 1044
	rpmTagFileVerifyFlags   = 1045
	rpmTagProvideName       = 1047
	rpmTagRequireFlags      = 1048
	rpmTagRequireName       = 1049
	rpmTagRequireVersion    = 1050
	rpmTagConflictFlags     = 1053
	rpmTagConflictName      = 1054
	rpmTagConflictVersion   = 1055
	rpmTagRPMVersion        = 1064
	rpmTagPreInProg         = 1085
	rpmTagPostInProg        = 1086
	rpmTagPreUnProg         = 1087
	rpmTagPostUnProg        = 1088
	rpmTagObsoleteName      = 1090
	rpmTagFileDevices       = 1095
	rpmTagFileInodes        = 1096
	rpmTagFileLangs         = 1097
	rpmTagProvideFlags      = 1112
	rpmTagProvideVersion    = 1113
	rpmTagObsoleteFlags     = 1114
	rpmTagObsoleteVersion   = 1115
	rpmTagDirIndexes        = 1116
	rpmTagBaseNames         = 1117
	rpmTagDirNames          = 1118
	rpmTagPayloadFormat     = 1124
	rpmTagPayloadCompressor = 1125
	rpmTagPayloadFlags      = 1126
	rpmTagFileDigestAlgo    = 5011
	rpmTagRecommendName     = 5046
	rpmTagRecommendVersion  = 5047
	rpmTagRecommendFlags    = 5048
	rpmTagEncoding          = 5062
	rpmTagPayloadSHA256     = 5092
	rpmTagPayloadSHA256Algo = 5093
	rpmTagPayloadSHA256Alt  = 5097
)

// RPM header data types.
const (
	rpmTypeInt16       = 3
	rpmTypeInt32       = 4
	rpmTypeString      = 6
	rpmTypeBin         = 7
	rpmTypeStringArray = 8
	rpmTypeI18nString  = 9
)

type rpmHeaderEntry struct {
	tag, typ, count uint32
	data            []byte
}

// rpmHeader accumulates index entries; build lays them out like rpm-rs / librpm.
type rpmHeader struct {
	entries map[uint32]rpmHeaderEntry
}

func newRPMHeader() *rpmHeader { return &rpmHeader{entries: map[uint32]rpmHeaderEntry{}} }

func (h *rpmHeader) put(tag, typ, count uint32, data []byte) {
	h.entries[tag] = rpmHeaderEntry{tag: tag, typ: typ, count: count, data: data}
}

func (h *rpmHeader) str(tag uint32, s string) {
	h.put(tag, rpmTypeString, 1, append([]byte(s), 0))
}

func (h *rpmHeader) i18n(tag uint32, s string) {
	h.put(tag, rpmTypeI18nString, 1, append([]byte(s), 0))
}

func (h *rpmHeader) strs(tag uint32, ss []string) {
	var b []byte
	for _, s := range ss {
		b = append(append(b, s...), 0)
	}
	h.put(tag, rpmTypeStringArray, uint32(len(ss)), b)
}

func (h *rpmHeader) int32s(tag uint32, vs []uint32) {
	b := make([]byte, 4*len(vs))
	for i, v := range vs {
		binary.BigEndian.PutUint32(b[4*i:], v)
	}
	h.put(tag, rpmTypeInt32, uint32(len(vs)), b)
}

func (h *rpmHeader) int16s(tag uint32, vs []uint16) {
	b := make([]byte, 2*len(vs))
	for i, v := range vs {
		binary.BigEndian.PutUint16(b[2*i:], v)
	}
	h.put(tag, rpmTypeInt16, uint32(len(vs)), b)
}

func (h *rpmHeader) bin(tag uint32, b []byte) {
	h.put(tag, rpmTypeBin, uint32(len(b)), b)
}

// build serializes the header with its region tag: entries sorted by tag, data aligned
// to the size of integer types, and the region trailer (a copy of the region entry with
// offset -16*(n+1)) at the end of the data store.
func (h *rpmHeader) build(regionTag uint32) []byte {
	tags := make([]uint32, 0, len(h.entries))
	for t := range h.entries {
		tags = append(tags, t)
	}
	sort.Slice(tags, func(i, j int) bool { return tags[i] < tags[j] })
	var store []byte
	type placed struct {
		e      rpmHeaderEntry
		offset int
	}
	var index []placed
	for _, t := range tags {
		e := h.entries[t]
		align := 1
		switch e.typ {
		case rpmTypeInt16:
			align = 2
		case rpmTypeInt32:
			align = 4
		}
		for len(store)%align != 0 {
			store = append(store, 0)
		}
		index = append(index, placed{e: e, offset: len(store)})
		store = append(store, e.data...)
	}
	n := len(index) + 1
	trailer := make([]byte, 16)
	binary.BigEndian.PutUint32(trailer[0:], regionTag)
	binary.BigEndian.PutUint32(trailer[4:], rpmTypeBin)
	binary.BigEndian.PutUint32(trailer[8:], uint32(int32(-16*n)))
	binary.BigEndian.PutUint32(trailer[12:], 16)
	regionOffset := len(store)
	store = append(store, trailer...)

	var out bytes.Buffer
	out.Write([]byte{0x8e, 0xad, 0xe8, 0x01, 0, 0, 0, 0})
	var u [4]byte
	binary.BigEndian.PutUint32(u[:], uint32(n))
	out.Write(u[:])
	binary.BigEndian.PutUint32(u[:], uint32(len(store)))
	out.Write(u[:])
	writeEntry := func(tag, typ uint32, offset int, count uint32) {
		var e [16]byte
		binary.BigEndian.PutUint32(e[0:], tag)
		binary.BigEndian.PutUint32(e[4:], typ)
		binary.BigEndian.PutUint32(e[8:], uint32(offset))
		binary.BigEndian.PutUint32(e[12:], count)
		out.Write(e[:])
	}
	writeEntry(regionTag, rpmTypeBin, regionOffset, 16)
	for _, p := range index {
		writeEntry(p.e.tag, p.e.typ, p.offset, p.e.count)
	}
	out.Write(store)
	return out.Bytes()
}

// writeCpioNewc writes one "070701" cpio entry header and name.
func writeCpioNewc(w io.Writer, name string, ino, mode, nlink, mtime, size uint32) error {
	hdr := fmt.Sprintf("070701%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x",
		ino, mode, 0, 0, nlink, mtime, size, 0, 0, 0, 0, len(name)+1, 0)
	buf := append([]byte(hdr), name...)
	buf = append(buf, 0)
	for len(buf)%4 != 0 {
		buf = append(buf, 0)
	}
	_, err := w.Write(buf)
	return err
}

// countingWriter counts the bytes written through it.
type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// compressRPMPayload compresses the cpio archive with the configured algorithm.
func compressRPMPayload(archive []byte, kind string, level int) ([]byte, error) {
	switch kind {
	case core.RpmCompressionNone:
		return archive, nil
	case core.RpmCompressionGzip:
		var b bytes.Buffer
		zw, err := gzip.NewWriterLevel(&b, level)
		if err != nil {
			return nil, err
		}
		if _, err := zw.Write(archive); err != nil {
			return nil, err
		}
		if err := zw.Close(); err != nil {
			return nil, err
		}
		return b.Bytes(), nil
	}
	tool := map[string]string{core.RpmCompressionZstd: "zstd", core.RpmCompressionXz: "xz", core.RpmCompressionBzip2: "bzip2"}[kind]
	bin, err := exec.LookPath(tool)
	if err != nil {
		return nil, fmt.Errorf("bundle.linux.rpm.compression %q needs the %s command on PATH", kind, tool)
	}
	args := []string{"-c", "-" + strconv.Itoa(level)}
	switch kind {
	case core.RpmCompressionZstd:
		args = []string{"-q", "-c", "--no-progress", "-T0"}
		switch {
		case level > 19:
			args = append(args, "--ultra", "-"+strconv.Itoa(level))
		case level < 1:
			args = append(args, "--fast="+strconv.Itoa(max(-level, 1)))
		default:
			args = append(args, "-"+strconv.Itoa(level))
		}
	case core.RpmCompressionXz:
		args = []string{"-c", "-" + strconv.Itoa(level), "--check=crc32"}
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdin = bytes.NewReader(archive)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %v\n%s", tool, err, stderr.String())
	}
	return out.Bytes(), nil
}

// rpmScripts reads the scriptlet files of bundle.linux.rpm.
func rpmScripts(appDir string, rc core.RpmConfig) (map[uint32]string, error) {
	out := map[uint32]string{}
	for _, s := range []struct {
		tag  uint32
		key  string
		path string
	}{
		{rpmTagPreIn, "preInstallScript", rc.PreInstallScript},
		{rpmTagPostIn, "postInstallScript", rc.PostInstallScript},
		{rpmTagPreUn, "preRemoveScript", rc.PreRemoveScript},
		{rpmTagPostUn, "postRemoveScript", rc.PostRemoveScript},
	} {
		if s.path == "" {
			continue
		}
		p := filepath.FromSlash(s.path)
		if !filepath.IsAbs(p) {
			p = filepath.Join(appDir, p)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("bundle.linux.rpm.%s: %w", s.key, err)
		}
		if bytes.IndexByte(data, 0) >= 0 {
			return nil, fmt.Errorf("bundle.linux.rpm.%s %s contains a NUL byte", s.key, s.path)
		}
		out[s.tag] = string(data)
	}
	return out, nil
}

// buildRpm writes <productName>-<version>-<release>.<arch>.rpm into outDir.
func buildRpm(appDir, outDir string, cfg core.Config, app builtApp, goarch string, noSign bool) (string, error) {
	arch, err := rpmArch(goarch)
	if err != nil {
		return "", err
	}
	if err := validateRpmConfig(cfg); err != nil {
		return "", err
	}
	rc := rpmConfig(cfg)
	release := rpmRelease(rc)
	version := rpmVersion(cfg.Version)
	name := debPackageName(cfg.ProductName)
	compression, level, err := rpmCompression(rc)
	if err != nil {
		return "", err
	}
	imported := cfg.Build.CargoPackageName != ""
	// Tauri CLI 2.12.3 switched RPM writers. Without an exact version
	// use the newer writer, the baseline for the installer templates.
	legacy := imported && versionBefore("v"+cfg.Build.TauriCLIVersion, "v2.12.3")
	files, err := rpmPayloadFiles(appDir, cfg, app, rc)
	if err != nil {
		return "", err
	}
	scripts, err := rpmScripts(appDir, rc)
	if err != nil {
		return "", err
	}
	mtime := uint32(sourceDateEpoch().Unix())

	// Payload and per-file metadata.
	var archive bytes.Buffer
	var (
		sizes, mtimes, flags, verify, devices, inodes, dirIndexes []uint32
		modes, rdevs                                              []uint16
		digests, linktos, users, groups, langs, baseNames         []string
		total                                                     uint64
	)
	dirSet := map[string]bool{}
	for _, f := range files {
		dirSet[rpmDirName(f.path)] = true
	}
	dirNames := make([]string, 0, len(dirSet))
	for d := range dirSet {
		dirNames = append(dirNames, d)
	}
	sort.Strings(dirNames)
	dirIndex := map[string]uint32{}
	for i, d := range dirNames {
		dirIndex[d] = uint32(i)
	}
	for i, f := range files {
		ino := uint32(i + 1)
		mode := f.mode | 0o100000
		var size int64
		var digest string
		var body io.ReadCloser
		if f.dir {
			mode = f.mode | 0o040000
			if legacy {
				// The bundler supplies an empty backing file for this directory.
				empty := sha256.Sum256(nil)
				digest = hex.EncodeToString(empty[:])
			}
		} else {
			body, size, err = f.open()
			if err != nil {
				return "", fmt.Errorf("read %s: %w", f.path, err)
			}
			if size >= 1<<32 {
				body.Close()
				return "", fmt.Errorf("%s is 4 GiB or larger, which this .rpm writer does not support", f.path)
			}
		}
		if err := writeCpioNewc(&archive, "."+f.path, ino, mode, 1, mtime, uint32(size)); err != nil {
			return "", err
		}
		if body != nil {
			h := sha256.New()
			n, err := io.Copy(io.MultiWriter(&archive, h), body)
			body.Close()
			if err != nil || n != size {
				return "", fmt.Errorf("read %s: copied %d of %d bytes: %v", f.path, n, size, err)
			}
			for archive.Len()%4 != 0 {
				archive.WriteByte(0)
			}
			digest = hex.EncodeToString(h.Sum(nil))
		}
		total += uint64(size)
		sizes = append(sizes, uint32(size))
		modes = append(modes, uint16(mode))
		rdevs = append(rdevs, 0)
		mtimes = append(mtimes, mtime)
		digests = append(digests, digest)
		linktos = append(linktos, "")
		flags = append(flags, 0)
		users = append(users, "root")
		groups = append(groups, "root")
		devices = append(devices, 1)
		inodes = append(inodes, ino)
		langs = append(langs, "")
		verify = append(verify, 0xffffffff)
		dirIndexes = append(dirIndexes, dirIndex[rpmDirName(f.path)])
		baseNames = append(baseNames, path.Base(f.path))
	}
	if err := writeCpioNewc(&archive, "TRAILER!!!", 0, 0, 1, 0, 0); err != nil {
		return "", err
	}
	rawArchive := archive.Bytes()
	if total >= 1<<32 {
		return "", errors.New("the package contents are 4 GiB or larger, which this .rpm writer does not support")
	}
	payload, err := compressRPMPayload(rawArchive, compression, level)
	if err != nil {
		return "", err
	}

	// Dependencies.
	evr := fmt.Sprintf("%d:%s-%s", rc.Epoch, version, release)
	isa := rpmISA(arch)
	if legacy {
		// The older rpm-rs advertises the upstream version and literal target arch.
		evr, isa = version, arch
	}
	provides := []rpmDep{{name: name, version: evr, flags: rpmSenseEqual}}
	if isa != "" {
		provides = append(provides, rpmDep{name: name + "(" + isa + ")", version: evr, flags: rpmSenseEqual})
	}
	parse := func(list []string) []rpmDep {
		var out []rpmDep
		for _, s := range list {
			d, _ := parseRpmDep(s, imported) // validated by validateRpmConfig
			out = append(out, d)
		}
		return out
	}
	provides = append(provides, parse(rc.Provides)...)
	requires := parse(linuxDependencies(cfg, rc.Depends, defaultRpmRequires(cfg, goarch)))
	rich := false
	for _, list := range [][]string{rc.Depends, rc.Recommends, rc.Conflicts, rc.Obsoletes, rc.Provides} {
		for _, s := range list {
			rich = rich || strings.HasPrefix(strings.TrimSpace(s), "(")
		}
	}
	rpmlib := func(feature, ver string) rpmDep {
		flags := uint32(rpmSenseRpmlib | rpmSenseEqual)
		if !legacy {
			flags |= rpmSenseLess
		}
		return rpmDep{name: "rpmlib(" + feature + ")", version: ver, flags: flags}
	}
	requires = append(requires,
		rpmlib("CompressedFileNames", "3.0.4-1"),
		rpmlib("FileDigests", "4.6.0-1"),
		rpmlib("PayloadFilesHavePrefix", "4.0-1"))
	switch compression {
	case core.RpmCompressionZstd:
		requires = append(requires, rpmlib("PayloadIsZstd", "5.4.18-1"))
	case core.RpmCompressionXz:
		if !legacy {
			requires = append(requires, rpmlib("PayloadIsXz", "5.2-1"))
		}
	case core.RpmCompressionBzip2:
		if !legacy {
			requires = append(requires, rpmlib("PayloadIsBzip2", "3.0.5-1"))
		}
	}
	if rich && !legacy {
		requires = append(requires, rpmlib("RichDependencies", "4.12.0-1"))
	}
	for tag, phase := range map[uint32]uint32{rpmTagPreIn: rpmSenseScriptPre, rpmTagPostIn: rpmSenseScriptPost, rpmTagPreUn: rpmSenseScriptPreun, rpmTagPostUn: rpmSenseScriptPostun} {
		if _, ok := scripts[tag]; ok && !legacy {
			requires = append(requires, rpmDep{name: "/bin/sh", flags: rpmSenseInterp | phase})
		}
	}

	h := newRPMHeader()
	h.strs(rpmTagHeaderI18nTable, []string{"C"})
	h.str(rpmTagName, name)
	h.str(rpmTagVersion, version)
	h.str(rpmTagRelease, release)
	h.int32s(rpmTagEpoch, []uint32{rc.Epoch})
	summary := strings.TrimSpace(cfg.Bundle.ShortDescription)
	h.i18n(rpmTagSummary, summary)
	desc := cfg.Bundle.LongDescription
	if desc == "" && !cfg.Bundle.EmptyLongDescription {
		desc = summary
	}
	h.i18n(rpmTagDescription, desc)
	h.int32s(rpmTagBuildTime, []uint32{mtime})
	if host, err := os.Hostname(); err == nil && host != "" {
		h.str(rpmTagBuildHost, host)
	}
	h.int32s(rpmTagSize, []uint32{uint32(total)})
	if p := strings.TrimSpace(cfg.Bundle.Publisher); p != "" && !imported {
		h.str(rpmTagVendor, p)
	}
	h.str(rpmTagLicense, cfg.Bundle.License)
	h.i18n(rpmTagGroup, "Unspecified")
	if u := strings.TrimSpace(cfg.Bundle.Homepage); u != "" {
		h.str(rpmTagURL, u)
	}
	h.str(rpmTagOS, "linux")
	h.str(rpmTagArch, arch)
	h.str(rpmTagSourceRPM, "(none)")
	h.str(rpmTagRPMVersion, "gouri")
	h.str(rpmTagEncoding, "utf-8")
	h.str(rpmTagPayloadFormat, "cpio")
	if compression != core.RpmCompressionNone {
		h.str(rpmTagPayloadCompressor, compression)
		h.str(rpmTagPayloadFlags, strconv.Itoa(level))
	} else if !imported {
		h.str(rpmTagPayloadFlags, "")
	}
	h.int32s(rpmTagFileSizes, sizes)
	h.int16s(rpmTagFileModes, modes)
	h.int16s(rpmTagFileRdevs, rdevs)
	h.int32s(rpmTagFileMtimes, mtimes)
	h.strs(rpmTagFileDigests, digests)
	h.strs(rpmTagFileLinkTos, linktos)
	h.int32s(rpmTagFileFlags, flags)
	h.strs(rpmTagFileUserName, users)
	h.strs(rpmTagFileGroupName, groups)
	h.int32s(rpmTagFileVerifyFlags, verify)
	h.int32s(rpmTagFileDevices, devices)
	h.int32s(rpmTagFileInodes, inodes)
	h.strs(rpmTagFileLangs, langs)
	h.int32s(rpmTagDirIndexes, dirIndexes)
	h.strs(rpmTagBaseNames, baseNames)
	h.strs(rpmTagDirNames, dirNames)
	h.int32s(rpmTagFileDigestAlgo, []uint32{8}) // PGPHASHALGO_SHA256
	putDeps(h, provides, rpmTagProvideName, rpmTagProvideVersion, rpmTagProvideFlags)
	putDeps(h, requires, rpmTagRequireName, rpmTagRequireVersion, rpmTagRequireFlags)
	putDeps(h, parse(rc.Conflicts), rpmTagConflictName, rpmTagConflictVersion, rpmTagConflictFlags)
	putDeps(h, parse(rc.Obsoletes), rpmTagObsoleteName, rpmTagObsoleteVersion, rpmTagObsoleteFlags)
	putDeps(h, parse(rc.Recommends), rpmTagRecommendName, rpmTagRecommendVersion, rpmTagRecommendFlags)
	progTags := map[uint32]uint32{rpmTagPreIn: rpmTagPreInProg, rpmTagPostIn: rpmTagPostInProg, rpmTagPreUn: rpmTagPreUnProg, rpmTagPostUn: rpmTagPostUnProg}
	for tag, script := range scripts {
		h.str(tag, script)
		if !imported {
			h.str(progTags[tag], "/bin/sh")
		}
	}
	payloadSum := sha256.Sum256(payload)
	archiveSum := sha256.Sum256(rawArchive)
	h.strs(rpmTagPayloadSHA256, []string{hex.EncodeToString(payloadSum[:])})
	h.strs(rpmTagPayloadSHA256Alt, []string{hex.EncodeToString(archiveSum[:])})
	h.int32s(rpmTagPayloadSHA256Algo, []uint32{8})
	header := h.build(rpmTagHeaderImmutable)

	sig, err := rpmSignatureHeader(header, payload, uint32(len(rawArchive)), noSign)
	if err != nil {
		return "", err
	}

	var out bytes.Buffer
	out.Write(rpmLead(name))
	out.Write(sig)
	out.Write(header)
	out.Write(payload)
	outPath := filepath.Join(outDir, fmt.Sprintf("%s-%s-%s.%s.rpm", cfg.ProductName, cfg.Version, release, arch))
	if err := os.WriteFile(outPath, out.Bytes(), 0o644); err != nil {
		return "", fmt.Errorf("write .rpm: %w", err)
	}
	return outPath, nil
}

// rpmDirName is the DIRNAMES entry of p: its parent directory with a trailing slash.
func rpmDirName(p string) string {
	d := path.Dir(p)
	if d == "/" {
		return d
	}
	return d + "/"
}

// putDeps writes a dependency set as its name, version and flags tags, sorted and without
// duplicates like rpm-rs.
func putDeps(h *rpmHeader, deps []rpmDep, nameTag, versionTag, flagsTag uint32) {
	if len(deps) == 0 {
		return
	}
	sort.SliceStable(deps, func(i, j int) bool {
		if deps[i].name != deps[j].name {
			return deps[i].name < deps[j].name
		}
		if deps[i].version != deps[j].version {
			return deps[i].version < deps[j].version
		}
		return deps[i].flags < deps[j].flags
	})
	var names, versions []string
	var flags []uint32
	for i, d := range deps {
		if i > 0 && d == deps[i-1] {
			continue
		}
		names = append(names, d.name)
		versions = append(versions, d.version)
		flags = append(flags, d.flags)
	}
	h.strs(nameTag, names)
	h.strs(versionTag, versions)
	h.int32s(flagsTag, flags)
}

// rpmLead is the 96-byte legacy lead (binary package, signature type 5).
func rpmLead(name string) []byte {
	lead := make([]byte, 96)
	copy(lead, []byte{0xed, 0xab, 0xee, 0xdb, 3, 0})
	binary.BigEndian.PutUint16(lead[6:], 0)  // binary package
	binary.BigEndian.PutUint16(lead[8:], 0)  // arch (unused)
	copy(lead[10:75], name)                  // NUL-terminated, truncated like rpm
	binary.BigEndian.PutUint16(lead[76:], 1) // os
	binary.BigEndian.PutUint16(lead[78:], 5) // RPMSIGTYPE_HEADERSIG
	return lead
}

// rpmSignatureReservedSpace matches rpm-rs's room for signatures added later (rpmsign).
const rpmSignatureReservedSpace = 4128

// rpmSignatureHeader builds the signature header (padded to 8 bytes): SHA-1 and SHA-256 of
// the main header, MD5 and size of header+payload, the uncompressed payload size, and,
// with TAURI_SIGNING_RPM_KEY, an OpenPGP signature of the header made by gpg.
func rpmSignatureHeader(header, payload []byte, archiveSize uint32, noSign bool) ([]byte, error) {
	s := newRPMHeader()
	sha1Sum := sha1.Sum(header)
	sha256Sum := sha256.Sum256(header)
	s.str(rpmSigTagSHA1, hex.EncodeToString(sha1Sum[:]))
	s.str(rpmSigTagSHA256, hex.EncodeToString(sha256Sum[:]))
	md := md5.New()
	md.Write(header)
	md.Write(payload)
	s.bin(rpmSigTagMD5, md.Sum(nil))
	if uint64(len(header))+uint64(len(payload)) >= 1<<32 {
		return nil, errors.New("the package is 4 GiB or larger, which this .rpm writer does not support")
	}
	s.int32s(rpmSigTagSize, []uint32{uint32(len(header) + len(payload))})
	s.int32s(rpmSigTagPayloadSize, []uint32{archiveSize})
	reserved := rpmSignatureReservedSpace
	if key := os.Getenv("TAURI_SIGNING_RPM_KEY"); !noSign && key != "" {
		sig, algo, err := gpgSignRPMHeader(key, os.Getenv("TAURI_SIGNING_RPM_KEY_PASSPHRASE"), header)
		if err != nil {
			return nil, fmt.Errorf("sign the .rpm with TAURI_SIGNING_RPM_KEY: %w", err)
		}
		tag := uint32(rpmSigTagRSA)
		if algo != "rsa" {
			tag = rpmSigTagDSA
		}
		s.bin(tag, sig)
		// Signing in place (rpmsign) takes the signature's room from the reserved space.
		reserved = max(reserved-len(sig)-16, 0)
	}
	if reserved > 0 {
		s.bin(rpmSigTagReservedSpace, make([]byte, reserved))
	}
	out := s.build(rpmTagHeaderSignatures)
	for len(out)%8 != 0 {
		out = append(out, 0)
	}
	return out, nil
}

// gpgSignRPMHeader imports the ASCII-armored secret key into a throwaway GnuPG home and
// makes a detached binary SHA-256 signature of the header, the header-only signature rpm
// verifies (RPMSIGTAG_RSA for RSA keys, RPMSIGTAG_DSA for DSA, ECDSA and EdDSA keys).
func gpgSignRPMHeader(armoredKey, passphrase string, header []byte) ([]byte, string, error) {
	gpg, err := exec.LookPath("gpg")
	if err != nil {
		return nil, "", errors.New("signing an .rpm needs gpg on PATH")
	}
	home, err := os.MkdirTemp("", "gouri-gpg-")
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if conf, err := exec.LookPath("gpgconf"); err == nil {
			cmd := exec.Command(conf, "--homedir", home, "--kill", "all")
			_ = cmd.Run() // the agent may not have started; the directory is removed next
		}
		os.RemoveAll(home)
	}()
	if err := os.Chmod(home, 0o700); err != nil {
		return nil, "", err
	}
	run := func(stdin []byte, args ...string) ([]byte, error) {
		cmd := exec.Command(gpg, append([]string{"--homedir", home, "--batch", "--no-tty", "--yes"}, args...)...)
		cmd.Stdin = bytes.NewReader(stdin)
		var out, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("gpg %s: %v\n%s", args[0], err, stderr.String())
		}
		return out.Bytes(), nil
	}
	if _, err := run([]byte(armoredKey), "--import"); err != nil {
		return nil, "", err
	}
	listing, err := run(nil, "--with-colons", "--list-secret-keys")
	if err != nil {
		return nil, "", err
	}
	var fpr, algo string
	for _, line := range strings.Split(string(listing), "\n") {
		f := strings.Split(line, ":")
		if len(f) > 9 && f[0] == "sec" && algo == "" {
			switch f[3] {
			case "1", "3":
				algo = "rsa"
			default:
				algo = "dsa-or-ecc"
			}
		}
		if len(f) > 9 && f[0] == "fpr" && fpr == "" {
			fpr = f[9]
		}
	}
	if fpr == "" {
		return nil, "", errors.New("TAURI_SIGNING_RPM_KEY holds no secret key")
	}
	hdrFile := filepath.Join(home, "header")
	if err := os.WriteFile(hdrFile, header, 0o600); err != nil {
		return nil, "", err
	}
	sigFile := filepath.Join(home, "header.sig")
	args := []string{"--pinentry-mode", "loopback", "--passphrase-fd", "0", "--local-user", fpr,
		"--digest-algo", "sha256", "--no-armor", "--detach-sign", "--output", sigFile, hdrFile}
	if _, err := run([]byte(passphrase+"\n"), args...); err != nil {
		return nil, "", err
	}
	sig, err := os.ReadFile(sigFile)
	if err != nil {
		return nil, "", err
	}
	return sig, algo, nil
}
