package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/choism4/gouri/pkg/core"
)

// Windows resource types and IDs (winuser.h), matching tauri-build's resource layout.
const (
	rtIcon      = 3
	rtGroupIcon = 14
	rtVersion   = 16
	rtManifest  = 24

	// winAppIconResourceID is tauri_utils::platform::WINDOWS_APP_ICON_RESOURCE_ID (IDI_APPLICATION).
	winAppIconResourceID = 32512
	winManifestID        = 1
	winVersionID         = 1
	winLangEnUS          = 0x0409
)

// winAppManifest embeds Common Controls v6, Windows 8/8.1/10/11 compatibility
// GUIDs (required for WS_EX_LAYERED on child HWNDs and modern DWM/DirectComposition
// behavior), PerMonitorV2 DPI awareness, long-path awareness, and UTF-8 activeCodePage
// (so ANSI-path native DLLs handle non-ASCII user directories on Windows 10 1903+).
const winAppManifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <dependency>
    <dependentAssembly>
      <assemblyIdentity
        type="win32"
        name="Microsoft.Windows.Common-Controls"
        version="6.0.0.0"
        processorArchitecture="*"
        publicKeyToken="6595b64144ccf1df"
        language="*"
      />
    </dependentAssembly>
  </dependency>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <!-- Windows 10 and Windows 11 -->
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
      <!-- Windows 8.1 -->
      <supportedOS Id="{1f676c76-80e1-4239-95bb-83d0f6d0da78}"/>
      <!-- Windows 8 -->
      <supportedOS Id="{4a2f28e3-53b9-4441-ba9c-d69d4a4a6e38}"/>
    </application>
  </compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>
      <longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>
      <activeCodePage xmlns="http://schemas.microsoft.com/SMI/2019/WindowsSettings">UTF-8</activeCodePage>
    </windowsSettings>
  </application>
