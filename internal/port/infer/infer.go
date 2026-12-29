// Copyright (c) 2019 Bojan
// SPDX-License-Identifier: MIT
//
// Translated from infer 0.22.0 (src/lib.rs, src/map.rs, src/matchers/*.rs).
// Note: CFB CLSID inspection for OLE2 DOC/XLS/PPT (infer's `cfb` crate under
// `feature = "std"`) is behind the optional OLE2Classifier hook to avoid adding
// a new Go dependency.

package infer

import (
	"bytes"
	"encoding/binary"
)

// MatcherType categorizes detected file types matching infer::MatcherType.
type MatcherType uint8

const (
	MatcherApp MatcherType = iota
	MatcherArchive
	MatcherAudio
	MatcherBook
	MatcherDoc
	MatcherFont
	MatcherImage
	MatcherText
	MatcherVideo
	MatcherCustom
)

// Type describes a detected file type matching infer::Type.
type Type struct {
	MatcherType MatcherType
	MimeType    string
	Extension   string
}

type matcherEntry struct {
	typ     Type
	matcher func([]byte) bool
}

// OLE2Classifier optionally classifies OLE2 Compound File Binary buffers into
// "doc", "xls", or "ppt" (matching infer 0.22.0's `cfb` CLSID lookup).
// When nil, OLE2 buffers are not classified as doc/xls/ppt and fall through to
// subsequent matchers (matching infer's behavior when CFB parsing fails).
var OLE2Classifier func(buf []byte) string

