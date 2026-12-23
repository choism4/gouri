// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/process.rs.
//
// Executable resolution and restart behavior (matching upstream +
// tauri-utils 2.10.4 platform/starting_binary.rs):
//   - Linux AppImage: when Env.AppImage is set, CurrentBinary returns that path
//     directly without reading StartupBinary().
//   - Startup path capture: StartupBinary() must be captured ONCE by the
//     platform layer before main (canonicalized even when symlinks are allowed,
//     checking original macOS ancestors for symlinks unless AllowSymlinkMacOS()
//     is true). Both success and failure are cached for the process lifetime.
//     If an updater deletes or replaces the executable on disk after startup,
//     Restart still attempts the original canonical pathname (and exits 0 if
//     spawn fails). A relative path returned by an adapter would depend on the
//     eventual working directory; platform adapters must return an absolute path.
//   - Arguments: ArgsOS[0] is skipped; ArgsOS[1:] are forwarded verbatim.
//   - macOS .app bundle: when currentBinary lives at <bundle>/Contents/MacOS/<bin>:
//     1. First runs `/usr/bin/open -n -g <bundle> --args <args[1:]...>` with
//        stdin=/dev/null; if exit status is 0, calls Exit(0).
//     2. Otherwise reads `<bundle>/Contents/Info.plist` using a real XML and
//        binary (`bplist00`) plist reader for the top-level `CFBundleExecutable`
//        string; if found, spawns `<bundle>/Contents/MacOS/<CFBundleExecutable>`
//        (preserving spaces and Rust Path::join semantics) with
//        stdin/stdout/stderr=/dev/null and process_group(0), and calls Exit(0)
//        even if Spawn fails (logging the error).
//     3. If neither path exited, falls through to spawning currentBinary directly
//        with ArgsOS[1:], and calls Exit(0).

package tauri

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path"
	"strings"
	"unicode/utf16"
)

// ErrSymlinkExecutableMacOS is returned on macOS when the startup executable path
// contains a symlink and AllowSymlinkMacOS is false.
var ErrSymlinkExecutableMacOS = errors.New("current executable path contains symlinks on macOS")

// Env mirrors the subset of tauri::Env consumed by src/process.rs.
type Env struct {
	ArgsOS   []string
	AppImage *string
}

// SpawnSpec describes a child process launch requested by Restart.
type SpawnSpec struct {
	Path            string
	Args            []string
	NullStdin       bool
	NullStdout      bool
	NullStderr      bool
	NewProcessGroup bool
}

// ProcessSys abstracts OS startup executable capture, plist reads, spawning,
// and exit so tests run without restarting the host process.
type ProcessSys interface {
	OS() string // "linux", "darwin", "windows"
	// StartupBinary returns the canonicalized absolute executable path captured
	// ONCE at startup (caching both success and error), checking original macOS
	// ancestors for symlinks unless AllowSymlinkMacOS is true.
	StartupBinary() (string, error)
	ReadFile(p string) ([]byte, error)
	RunOutput(spec SpawnSpec) (stderr []byte, exitCode int, err error)
	Spawn(spec SpawnSpec) error
	Exit(code int)
}

// CurrentBinary mirrors process::current_binary (src/process.rs:48-56).
func CurrentBinary(sys ProcessSys, env Env) (string, error) {
	if sys.OS() == "linux" && env.AppImage != nil {
		return *env.AppImage, nil
	}
	return sys.StartupBinary()
}

// Restart mirrors process::restart (src/process.rs:74-89).
func Restart(sys ProcessSys, env Env) {
	var args []string
	if len(env.ArgsOS) > 1 {
		args = env.ArgsOS[1:]
	}
	exe, err := CurrentBinary(sys, env)
	if err == nil {
		if sys.OS() == "darwin" {
			if restartMacOSApp(sys, exe, args) {
				return
			}
		}
		if err := sys.Spawn(SpawnSpec{
			Path: exe,
			Args: args,
		}); err != nil {
			slog.Error(fmt.Sprintf("tauri: failed to restart app: %v", err))
		}
	}
	sys.Exit(0)
}