</assembly>
`

// winResource is one leaf in the resource tree.
type winResource struct {
	typ, id uint16
	data    []byte
}

// winIconImage is one image of an .ico file.
type winIconImage struct {
	width, height uint8 // 0 means 256
	colors        uint8
	planes        uint16
	bitCount      uint16
	data          []byte
}

// buildWindowsResources returns the icon, version-info, and manifest resources tauri-build
// links into a Windows executable.
func buildWindowsResources(appDir string, cfg core.Config) ([]winResource, string, error) {
	var res []winResource
	iconSrc, images, err := loadWindowsIcon(appDir, cfg.Bundle.Icon)
	if err != nil {
		return nil, "", err
	}
	if len(images) > 0 {
		var group bytes.Buffer
		_ = binary.Write(&group, binary.LittleEndian, [3]uint16{0, 1, uint16(len(images))})
		for i, img := range images {
			id := uint16(i + 1)
			res = append(res, winResource{typ: rtIcon, id: id, data: img.data})
			group.Write([]byte{img.width, img.height, img.colors, 0})
			_ = binary.Write(&group, binary.LittleEndian, img.planes)
			_ = binary.Write(&group, binary.LittleEndian, img.bitCount)
			_ = binary.Write(&group, binary.LittleEndian, uint32(len(img.data)))
			_ = binary.Write(&group, binary.LittleEndian, id)
		}
		res = append(res, winResource{typ: rtGroupIcon, id: winAppIconResourceID, data: group.Bytes()})
	}
	res = append(res, winResource{typ: rtVersion, id: winVersionID, data: buildVersionInfo(cfg)})
	res = append(res, winResource{typ: rtManifest, id: winManifestID, data: []byte(winAppManifest)})
	return res, iconSrc, nil
}

// loadWindowsIcon follows tauri-build: the first .ico in bundle.icon (else icons/icon.ico).
// Without an .ico, PNG icons are embedded as PNG-compressed icon images (Vista+), scaling the
// largest one down to 256x256 when no PNG of at most 256 px exists.
func loadWindowsIcon(appDir string, configured []string) (string, []winIconImage, error) {
	resolve := func(p string) string {
		p = filepath.FromSlash(strings.TrimSpace(p))
		if !filepath.IsAbs(p) {
			p = filepath.Join(appDir, p)
		}
		return filepath.Clean(p)
	}
	var icoCands, pngCands []string
	for _, c := range configured {
		switch strings.ToLower(filepath.Ext(c)) {
		case ".ico":
			icoCands = append(icoCands, resolve(c))
		case ".png":
			pngCands = append(pngCands, resolve(c))
		}
	}
	if len(configured) == 0 {
		icoCands = append(icoCands, resolve("icons/icon.ico"))
		pngCands = append(pngCands, resolve("icons/icon.png"))
	}
	for _, ico := range icoCands {
		data, err := os.ReadFile(ico)
		if errors.Is(err, os.ErrNotExist) && len(configured) == 0 {
			continue
		}
		if err != nil {
			return "", nil, fmt.Errorf("read Windows icon %q: %w", ico, err)
		}
		images, err := parseICO(data)
		if err != nil {
			return "", nil, fmt.Errorf("parse Windows icon %q: %w", ico, err)
		}
		return ico, images, nil
	}
	type pngIcon struct {
		path string
		w, h int
		data []byte
	}
	var pngs []pngIcon
	for _, p := range pngCands {
		data, err := os.ReadFile(p)
		if errors.Is(err, os.ErrNotExist) && len(configured) == 0 {
			continue
		}
		if err != nil {
			return "", nil, fmt.Errorf("read icon %q: %w", p, err)
		}
		pc, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return "", nil, fmt.Errorf("decode icon %q: %w", p, err)
		}
		pngs = append(pngs, pngIcon{path: p, w: pc.Width, h: pc.Height, data: data})
	}
	if len(pngs) == 0 {
		return "", nil, nil
	}
	var images []winIconImage
	var used []string
	seen := map[int]bool{}
	sort.SliceStable(pngs, func(i, j int) bool { return pngs[i].w > pngs[j].w })
	for _, p := range pngs {
		if p.w > 256 || p.h > 256 || p.w != p.h || seen[p.w] {
			continue
		}
		seen[p.w] = true
		images = append(images, winIconImage{width: uint8(p.w % 256), height: uint8(p.h % 256), planes: 1, bitCount: 32, data: p.data})
		used = append(used, p.path)
	}
	if len(images) == 0 {
		largest := pngs[0]
		img, err := png.Decode(bytes.NewReader(largest.data))
		if err != nil {
			return "", nil, fmt.Errorf("decode icon %q: %w", largest.path, err)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, downscaleSquare(img, 256)); err != nil {
			return "", nil, fmt.Errorf("encode 256px icon: %w", err)
		}
		images = append(images, winIconImage{planes: 1, bitCount: 32, data: buf.Bytes()})
		used = append(used, largest.path)
	}
	return strings.Join(used, ", "), images, nil
}

// downscaleSquare box-filters img into a size x size RGBA image.
func downscaleSquare(src image.Image, size int) *image.NRGBA {
	b := src.Bounds()
	rgba := image.NewNRGBA(b)
	draw.Draw(rgba, b, src, b.Min, draw.Src)
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		y0, y1 := b.Dy()*y/size, b.Dy()*(y+1)/size
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < size; x++ {
			x0, x1 := b.Dx()*x/size, b.Dx()*(x+1)/size
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, a, n uint32
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					o := rgba.PixOffset(sx, sy)
					p := rgba.Pix[o : o+4]
					r += uint32(p[0])
					g += uint32(p[1])
					bl += uint32(p[2])
					a += uint32(p[3])
					n++
				}
			}
			o := dst.PixOffset(x, y)
			dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2], dst.Pix[o+3] = uint8(r/n), uint8(g/n), uint8(bl/n), uint8(a/n)
		}
	}
	return dst
}

// parseICO splits an .ico file into its images.
func parseICO(data []byte) ([]winIconImage, error) {
	if len(data) < 6 {
		return nil, errors.New("file too short")
	}
	if binary.LittleEndian.Uint16(data[0:2]) != 0 || binary.LittleEndian.Uint16(data[2:4]) != 1 {
		return nil, errors.New("not an ICO file")
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count == 0 || len(data) < 6+16*count {
		return nil, errors.New("truncated ICO directory")
	}
	images := make([]winIconImage, 0, count)
	for i := 0; i < count; i++ {
		e := data[6+16*i : 6+16*(i+1)]
		size := binary.LittleEndian.Uint32(e[8:12])
		off := binary.LittleEndian.Uint32(e[12:16])
		if uint64(off)+uint64(size) > uint64(len(data)) {
			return nil, fmt.Errorf("image %d exceeds file size", i)
		}
		images = append(images, winIconImage{
			width:    e[0],
			height:   e[1],
			colors:   e[2],
			planes:   binary.LittleEndian.Uint16(e[4:6]),
			bitCount: binary.LittleEndian.Uint16(e[6:8]),
			data:     data[off : off+size],
		})
	}
	return images, nil
}

// winVersionQuad converts a semver string into the four 16-bit FILEVERSION parts, like
// tauri-build's to_winres_version (major.minor.patch.0).
func winVersionQuad(v string) [4]uint16 {
	var q [4]uint16
	base := strings.SplitN(strings.SplitN(strings.TrimPrefix(v, "v"), "-", 2)[0], "+", 2)[0]
	for i, part := range strings.SplitN(base, ".", 3) {
		n, err := strconv.ParseUint(part, 10, 16)
		if err != nil {
			return [4]uint16{}
		}
		q[i] = uint16(n)
	}
	return q
}

// winCompanyName mirrors tauri-build: bundle publisher, else the identifier's second segment.
func winCompanyName(identifier string) string {
	parts := strings.Split(identifier, ".")
	if len(parts) > 1 {
		return parts[1]
	}
	return identifier
}

func utf16z(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u)+2)
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return b
}

func pad4(b *bytes.Buffer) {
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
}

// versionBlock encodes one VS_VERSIONINFO-family block (VS_VERSIONINFO, StringFileInfo,
// StringTable, String, VarFileInfo, Var).
func versionBlock(key string, value []byte, valueLen uint16, textType bool, children ...[]byte) []byte {
	var b bytes.Buffer
	b.Write([]byte{0, 0}) // wLength placeholder
	_ = binary.Write(&b, binary.LittleEndian, valueLen)
	typ := uint16(0)
	if textType {
		typ = 1
	}
	_ = binary.Write(&b, binary.LittleEndian, typ)
	b.Write(utf16z(key))
	pad4(&b)
	b.Write(value)
	for _, c := range children {
		pad4(&b)
		b.Write(c)
	}
	out := b.Bytes()
	binary.LittleEndian.PutUint16(out[0:2], uint16(len(out)))
	return out
}

// buildVersionInfo encodes the RT_VERSION resource tauri-build writes: FILEVERSION and
// PRODUCTVERSION from version, plus CompanyName, FileDescription, FileVersion,
// InternalName, OriginalFilename, ProductName, ProductVersion, and optional LegalCopyright.
func buildVersionInfo(cfg core.Config) []byte {
	q := winVersionQuad(cfg.Version)
	ms := uint32(q[0])<<16 | uint32(q[1])
	ls := uint32(q[2])<<16 | uint32(q[3])
	var fixed bytes.Buffer
	for _, v := range []uint32{
		0xFEEF04BD, 0x00010000, // signature, struct version
		ms, ls, ms, ls, // file version, product version
		0x3F, 0, // flags mask, flags
		0x00040004, 1, 0, // VOS_NT_WINDOWS32, VFT_APP, subtype
		0, 0, // file date
	} {
		_ = binary.Write(&fixed, binary.LittleEndian, v)
	}
	binaryStem := resolveMainBinaryName(cfg)
	companyName := strings.TrimSpace(cfg.Bundle.Publisher)
	if companyName == "" {
		companyName = winCompanyName(cfg.Identifier)
	}
	strs := [][2]string{
		{"CompanyName", companyName},
		{"FileDescription", cfg.ProductName},
		{"FileVersion", cfg.Version},
		{"InternalName", binaryStem},
		{"OriginalFilename", binaryStem + ".exe"},
		{"ProductName", cfg.ProductName},
		{"ProductVersion", cfg.Version},
	}
	if copyright := strings.TrimSpace(cfg.Bundle.Copyright); copyright != "" {
		strs = append(strs, [2]string{"LegalCopyright", copyright})
	}
	var strBlocks [][]byte
	for _, kv := range strs {
		val := utf16z(kv[1])
		strBlocks = append(strBlocks, versionBlock(kv[0], val, uint16(len(val)/2), true))
	}
	table := versionBlock("040904B0", nil, 0, true, strBlocks...)
	stringFileInfo := versionBlock("StringFileInfo", nil, 0, true, table)
	translation := make([]byte, 4)
	binary.LittleEndian.PutUint16(translation[0:2], winLangEnUS)
	binary.LittleEndian.PutUint16(translation[2:4], 1200) // UTF-16
	varBlock := versionBlock("Translation", translation, 4, false)
	varFileInfo := versionBlock("VarFileInfo", nil, 0, true, varBlock)
	return versionBlock("VS_VERSION_INFO", fixed.Bytes(), uint16(fixed.Len()), false, stringFileInfo, varFileInfo)
}

// winMachine returns the COFF machine and the 32-bit RVA relocation type for goarch.
func winMachine(goarch string) (machine uint16, relocType uint16, err error) {
	switch goarch {
	case "amd64":
		return 0x8664, 0x0003, nil // IMAGE_REL_AMD64_ADDR32NB
	case "386":
		return 0x014c, 0x0007, nil // IMAGE_REL_I386_DIR32NB
	case "arm64":
		return 0xAA64, 0x0002, nil // IMAGE_REL_ARM64_ADDR32NB
	default:
		return 0, 0, fmt.Errorf("Windows resources are not supported for GOARCH=%s", goarch)
	}
}

// encodeWindowsSyso writes a COFF object holding a .rsrc section, which the Go linker links
// into the executable when it sits in the main package as *_windows_<arch>.syso.
func encodeWindowsSyso(resources []winResource, goarch string) ([]byte, error) {
	machine, relocType, err := winMachine(goarch)
	if err != nil {
		return nil, err
	}
	// Group resources: type -> id -> data (one language each).
	byType := map[uint16][]winResource{}
	for _, r := range resources {
		byType[r.typ] = append(byType[r.typ], r)
	}
	types := make([]uint16, 0, len(byType))
	for t := range byType {
		types = append(types, t)
		sort.Slice(byType[t], func(i, j int) bool { return byType[t][i].id < byType[t][j].id })
	}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })

	const dirSize, entrySize, dataEntrySize = 16, 8, 16
	// Layout: root dir, type dirs, language dirs, data entries, then data blobs.
	rootSize := dirSize + entrySize*len(types)
	offset := rootSize
	typeDirOff := map[uint16]int{}
	for _, t := range types {
		typeDirOff[t] = offset
		offset += dirSize + entrySize*len(byType[t])
	}
	langDirOff := map[[2]uint16]int{}
	for _, t := range types {
		for _, r := range byType[t] {
			langDirOff[[2]uint16{t, r.id}] = offset
			offset += dirSize + entrySize
		}
	}
	dataEntryOff := map[[2]uint16]int{}
	for _, t := range types {
		for _, r := range byType[t] {
			dataEntryOff[[2]uint16{t, r.id}] = offset
			offset += dataEntrySize
		}
	}
	dataOff := map[[2]uint16]int{}
	for _, t := range types {
		for _, r := range byType[t] {
			offset = (offset + 7) &^ 7
			dataOff[[2]uint16{t, r.id}] = offset
			offset += len(r.data)
		}
	}
	section := make([]byte, (offset+7)&^7)
	le := binary.LittleEndian
	writeDir := func(at, ids int) {
		le.PutUint16(section[at+14:], uint16(ids)) // NumberOfIdEntries
	}
	writeEntry := func(at int, id uint32, target int, subdir bool) {
		le.PutUint32(section[at:], id)
		v := uint32(target)
		if subdir {
			v |= 0x80000000
		}
		le.PutUint32(section[at+4:], v)
	}
	writeDir(0, len(types))
	var relocs []uint32
	for i, t := range types {
		writeEntry(dirSize+entrySize*i, uint32(t), typeDirOff[t], true)
		td := typeDirOff[t]
		writeDir(td, len(byType[t]))
		for j, r := range byType[t] {
			key := [2]uint16{t, r.id}
			writeEntry(td+dirSize+entrySize*j, uint32(r.id), langDirOff[key], true)
			ld := langDirOff[key]
			writeDir(ld, 1)
			writeEntry(ld+dirSize, winLangEnUS, dataEntryOff[key], false)
			de := dataEntryOff[key]
			le.PutUint32(section[de:], uint32(dataOff[key])) // OffsetToData: RVA, relocated
			le.PutUint32(section[de+4:], uint32(len(r.data)))
			relocs = append(relocs, uint32(de))
			copy(section[dataOff[key]:], r.data)
		}
	}

	const fileHeaderSize, sectionHeaderSize, relocSize = 20, 40, 10
	rawPtr := fileHeaderSize + sectionHeaderSize
	relocPtr := rawPtr + len(section)
	symPtr := relocPtr + relocSize*len(relocs)
	var out bytes.Buffer
	characteristics := uint16(0)
	if goarch == "386" {
		characteristics = 0x0100 // IMAGE_FILE_32BIT_MACHINE
	}
	_ = binary.Write(&out, le, struct {
		Machine, NumberOfSections                 uint16
		TimeDateStamp, PointerToSymbolTable, NSym uint32
		SizeOfOptionalHeader, Characteristics     uint16
	}{machine, 1, 0, uint32(symPtr), 1, 0, characteristics})
	if len(relocs) > 0xFFFF {
		return nil, errors.New("too many resource relocations")
	}
	_ = binary.Write(&out, le, struct {
		Name                                                         [8]byte
		VirtualSize, VirtualAddress, SizeOfRawData, PointerToRawData uint32
		PointerToRelocations, PointerToLinenumbers                   uint32
		NumberOfRelocations, NumberOfLinenumbers                     uint16
		Characteristics                                              uint32
	}{
		Name:                 [8]byte{'.', 'r', 's', 'r', 'c'},
		SizeOfRawData:        uint32(len(section)),
		PointerToRawData:     uint32(rawPtr),
		PointerToRelocations: uint32(relocPtr),
		NumberOfRelocations:  uint16(len(relocs)),
		Characteristics:      0x40000040, // IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ
	})
	out.Write(section)
	for _, r := range relocs {
		_ = binary.Write(&out, le, r)         // VirtualAddress
		_ = binary.Write(&out, le, uint32(0)) // SymbolTableIndex (.rsrc)
		_ = binary.Write(&out, le, relocType)
	}
	// Symbol 0: the .rsrc section symbol (IMAGE_SYM_CLASS_STATIC).
	_ = binary.Write(&out, le, struct {
		Name          [8]byte
		Value         uint32
		SectionNumber int16
		Type          uint16
		StorageClass  uint8
		NumAux        uint8
	}{Name: [8]byte{'.', 'r', 's', 'r', 'c'}, SectionNumber: 1, StorageClass: 3})
	_ = binary.Write(&out, le, uint32(4)) // empty string table
	return out.Bytes(), nil
}

// withWindowsResources writes zz_gouri_rsrc_windows_<arch>.syso into appDir for the build and
// removes it afterwards. When the app already ships its own .syso (for example from
// goversioninfo), that file keeps full control of the resources and the returned summary
// says so instead of embedding a second, conflicting .rsrc section.
func withWindowsResources(appDir string, cfg core.Config, goarch string, fn func(summary string) error) error {
	sysoPath := filepath.Join(appDir, winSysoName(goarch))
	// Remove every leftover gouri .syso (an interrupted build for any GOARCH).
	stale, _ := filepath.Glob(filepath.Join(appDir, "zz_gouri_rsrc_windows_*.syso"))
	for _, p := range stale {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove stale %s: %w", filepath.Base(p), err)
		}
	}
	existing, _ := filepath.Glob(filepath.Join(appDir, "*.syso"))
	var linked []string
	for _, e := range existing {
		if sysoLinksFor(filepath.Base(e), "windows", goarch) {
			linked = append(linked, filepath.Base(e))
		}
	}
	if len(linked) > 0 {
		return fn("app-provided " + strings.Join(linked, ", ") + " (gouri build did not embed its own icon/version/manifest)")
	}
	resources, iconSrc, err := buildWindowsResources(appDir, cfg)
	if err != nil {
		return err
	}
	syso, err := encodeWindowsSyso(resources, goarch)
	if err != nil {
		return err
	}
	if err := os.WriteFile(sysoPath, syso, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(sysoPath), err)
	}
	defer os.Remove(sysoPath)
	summary := "version info + Common Controls v6 manifest"
	if iconSrc != "" {
		summary = "icon " + iconSrc + " + " + summary
	} else {
		summary = "no .ico/.png icon found; " + summary
	}
	return fn(summary)
}

// sysoLinksFor reports whether the Go linker would link the .syso file name for goos/goarch,
// following the go/build file name constraints (*_GOOS, *_GOARCH, *_GOOS_GOARCH).
func sysoLinksFor(name, goos, goarch string) bool {
	parts := strings.Split(strings.TrimSuffix(name, ".syso"), "_")
	n := len(parts)
	if n >= 3 && knownGOOS[parts[n-2]] && knownGOARCH[parts[n-1]] {
		return parts[n-2] == goos && parts[n-1] == goarch
	}
	if n >= 2 && knownGOOS[parts[n-1]] {
		return parts[n-1] == goos
	}
	if n >= 2 && knownGOARCH[parts[n-1]] {
		return parts[n-1] == goarch
	}
	return true
}

// knownGOOS and knownGOARCH are go/build's lists of recognised file name suffixes.
var knownGOOS = setOf("aix", "android", "darwin", "dragonfly", "freebsd", "hurd", "illumos", "ios", "js",
	"linux", "nacl", "netbsd", "openbsd", "plan9", "solaris", "wasip1", "windows", "zos")

var knownGOARCH = setOf("386", "amd64", "amd64p32", "arm", "armbe", "arm64", "arm64be", "loong64", "mips",
	"mipsle", "mips64", "mips64le", "mips64p32", "mips64p32le", "ppc", "ppc64", "ppc64le", "riscv",
	"riscv64", "s390", "s390x", "sparc", "sparc64", "wasm")

func setOf(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

func winSysoName(goarch string) string {
	return "zz_gouri_rsrc_windows_" + goarch + ".syso"
}