var matcherMap = []matcherEntry{
	// Application
	{Type{MatcherApp, "application/wasm", "wasm"}, isWasm},
	{Type{MatcherApp, "application/x-executable", "elf"}, isELF},
	{Type{MatcherApp, "application/vnd.microsoft.portable-executable", "exe"}, isExe},
	{Type{MatcherApp, "application/vnd.microsoft.portable-executable", "dll"}, isExe},
	{Type{MatcherApp, "application/java", "class"}, isJava},
	{Type{MatcherApp, "application/x-llvm", "bc"}, isLLVM},
	{Type{MatcherApp, "application/x-mach-binary", "mach"}, isMach},
	{Type{MatcherApp, "application/vnd.android.dex", "dex"}, isDex},
	{Type{MatcherApp, "application/vnd.android.dey", "dey"}, isDey},
	{Type{MatcherApp, "application/x-x509-ca-cert", "der"}, isDER},
	{Type{MatcherApp, "application/x-executable", "obj"}, isCOFF},
	{Type{MatcherApp, "application/x-x509-ca-cert", "pem"}, isPEM},
	{Type{MatcherApp, "application/x-qemu-disk", "qcow2"}, isQCOW2},
	// Book
	{Type{MatcherBook, "application/epub+zip", "epub"}, isEPUB},
	{Type{MatcherBook, "application/x-mobipocket-ebook", "mobi"}, isMobi},
	// Image
	{Type{MatcherImage, "image/jpeg", "jpg"}, isJPEG},
	{Type{MatcherImage, "image/jp2", "jp2"}, isJPEG2000},
	{Type{MatcherImage, "image/png", "png"}, isPNG},
	{Type{MatcherImage, "image/gif", "gif"}, isGIF},
	{Type{MatcherImage, "image/webp", "webp"}, isWebP},
	{Type{MatcherImage, "image/x-canon-cr2", "cr2"}, isCR2},
	{Type{MatcherImage, "image/tiff", "tif"}, isTIFF},
	{Type{MatcherImage, "image/bmp", "bmp"}, isBMP},
	{Type{MatcherImage, "image/vnd.ms-photo", "jxr"}, isJXR},
	{Type{MatcherImage, "image/vnd.adobe.photoshop", "psd"}, isPSD},
	{Type{MatcherImage, "image/vnd.microsoft.icon", "ico"}, isICO},
	{Type{MatcherImage, "image/heif", "heif"}, isHEIF},
	{Type{MatcherImage, "image/avif", "avif"}, isAVIF},
	{Type{MatcherImage, "image/jxl", "jxl"}, isJXL},
	{Type{MatcherImage, "image/openraster", "ora"}, isORA},
	{Type{MatcherImage, "image/vnd.djvu", "djvu"}, isDjVu},
	{Type{MatcherImage, "image/vnd.dwg", "dwg"}, isDWG},
	// Video
	{Type{MatcherVideo, "video/mp4", "mp4"}, isMP4},
	{Type{MatcherVideo, "video/x-m4v", "m4v"}, isM4V},
	{Type{MatcherVideo, "video/x-matroska", "mkv"}, isMKV},
	{Type{MatcherVideo, "video/webm", "webm"}, isWebM},
	{Type{MatcherVideo, "video/quicktime", "mov"}, isMOV},
	{Type{MatcherVideo, "video/x-msvideo", "avi"}, isAVI},
	{Type{MatcherVideo, "video/x-ms-wmv", "wmv"}, isWMV},
	{Type{MatcherVideo, "video/mpeg", "mpg"}, isMPEG},
	{Type{MatcherVideo, "video/x-flv", "flv"}, isFLV},
	// Audio
	{Type{MatcherAudio, "audio/midi", "midi"}, isMIDI},
	{Type{MatcherAudio, "audio/mpeg", "mp3"}, isMP3},
	{Type{MatcherAudio, "audio/m4a", "m4a"}, isM4A},
	// opus has to come before ogg
	{Type{MatcherAudio, "audio/opus", "opus"}, isOggOpus},
	{Type{MatcherAudio, "audio/ogg", "ogg"}, isOgg},
	{Type{MatcherAudio, "audio/x-flac", "flac"}, isFLAC},
	{Type{MatcherAudio, "audio/x-wav", "wav"}, isWAV},
	{Type{MatcherAudio, "audio/amr", "amr"}, isAMR},
	{Type{MatcherAudio, "audio/aac", "aac"}, isAAC},
	{Type{MatcherAudio, "audio/x-aiff", "aiff"}, isAIFF},
	{Type{MatcherAudio, "audio/x-dsf", "dsf"}, isDSF},
	{Type{MatcherAudio, "audio/x-ape", "ape"}, isAPE},
	// Font
	{Type{MatcherFont, "application/font-woff", "woff"}, isWOFF},
	{Type{MatcherFont, "application/font-woff", "woff2"}, isWOFF2},
	{Type{MatcherFont, "application/font-sfnt", "ttf"}, isTTF},
	{Type{MatcherFont, "application/font-sfnt", "otf"}, isOTF},
	// Document
	{Type{MatcherDoc, "application/msword", "doc"}, isDOC},
	{Type{MatcherDoc, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "docx"}, isDOCX},
	{Type{MatcherDoc, "application/vnd.ms-excel", "xls"}, isXLS},
	{Type{MatcherDoc, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "xlsx"}, isXLSX},
	{Type{MatcherDoc, "application/vnd.ms-powerpoint", "ppt"}, isPPT},
	{Type{MatcherDoc, "application/vnd.openxmlformats-officedocument.presentationml.presentation", "pptx"}, isPPTX},
	// OpenDocument
	{Type{MatcherDoc, "application/vnd.oasis.opendocument.text", "odt"}, isODT},
	{Type{MatcherDoc, "application/vnd.oasis.opendocument.spreadsheet", "ods"}, isODS},
	{Type{MatcherDoc, "application/vnd.oasis.opendocument.presentation", "odp"}, isODP},
	// Archive
	{Type{MatcherArchive, "application/epub+zip", "epub"}, isEPUB},
	{Type{MatcherArchive, "application/zip", "zip"}, isZIP},
	{Type{MatcherArchive, "application/x-tar", "tar"}, isTar},
	{Type{MatcherArchive, "application/x-par2", "par2"}, isPAR2},
	{Type{MatcherArchive, "application/vnd.rar", "rar"}, isRAR},
	{Type{MatcherArchive, "application/gzip", "gz"}, isGZ},
	{Type{MatcherArchive, "application/x-bzip2", "bz2"}, isBZ2},
	{Type{MatcherArchive, "application/vnd.bzip3", "bz3"}, isBZ3},
	{Type{MatcherArchive, "application/x-7z-compressed", "7z"}, is7Z},
	{Type{MatcherArchive, "application/x-xz", "xz"}, isXZ},
	{Type{MatcherArchive, "application/pdf", "pdf"}, isPDF},
	{Type{MatcherArchive, "application/x-shockwave-flash", "swf"}, isSWF},
	{Type{MatcherArchive, "application/rtf", "rtf"}, isRTF},
	{Type{MatcherArchive, "application/octet-stream", "eot"}, isEOT},
	{Type{MatcherArchive, "application/postscript", "ps"}, isPS},
	{Type{MatcherArchive, "application/vnd.sqlite3", "sqlite"}, isSQLite},
	{Type{MatcherArchive, "application/x-nintendo-nes-rom", "nes"}, isNES},
	{Type{MatcherArchive, "application/x-google-chrome-extension", "crx"}, isCRX},
	{Type{MatcherArchive, "application/vnd.ms-cab-compressed", "cab"}, isCAB},
	{Type{MatcherArchive, "application/vnd.debian.binary-package", "deb"}, isDEB},
	{Type{MatcherArchive, "application/x-unix-archive", "ar"}, isAR},
	{Type{MatcherArchive, "application/x-compress", "Z"}, isZ},
	{Type{MatcherArchive, "application/x-lzip", "lz"}, isLZ},
	{Type{MatcherArchive, "application/x-rpm", "rpm"}, isRPM},
	{Type{MatcherArchive, "application/dicom", "dcm"}, isDCM},
	{Type{MatcherArchive, "application/zstd", "zst"}, isZST},
	{Type{MatcherArchive, "application/x-lz4", "lz4"}, isLZ4},
	{Type{MatcherArchive, "application/x-ole-storage", "msi"}, isMSI},
	{Type{MatcherArchive, "application/x-cpio", "cpio"}, isCPIO},
	// Text
	{Type{MatcherText, "text/html", "html"}, isHTML},
	{Type{MatcherText, "text/xml", "xml"}, isXML},
	{Type{MatcherText, "text/x-shellscript", "sh"}, isShellScript},
}