// restartMacOSApp mirrors process::restart_macos_app (src/process.rs:92-159).
// Returns true when Exit(0) was already invoked (LaunchServices succeeded or
// Info.plist CFBundleExecutable fallback ran).
func restartMacOSApp(sys ProcessSys, currentBinary string, args []string) bool {
	cleaned := path.Clean(currentBinary)
	macosDir := path.Dir(cleaned)
	if path.Base(macosDir) != "MacOS" {
		return false
	}
	contentsDir := path.Dir(macosDir)
	if path.Base(contentsDir) != "Contents" {
		return false
	}
	bundleRoot := path.Dir(contentsDir)
	if bundleRoot != "" && bundleRoot != "." {
		openArgs := make([]string, 0, 4+len(args))
		openArgs = append(openArgs, "-n", "-g", bundleRoot, "--args")
		openArgs = append(openArgs, args...)
		stderr, code, err := sys.RunOutput(SpawnSpec{
			Path:      "/usr/bin/open",
			Args:      openArgs,
			NullStdin: true,
		})
		if err == nil && code == 0 {
			sys.Exit(0)
			return true
		}
		if err != nil {
			slog.Error(fmt.Sprintf("tauri: failed to restart app with LaunchServices: %v", err))
		} else {
			slog.Error(fmt.Sprintf("tauri: failed to restart app with LaunchServices (exit status: %d): %s", code, strings.TrimSpace(string(stderr))))
		}
	}

	plistBytes, err := sys.ReadFile(path.Join(contentsDir, "Info.plist"))
	if err == nil {
		if binName, ok := extractCFBundleExecutable(plistBytes); ok {
			if err := sys.Spawn(SpawnSpec{
				Path:            rustPathJoin(macosDir, binName),
				Args:            args,
				NullStdin:       true,
				NullStdout:      true,
				NullStderr:      true,
				NewProcessGroup: true,
			}); err != nil {
				slog.Error(fmt.Sprintf("tauri: failed to restart app: %v", err))
			}
			sys.Exit(0)
			return true
		}
	}
	return false
}

// rustPathJoin matches std::path::Path::join semantics: an absolute child
// replaces base; otherwise joins with a single '/' without stripping spaces.
func rustPathJoin(base, child string) string {
	if strings.HasPrefix(child, "/") {
		return child
	}
	if base == "" {
		return child
	}
	if strings.HasSuffix(base, "/") {
		return base + child
	}
	return base + "/" + child
}

// extractCFBundleExecutable reads the top-level CFBundleExecutable string from
// either an XML or binary (`bplist00`) Apple property list.
func extractCFBundleExecutable(data []byte) (string, bool) {
	if bytes.HasPrefix(data, []byte("bplist00")) {
		v, ok := readBinaryPlistTopLevelString(data, "CFBundleExecutable")
		if !ok || v == "" {
			return "", false
		}
		return v, true
	}
	v, ok := readXMLPlistTopLevelString(data, "CFBundleExecutable")
	if !ok || v == "" {
		return "", false
	}
	return v, true
}

// readXMLPlistTopLevelString parses an XML plist dictionary using encoding/xml
// and returns the exact unescaped text of a top-level string value for targetKey,
// ignoring keys inside nested dicts or arrays.
func readXMLPlistTopLevelString(data []byte, targetKey string) (string, bool) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dictDepth := 0
	arrayDepth := 0
	var currentKey string
	awaitValue := false
	inRootPlist := false

	for {
		tok, err := dec.Token()
		if err != nil {
			if err == io.EOF {
				return "", false
			}
			return "", false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "plist":
				inRootPlist = true
			case "dict":
				if !inRootPlist {
					return "", false
				}
				dictDepth++
				if dictDepth > 1 && awaitValue {
					// Top-level key maps to a nested dict, not a string.
					awaitValue = false
				}
			case "array":
				arrayDepth++
				if dictDepth == 1 && arrayDepth == 1 && awaitValue {
					awaitValue = false
				}
			case "key":
				if dictDepth == 1 && arrayDepth == 0 {
					var k string
					if err := dec.DecodeElement(&k, &t); err != nil {
						return "", false
					}
					currentKey = k
					awaitValue = true
				} else {
					if err := dec.Skip(); err != nil {
						return "", false
					}
				}
			case "string":
				if dictDepth == 1 && arrayDepth == 0 && awaitValue {
					var val string
					if err := dec.DecodeElement(&val, &t); err != nil {
						return "", false
					}
					if currentKey == targetKey {
						return val, true
					}
					awaitValue = false
				} else {
					if err := dec.Skip(); err != nil {
						return "", false
					}
				}
			default:
				if dictDepth == 1 && arrayDepth == 0 && awaitValue {
					awaitValue = false
				}
				if err := dec.Skip(); err != nil {
					return "", false
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "dict":
				dictDepth--
			case "array":
				arrayDepth--
			case "plist":
				inRootPlist = false
			}
		}
	}
}