// Get returns the detected file Type for buf, matching infer::get.
func Get(buf []byte) (Type, bool) {
	return detect(matcherMap, buf)
}

func detect(entries []matcherEntry, buf []byte) (Type, bool) {
	for _, entry := range entries {
		if entry.matcher(buf) {
			return entry.typ, true
		}
	}
	return Type{}, false
}

func compareBytes(slice, sub []byte, startOffset int) bool {
	if startOffset < 0 || startOffset+len(sub) > len(slice) {
		return false
	}
	return bytes.Equal(slice[startOffset:startOffset+len(sub)], sub)
}

func eqIgnoreASCIICase(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 0x20
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 0x20
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// app.rs
func isWasm(buf []byte) bool {
	return len(buf) >= 8 &&
		buf[0] == 0x00 && buf[1] == 0x61 && buf[2] == 0x73 && buf[3] == 0x6D &&
		buf[4] == 0x01 && buf[5] == 0x00 && buf[6] == 0x00 && buf[7] == 0x00
}
func isExe(buf []byte) bool { return len(buf) > 1 && buf[0] == 0x4D && buf[1] == 0x5A }
func isELF(buf []byte) bool {
	return len(buf) > 52 && buf[0] == 0x7F && buf[1] == 0x45 && buf[2] == 0x4C && buf[3] == 0x46
}
func isJava(buf []byte) bool {
	if len(buf) < 8 || buf[0] != 0xCA || buf[1] != 0xFE || buf[2] != 0xBA || buf[3] != 0xBE {
		return false
	}
	if binary.BigEndian.Uint32(buf[4:8]) < 45 {
		return false
	}
	return binary.BigEndian.Uint16(buf[6:8]) >= 45
}
func isLLVM(buf []byte) bool { return len(buf) >= 2 && buf[0] == 0x42 && buf[1] == 0x43 }
func isMach(buf []byte) bool {
	if len(buf) < 4 {
		return false
	}
	if (buf[0] == 0xCF || buf[0] == 0xCE) && buf[1] == 0xFA && buf[2] == 0xED && buf[3] == 0xFE {
		return true
	}
	if buf[0] == 0xFE && buf[1] == 0xED && buf[2] == 0xFA && (buf[3] == 0xCF || buf[3] == 0xCE) {
		return true
	}
	if buf[0] == 0xCA && buf[1] == 0xFE && buf[2] == 0xBA && buf[3] == 0xBE && len(buf) >= 8 {
		return binary.BigEndian.Uint32(buf[4:8]) < 45
	}
	return false
}
func isDex(buf []byte) bool {
	return len(buf) > 36 && buf[0] == 0x64 && buf[1] == 0x65 && buf[2] == 0x78 && buf[3] == 0x0A && buf[36] == 0x70
}
func isDey(buf []byte) bool {
	return len(buf) > 100 && buf[0] == 0x64 && buf[1] == 0x65 && buf[2] == 0x79 && buf[3] == 0x0A && isDex(buf[40:100])
}
func isDER(buf []byte) bool { return len(buf) > 2 && buf[0] == 0x30 && buf[1] == 0x82 }
func isCOFF(buf []byte) bool {
	return len(buf) > 2 &&
		((buf[0] == 0x64 && buf[1] == 0x86) ||
			(buf[0] == 0x4C && buf[1] == 0x01) ||
			(buf[0] == 0x00 && buf[1] == 0x02))
}
func isPEM(buf []byte) bool {
	return len(buf) > 11 && bytes.HasPrefix(buf, []byte("-----BEGIN "))
}
func isQCOW2(buf []byte) bool {
	return len(buf) > 4 && buf[0] == 'Q' && buf[1] == 'F' && buf[2] == 'I' && buf[3] == 0xFB
}

// book.rs
func isEPUB(buf []byte) bool {
	return len(buf) > 57 &&
		buf[0] == 0x50 && buf[1] == 0x4B && buf[2] == 0x03 && buf[3] == 0x04 &&
		bytes.Equal(buf[30:58], []byte("mimetypeapplication/epub+zip"))
}
func isMobi(buf []byte) bool {
	return len(buf) > 67 && bytes.Equal(buf[60:68], []byte("BOOKMOBI"))
}

// image.rs
func isJPEG(buf []byte) bool {
	return len(buf) > 2 && buf[0] == 0xFF && buf[1] == 0xD8 && buf[2] == 0xFF
}
func isJPEG2000(buf []byte) bool {
	return len(buf) > 12 &&
		bytes.Equal(buf[:13], []byte{0x0, 0x0, 0x0, 0xC, 0x6A, 0x50, 0x20, 0x20, 0xD, 0xA, 0x87, 0xA, 0x0})
}
func isPNG(buf []byte) bool {
	return len(buf) > 3 && buf[0] == 0x89 && buf[1] == 0x50 && buf[2] == 0x4E && buf[3] == 0x47
}
func isGIF(buf []byte) bool {
	return len(buf) > 2 && buf[0] == 0x47 && buf[1] == 0x49 && buf[2] == 0x46
}
func isWebP(buf []byte) bool {
	return len(buf) > 11 && buf[8] == 0x57 && buf[9] == 0x45 && buf[10] == 0x42 && buf[11] == 0x50
}
func isCR2(buf []byte) bool {
	return len(buf) > 10 &&
		((buf[0] == 0x49 && buf[1] == 0x49 && buf[2] == 0x2A && buf[3] == 0x0) ||
			(buf[0] == 0x4D && buf[1] == 0x4D && buf[2] == 0x0 && buf[3] == 0x2A)) &&
		buf[8] == 0x43 && buf[9] == 0x52 && buf[10] == 0x02
}
func isTIFF(buf []byte) bool {
	return len(buf) > 9 &&
		((buf[0] == 0x49 && buf[1] == 0x49 && buf[2] == 0x2A && buf[3] == 0x0) ||
			(buf[0] == 0x4D && buf[1] == 0x4D && buf[2] == 0x0 && buf[3] == 0x2A)) &&
		buf[8] != 0x43 && buf[9] != 0x52 && !isCR2(buf)
}
func isBMP(buf []byte) bool { return len(buf) > 1 && buf[0] == 0x42 && buf[1] == 0x4D }
func isJXR(buf []byte) bool {
	return len(buf) > 2 && buf[0] == 0x49 && buf[1] == 0x49 && buf[2] == 0xBC
}
func isPSD(buf []byte) bool {
	return len(buf) > 3 && buf[0] == 0x38 && buf[1] == 0x42 && buf[2] == 0x50 && buf[3] == 0x53
}
func isICO(buf []byte) bool {
	return len(buf) > 3 && buf[0] == 0x00 && buf[1] == 0x00 && buf[2] == 0x01 && buf[3] == 0x00
}
func isJXL(buf []byte) bool {
	return (len(buf) > 2 && buf[0] == 0xFF && buf[1] == 0x0A) ||
		(len(buf) > 12 && bytes.Equal(buf[:12], []byte{0x0, 0x0, 0x0, 0x0C, 0x4A, 0x58, 0x4C, 0x20, 0x0D, 0x0A, 0x87, 0x0A}))
}
func isISOBMFF(buf []byte) bool {
	if len(buf) < 16 || !bytes.Equal(buf[4:8], []byte("ftyp")) {
		return false
	}
	ftypLen := int(binary.BigEndian.Uint32(buf[0:4]))
	return len(buf) >= ftypLen
}
func checkISOBMFFBrands(buf []byte, check func(major []byte, compat []byte) bool) bool {
	if !isISOBMFF(buf) {
		return false
	}
	ftypLen := int(binary.BigEndian.Uint32(buf[0:4]))
	major := buf[8:12]
	if check(major, nil) {
		return true
	}
	nCompat := (ftypLen / 4) - 4
	if nCompat < 0 {
		nCompat = 0
	}
	rest := buf[16:]
	for i := 0; i < nCompat && (i+1)*4 <= len(rest); i++ {
		if check(nil, rest[i*4:(i+1)*4]) {
			return true
		}
	}
	return false
}
func isHEIF(buf []byte) bool {
	if len(buf) == 0 || !isISOBMFF(buf) {
		return false
	}
	major := buf[8:12]
	if bytes.Equal(major, []byte("heic")) || bytes.Equal(major, []byte("heix")) {
		return true
	}
	if bytes.Equal(major, []byte("mif1")) || bytes.Equal(major, []byte("msf1")) {
		return checkISOBMFFBrands(buf, func(_ []byte, c []byte) bool {
			return bytes.Equal(c, []byte("heic"))
		})
	}
	return false
}
func isAVIF(buf []byte) bool {
	if len(buf) == 0 || !isISOBMFF(buf) {
		return false
	}
	return checkISOBMFFBrands(buf, func(major, c []byte) bool {
		b := major
		if b == nil {
			b = c
		}
		return bytes.Equal(b, []byte("avif")) || bytes.Equal(b, []byte("avis"))
	})
}
func isORA(buf []byte) bool {
	return len(buf) > 57 &&
		buf[0] == 0x50 && buf[1] == 0x4B && buf[2] == 0x03 && buf[3] == 0x04 &&
		bytes.Equal(buf[30:54], []byte("mimetypeimage/openraster"))
}
func isDjVu(buf []byte) bool {
	return len(buf) > 14 &&
		bytes.Equal(buf[:8], []byte("AT&TFORM")) &&
		bytes.Equal(buf[12:15], []byte("DJV"))
}
func isDWG(buf []byte) bool {
	if len(buf) < 6 {
		return false
	}
	switch string(buf[:6]) {
	case "MC0.0\x00", "AC1.2\x00", "AC1.3\x00", "AC1.40", "AC1.50", "AC2.10", "AC2.21", "AC2.22",
		"AC1001", "AC1002", "AC1003", "AC1004", "AC1006", "AC1009", "AC1012", "AC1013",
		"AC1014", "AC1015", "AC1018", "AC1021", "AC1024", "AC1027", "AC1032", "AC1035":
		return true
	}
	return false
}

// video.rs
func isM4V(buf []byte) bool {
	return len(buf) > 10 && bytes.Equal(buf[4:11], []byte("ftypM4V"))
}
func isMKV(buf []byte) bool {
	return len(buf) > 256 &&
		buf[0] == 0x1a && buf[1] == 0x45 && buf[2] == 0xdf && buf[3] == 0xa3 &&
		bytes.Contains(buf[:256], []byte("\x42\x82\x88matroska"))
}
func isWebM(buf []byte) bool {
	return len(buf) > 256 &&
		buf[0] == 0x1a && buf[1] == 0x45 && buf[2] == 0xdf && buf[3] == 0xa3 &&
		bytes.Contains(buf[:256], []byte("\x42\x82\x84webm"))
}
func isMOV(buf []byte) bool {
	return len(buf) > 15 &&
		(bytes.Equal(buf[4:12], []byte("ftypqt  ")) ||
			bytes.Equal(buf[4:8], []byte("moov")) ||
			bytes.Equal(buf[4:8], []byte("mdat")) ||
			bytes.Equal(buf[12:16], []byte("mdat")))
}
func isAVI(buf []byte) bool {
	return len(buf) > 10 &&
		bytes.Equal(buf[0:4], []byte("RIFF")) &&
		bytes.Equal(buf[8:11], []byte("AVI"))
}
func isWMV(buf []byte) bool {
	return len(buf) > 9 &&
		bytes.Equal(buf[:10], []byte{0x30, 0x26, 0xB2, 0x75, 0x8E, 0x66, 0xCF, 0x11, 0xA6, 0xD9})
}
func isMPEG(buf []byte) bool {
	return len(buf) > 3 && buf[0] == 0x0 && buf[1] == 0x0 && buf[2] == 0x1 && buf[3] >= 0xB0 && buf[3] <= 0xBF
}
func isFLV(buf []byte) bool {
	return len(buf) > 3 && buf[0] == 0x46 && buf[1] == 0x4C && buf[2] == 0x56 && buf[3] == 0x01
}
func isMP4(buf []byte) bool {
	if len(buf) <= 11 || !bytes.Equal(buf[4:8], []byte("ftyp")) {
		return false
	}
	switch string(buf[8:12]) {
	case "avc1", "dash", "iso2", "iso3", "iso4", "iso5", "iso6", "isom",
		"mmp4", "mp41", "mp42", "mp4v", "mp71", "MSNV",
		"NDAS", "NDSC", "NSDC", "NDSH", "NDSM", "NDSP", "NDSS",
		"NDXC", "NDXH", "NDXM", "NDXP", "NDXS", "F4V ", "F4P ":
		return true
	}
	return false
}

// audio.rs
func isMIDI(buf []byte) bool { return len(buf) > 3 && bytes.Equal(buf[:4], []byte("MThd")) }
func isMP3(buf []byte) bool {
	return len(buf) > 2 &&
		((buf[0] == 0x49 && buf[1] == 0x44 && buf[2] == 0x33) ||
			(buf[0] == 0xFF && (buf[1] == 0xFB || buf[1] == 0xF3 || buf[1] == 0xF2)))
}
func isM4A(buf []byte) bool {
	return len(buf) > 10 &&
		(bytes.Equal(buf[4:11], []byte("ftypM4A")) || bytes.Equal(buf[0:4], []byte("M4A ")))
}
func isOgg(buf []byte) bool { return len(buf) > 3 && bytes.Equal(buf[:4], []byte("OggS")) }
func isOggOpus(buf []byte) bool {
	return isOgg(buf) && len(buf) > 35 && bytes.Equal(buf[28:36], []byte("OpusHead"))
}
func isFLAC(buf []byte) bool { return len(buf) > 3 && bytes.Equal(buf[:4], []byte("fLaC")) }
func isWAV(buf []byte) bool {
	return len(buf) > 11 && bytes.Equal(buf[:4], []byte("RIFF")) && bytes.Equal(buf[8:12], []byte("WAVE"))
}
func isAMR(buf []byte) bool { return len(buf) > 11 && bytes.Equal(buf[:6], []byte("#!AMR\n")) }
func isAAC(buf []byte) bool { return len(buf) > 1 && buf[0] == 0xFF && (buf[1] == 0xF1 || buf[1] == 0xF9) }
func isAIFF(buf []byte) bool {
	return len(buf) > 11 && bytes.Equal(buf[:4], []byte("FORM")) && bytes.Equal(buf[8:12], []byte("AIFF"))
}
func isDSF(buf []byte) bool { return len(buf) > 4 && bytes.Equal(buf[:4], []byte("DSD ")) }
func isAPE(buf []byte) bool { return len(buf) > 4 && bytes.Equal(buf[:4], []byte("MAC ")) }

// font.rs
func isWOFF(buf []byte) bool {
	return len(buf) > 7 && bytes.Equal(buf[:8], []byte{0x77, 0x4F, 0x46, 0x46, 0x00, 0x01, 0x00, 0x00})
}
func isWOFF2(buf []byte) bool {
	return len(buf) > 7 && bytes.Equal(buf[:8], []byte{0x77, 0x4F, 0x46, 0x32, 0x00, 0x01, 0x00, 0x00})
}
func isTTF(buf []byte) bool {
	return len(buf) > 4 && bytes.Equal(buf[:5], []byte{0x00, 0x01, 0x00, 0x00, 0x00})
}
func isOTF(buf []byte) bool {
	return len(buf) > 4 && bytes.Equal(buf[:5], []byte{0x4F, 0x54, 0x54, 0x4F, 0x00})
}

// doc.rs
func ole2(buf []byte) string {
	if OLE2Classifier == nil || !compareBytes(buf, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, 0) {
		return ""
	}
	return OLE2Classifier(buf)
}
func isDOC(buf []byte) bool { return ole2(buf) == "doc" }
func isXLS(buf []byte) bool { return ole2(buf) == "xls" }
func isPPT(buf []byte) bool { return ole2(buf) == "ppt" }
func checkMSOOXML(buf []byte, offset int) string {
	if compareBytes(buf, []byte("word/"), offset) {
		return "docx"
	}
	if compareBytes(buf, []byte("ppt/"), offset) {
		return "pptx"
	}
	if compareBytes(buf, []byte("xl/"), offset) {
		return "xlsx"
	}
	return ""
}
func searchPK(buf []byte, start, span int) int {
	end := start + span
	if end > len(buf) {
		end = len(buf)
	}
	if start < 0 || start >= end {
		return -1
	}
	return bytes.Index(buf[start:end], []byte{'P', 'K', 0x03, 0x04})
}
func msooxml(buf []byte) string {
	if !compareBytes(buf, []byte{'P', 'K', 0x03, 0x04}, 0) {
		return ""
	}
	if v := checkMSOOXML(buf, 0x1E); v != "" {
		return v
	}
	if !compareBytes(buf, []byte("[Content_Types].xml"), 0x1E) &&
		!compareBytes(buf, []byte("_rels/.rels"), 0x1E) &&
		!compareBytes(buf, []byte("docProps"), 0x1E) {
		return ""
	}
	if len(buf) < 22 {
		return ""
	}
	start := int(uint64(binary.LittleEndian.Uint32(buf[18:22])) + 49)
	idx := searchPK(buf, start, 6000)
	if idx < 0 {
		return ""
	}
	start += idx + 4 + 26
	idx = searchPK(buf, start, 6000)
	if idx < 0 {
		return ""
	}
	start += idx + 4 + 26
	if checkMSOOXML(buf, start) == "" {
		return ""
	}
	start += 26
	idx = searchPK(buf, start, 6000)
	if idx < 0 {
		return "ooxml"
	}
	start += idx + 4 + 26
	if v := checkMSOOXML(buf, start); v != "" {
		return v
	}
	return "ooxml"
}
func isDOCX(buf []byte) bool { return msooxml(buf) == "docx" }
func isXLSX(buf []byte) bool { return msooxml(buf) == "xlsx" }
func isPPTX(buf []byte) bool { return msooxml(buf) == "pptx" }

// odf.rs
func odf(buf []byte) string {
	if !compareBytes(buf, []byte{'P', 'K', 0x03, 0x04}, 0) || !compareBytes(buf, []byte("mimetype"), 0x1E) {
		return ""
	}
	if compareBytes(buf, []byte("vnd.oasis.opendocument.text"), 0x32) {
		return "odt"
	}
	if compareBytes(buf, []byte("vnd.oasis.opendocument.spreadsheet"), 0x32) {
		return "ods"
	}
	if compareBytes(buf, []byte("vnd.oasis.opendocument.presentation"), 0x32) {
		return "odp"
	}
	return ""
}
func isODT(buf []byte) bool { return odf(buf) == "odt" }
func isODS(buf []byte) bool { return odf(buf) == "ods" }
func isODP(buf []byte) bool { return odf(buf) == "odp" }

// archive.rs
func isZIP(buf []byte) bool {
	if len(buf) <= 3 || buf[0] != 0x50 || buf[1] != 0x4B {
		return false
	}
	if (buf[2] == 0x3 && buf[3] == 0x4) || (buf[2] == 0x5 && buf[3] == 0x6) || (buf[2] == 0x7 && buf[3] == 0x8) {
		return true
	}
	return len(buf) > 7 && buf[2] == 0x30 && buf[3] == 0x30 && buf[4] == 0x50 && buf[5] == 0x4B && buf[6] == 0x3 && buf[7] == 0x4
}
func isTar(buf []byte) bool { return len(buf) > 261 && bytes.Equal(buf[257:262], []byte("ustar")) }
func isPAR2(buf []byte) bool {
	return len(buf) > 8 && bytes.Equal(buf[:8], []byte{0x50, 0x41, 0x52, 0x32, 0x00, 0x50, 0x4B, 0x54})
}
func isRAR(buf []byte) bool {
	return len(buf) > 6 && bytes.Equal(buf[:6], []byte{0x52, 0x61, 0x72, 0x21, 0x1A, 0x7}) && (buf[6] == 0 || buf[6] == 1)
}
func isGZ(buf []byte) bool  { return len(buf) > 2 && buf[0] == 0x1F && buf[1] == 0x8B && buf[2] == 0x8 }
func isBZ2(buf []byte) bool { return len(buf) > 2 && buf[0] == 0x42 && buf[1] == 0x5A && buf[2] == 0x68 }
func isBZ3(buf []byte) bool { return len(buf) > 4 && bytes.Equal(buf[:5], []byte("BZ3v1")) }
func is7Z(buf []byte) bool {
	return len(buf) > 5 && bytes.Equal(buf[:6], []byte{0x37, 0x7A, 0xBC, 0xAF, 0x27, 0x1C})
}
func isPDF(buf []byte) bool {
	limit := len(buf)
	if limit > 1024 {
		limit = 1024
	}
	if limit < 4 {
		return false
	}
	return bytes.Contains(buf[:limit], []byte("%PDF"))
}
func isSWF(buf []byte) bool {
	return len(buf) > 2 && (buf[0] == 0x43 || buf[0] == 0x46) && buf[1] == 0x57 && buf[2] == 0x53
}
func isRTF(buf []byte) bool { return len(buf) > 4 && bytes.Equal(buf[:5], []byte("{\\rtf")) }
func isNES(buf []byte) bool {
	return len(buf) > 3 && buf[0] == 0x4E && buf[1] == 0x45 && buf[2] == 0x53 && buf[3] == 0x1A
}
func isCRX(buf []byte) bool { return len(buf) > 3 && bytes.Equal(buf[:4], []byte("Cr24")) }
func isCAB(buf []byte) bool {
	return len(buf) > 3 && (bytes.Equal(buf[:4], []byte("MSCF")) || bytes.Equal(buf[:4], []byte("ISc(")))
}
func isEOT(buf []byte) bool {
	return len(buf) > 35 && buf[34] == 0x4C && buf[35] == 0x50 &&
		((buf[8] == 0x02 && buf[9] == 0x00 && buf[10] == 0x01) ||
			(buf[8] == 0x01 && buf[9] == 0x00 && buf[10] == 0x00) ||
			(buf[8] == 0x02 && buf[9] == 0x00 && buf[10] == 0x02))
}
func isPS(buf []byte) bool { return len(buf) > 1 && buf[0] == 0x25 && buf[1] == 0x21 }
func isXZ(buf []byte) bool {
	return len(buf) > 5 && bytes.Equal(buf[:6], []byte{0xFD, 0x37, 0x7A, 0x58, 0x5A, 0x00})
}
func isSQLite(buf []byte) bool { return len(buf) > 3 && bytes.Equal(buf[:4], []byte("SQLi")) }
func isDEB(buf []byte) bool {
	return len(buf) > 20 && bytes.Equal(buf[:21], []byte("!<arch>\ndebian-binary"))
}
func isAR(buf []byte) bool { return len(buf) > 6 && bytes.Equal(buf[:7], []byte("!<arch>")) }
func isZ(buf []byte) bool  { return len(buf) > 1 && buf[0] == 0x1F && (buf[1] == 0xA0 || buf[1] == 0x9D) }
func isLZ(buf []byte) bool { return len(buf) > 3 && bytes.Equal(buf[:4], []byte("LZIP")) }
func isRPM(buf []byte) bool {
	return len(buf) > 96 && buf[0] == 0xED && buf[1] == 0xAB && buf[2] == 0xEE && buf[3] == 0xDB
}
func isDCM(buf []byte) bool { return len(buf) > 131 && bytes.Equal(buf[128:132], []byte("DICM")) }

const (
	zstdSkipStart uint32 = 0x184D2A50
	zstdSkipMask  uint32 = 0xFFFFFFF0
)

func isZST(buf []byte) bool {
	frame := buf
	for {
		if len(frame) > 3 && frame[0] == 0x28 && frame[1] == 0xB5 && frame[2] == 0x2F && frame[3] == 0xFD {
			return true
		}
		if len(frame) < 8 {
			return false
		}
		magic := binary.LittleEndian.Uint32(frame[:4])
		if magic&zstdSkipMask != zstdSkipStart {
			return false
		}
		dataLen := uint64(binary.LittleEndian.Uint32(frame[4:8]))
		if uint64(len(frame)) < 8+dataLen {
			return false
		}
		frame = frame[8+dataLen:]
	}
}
func isLZ4(buf []byte) bool {
	frame := buf
	for {
		if len(frame) > 3 && frame[0] == 0x04 && frame[1] == 0x22 && frame[2] == 0x4D && frame[3] == 0x18 {
			return true
		}
		if len(frame) < 8 {
			return false
		}
		magic := binary.LittleEndian.Uint32(frame[:4])
		if magic&zstdSkipMask != zstdSkipStart {
			return false
		}
		dataLen := uint64(binary.LittleEndian.Uint32(frame[4:8]))
		if uint64(len(frame)) < 8+dataLen {
			return false
		}
		frame = frame[8+dataLen:]
	}
}
func isMSI(buf []byte) bool {
	return len(buf) > 7 && bytes.Equal(buf[:8], []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1})
}
func isCPIO(buf []byte) bool {
	return (len(buf) > 1 && ((buf[0] == 0xC7 && buf[1] == 0x71) || (buf[0] == 0x71 && buf[1] == 0xC7))) ||
		(len(buf) > 6 && bytes.Equal(buf[:6], []byte("070701")))
}

// text.rs
var htmlPrefixes = [][]byte{
	[]byte("<!DOCTYPE HTML"), []byte("<HTML"), []byte("<HEAD"), []byte("<SCRIPT"),
	[]byte("<IFRAME"), []byte("<H1"), []byte("<DIV"), []byte("<FONT"),
	[]byte("<TABLE"), []byte("<A"), []byte("<STYLE"), []byte("<TITLE"),
	[]byte("<B"), []byte("<BODY"), []byte("<BR"), []byte("<P"), []byte("<!--"),
}

func trimStartWhitespace(buf []byte) []byte {
	for len(buf) > 0 {
		switch buf[0] {
		case 0x09, 0x0A, 0x0C, 0x0D, 0x20:
			buf = buf[1:]
		default:
			return buf
		}
	}
	return buf
}
func trimStartBOM(buf []byte) []byte {
	for len(buf) >= 3 {
		if buf[0] == 0xEF && buf[1] == 0xBB && buf[2] == 0xBF {
			buf = buf[3:]
		} else if (buf[0] == 0xFE && buf[1] == 0xFF) || (buf[0] == 0xFF && buf[1] == 0xFE) {
			buf = buf[2:]
		} else {
			break
		}
	}
	return buf
}
func isHTML(buf []byte) bool {
	buf = trimStartWhitespace(buf)
	for _, val := range htmlPrefixes {
		if len(buf) > len(val) && eqIgnoreASCIICase(buf[:len(val)], val) {
			if buf[len(val)] == 0x20 || buf[len(val)] == 0x3E {
				return true
			}
		}
	}
	return false
}
func isXML(buf []byte) bool {
	buf = trimStartBOM(trimStartWhitespace(buf))
	val := []byte("<?xml")
	return len(buf) >= len(val) && eqIgnoreASCIICase(buf[:len(val)], val)
}
func isShellScript(buf []byte) bool {
	return len(buf) > 2 && buf[0] == '#' && buf[1] == '!'
}