// readBinaryPlistTopLevelString parses an Apple binary plist (`bplist00`)
// trailer, offset table, and top-level dict to extract a top-level string value.
func readBinaryPlistTopLevelString(data []byte, targetKey string) (string, bool) {
	const trailerSize = 32
	if len(data) < 8+trailerSize || !bytes.HasPrefix(data, []byte("bplist00")) {
		return "", false
	}
	trailer := data[len(data)-trailerSize:]
	offsetIntSize := int(trailer[6])
	objRefSize := int(trailer[7])
	numObjects := binary.BigEndian.Uint64(trailer[8:16])
	topObject := binary.BigEndian.Uint64(trailer[16:24])
	offsetTableOffset := binary.BigEndian.Uint64(trailer[24:32])

	if offsetIntSize <= 0 || offsetIntSize > 8 || objRefSize <= 0 || objRefSize > 8 {
		return "", false
	}
	if numObjects == 0 || topObject >= numObjects {
		return "", false
	}
	tableEnd := uint64(len(data) - trailerSize)
	if offsetTableOffset > tableEnd {
		return "", false
	}
	tableSize := numObjects * uint64(offsetIntSize)
	if numObjects > 0 && tableSize/uint64(offsetIntSize) != numObjects {
		return "", false
	}
	if offsetTableOffset+tableSize > tableEnd {
		return "", false
	}

	readUint := func(b []byte) uint64 {
		var v uint64
		for _, by := range b {
			v = (v << 8) | uint64(by)
		}
		return v
	}

	objOffset := func(idx uint64) (int, bool) {
		if idx >= numObjects {
			return 0, false
		}
		pos := offsetTableOffset + idx*uint64(offsetIntSize)
		if pos+uint64(offsetIntSize) > tableEnd {
			return 0, false
		}
		off := readUint(data[pos : pos+uint64(offsetIntSize)])
		if off >= offsetTableOffset {
			return 0, false
		}
		return int(off), true
	}

	readString := func(idx uint64) (string, bool) {
		off, ok := objOffset(idx)
		if !ok || off >= len(data) {
			return "", false
		}
		marker := data[off]
		typ := marker & 0xF0
		length := uint64(marker & 0x0F)
		cur := off + 1
		if length == 0x0F {
			if cur >= len(data) {
				return "", false
			}
			intMarker := data[cur]
			if intMarker&0xF0 != 0x10 {
				return "", false
			}
			intBytes := 1 << (intMarker & 0x0F)
			cur++
			if cur+intBytes > len(data) {
				return "", false
			}
			length = readUint(data[cur : cur+intBytes])
			cur += intBytes
		}
		switch typ {
		case 0x50: // ASCII string
			if uint64(cur)+length > uint64(offsetTableOffset) {
				return "", false
			}
			return string(data[cur : cur+int(length)]), true
		case 0x60: // UTF-16BE string
			byteLen := length * 2
			if length > 0 && byteLen/2 != length {
				return "", false
			}
			if uint64(cur)+byteLen > uint64(offsetTableOffset) {
				return "", false
			}
			u16 := make([]uint16, int(length))
			for i := 0; i < int(length); i++ {
				u16[i] = binary.BigEndian.Uint16(data[cur+i*2 : cur+i*2+2])
			}
			return string(utf16.Decode(u16)), true
		default:
			return "", false
		}
	}

	topOff, ok := objOffset(topObject)
	if !ok || topOff >= len(data) {
		return "", false
	}
	marker := data[topOff]
	if marker&0xF0 != 0xD0 { // top object must be a dict
		return "", false
	}
	count := uint64(marker & 0x0F)
	cur := topOff + 1
	if count == 0x0F {
		if cur >= len(data) {
			return "", false
		}
		intMarker := data[cur]
		if intMarker&0xF0 != 0x10 {
			return "", false
		}
		intBytes := 1 << (intMarker & 0x0F)
		cur++
		if cur+intBytes > len(data) {
			return "", false
		}
		count = readUint(data[cur : cur+intBytes])
		cur += intBytes
	}
	refsBytes := count * 2 * uint64(objRefSize)
	if count > 0 && refsBytes/(2*uint64(objRefSize)) != count {
		return "", false
	}
	if uint64(cur)+refsBytes > uint64(offsetTableOffset) {
		return "", false
	}
	for i := uint64(0); i < count; i++ {
		kStart := cur + int(i)*objRefSize
		vStart := cur + int(count+i)*objRefSize
		kIdx := readUint(data[kStart : kStart+objRefSize])
		vIdx := readUint(data[vStart : vStart+objRefSize])
		k, ok := readString(kIdx)
		if !ok {
			continue
		}
		if k == targetKey {
			return readString(vIdx)
		}
	}
	return "", false
}
