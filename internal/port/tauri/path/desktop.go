// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/path/desktop.rs, plus dirs 7.0.0 and
// dirs-sys 0.5.0 directory resolution rules for macOS, Linux, and Windows.

package path

import (
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Windows Known Folder GUIDs matching dirs-sys 0.5.0 / windows-sys Win32::UI::Shell.
var (
	FolderIDProfile        = [16]byte{0x8f, 0x85, 0x6c, 0x5e, 0x22, 0x0e, 0x60, 0x47, 0x9a, 0xfe, 0xea, 0x33, 0x17, 0xb6, 0x71, 0x73}
	FolderIDRoamingAppData = [16]byte{0xdb, 0x85, 0xb6, 0x3e, 0xf9, 0x65, 0xf6, 0x4c, 0xa0, 0x3a, 0xe3, 0xef, 0x65, 0x72, 0x9f, 0x3d}
	FolderIDLocalAppData   = [16]byte{0x85, 0x27, 0xb3, 0xf1, 0xba, 0x6f, 0xcf, 0x4f, 0x9d, 0x55, 0x7b, 0x8e, 0x7f, 0x15, 0x70, 0x91}
	FolderIDMusic          = [16]byte{0x71, 0xd5, 0xd8, 0x4b, 0x19, 0x6d, 0xd3, 0x48, 0xbe, 0x97, 0x42, 0x22, 0x20, 0x08, 0x0e, 0x43}
	FolderIDDesktop        = [16]byte{0x3a, 0xcc, 0xbf, 0xb4, 0x2c, 0xdb, 0x4c, 0x42, 0xb0, 0x29, 0x7f, 0xe9, 0x9a, 0x87, 0xc6, 0x41}
	FolderIDDocuments      = [16]byte{0xd0, 0x9a, 0xd3, 0xfd, 0x8f, 0x23, 0xaf, 0x46, 0xad, 0xb4, 0x6c, 0x85, 0x48, 0x03, 0x69, 0xc7}
	FolderIDDownloads      = [16]byte{0x90, 0xe2, 0x4d, 0x37, 0x3f, 0x12, 0x65, 0x45, 0x91, 0x64, 0x39, 0xc4, 0x92, 0x5e, 0x46, 0x7b}
	FolderIDPictures       = [16]byte{0x30, 0x81, 0xe2, 0x33, 0x1e, 0x4e, 0x76, 0x46, 0x83, 0x5a, 0x98, 0x39, 0x5c, 0x3b, 0xc3, 0xbb}
	FolderIDPublic         = [16]byte{0xa2, 0x76, 0xdf, 0xdf, 0x2a, 0xc8, 0x63, 0x4d, 0x90, 0x6a, 0x56, 0x44, 0xac, 0x45, 0x73, 0x85}
	FolderIDTemplates      = [16]byte{0xe8, 0x93, 0x32, 0xa6, 0x4e, 0x66, 0xdb, 0x48, 0xa0, 0x79, 0xdf, 0x75, 0x9e, 0x05, 0x09, 0xf7}
	FolderIDVideos         = [16]byte{0x1d, 0x9b, 0x98, 0x18, 0xb5, 0x99, 0x5b, 0x45, 0x84, 0x1c, 0xab, 0x7c, 0x74, 0xe4, 0xdd, 0xfc}
)

// OSEnv abstracts environment variables, XDG user-dirs.dirs reading, Windows
// Known Folders, executable lookup, and temp dir for deterministic testing.
type OSEnv struct {
	GOOS           string
	Getenv         func(key string) (string, bool)
	ReadFile       func(path string) ([]byte, error)
	KnownFolder    func(folderID [16]byte) (string, bool)
	TempDir        func() string
	CurrentBinary  func() (string, error)
	IsCargoOutDir  func(exeDir string) bool
	Canonicalize   func(path string) (string, error)
	LookupUserHome func() (string, bool)
}

// PathResolver mirrors tauri::path::PathResolver (desktop.rs).
type PathResolver struct {
	Android     AndroidPlugin
	Identifier  string
	ProductName string
	Override    *AppDirectoriesOverride
	Env         OSEnv
}

// NewPathResolver returns a PathResolver configured for the current host OS.
func NewPathResolver(identifier, productName string) *PathResolver {
	return &PathResolver{
		Identifier:  identifier,
		ProductName: productName,
		Env: OSEnv{
			GOOS:          runtime.GOOS,
			Getenv:        os.LookupEnv,
			ReadFile:      os.ReadFile,
			KnownFolder:   platformKnownFolder,
			TempDir:       platformTempDir,
			CurrentBinary: os.Executable,
		},
	}
}

func (r *PathResolver) effectiveGOOS() string {
	if r.Env.GOOS != "" {
		return r.Env.GOOS
	}
	return runtime.GOOS
}

func (r *PathResolver) getenv(k string) (string, bool) {
	if r.Env.Getenv != nil {
		return r.Env.Getenv(k)
	}
	return os.LookupEnv(k)
}

func (r *PathResolver) readFile(p string) ([]byte, error) {
	if r.Env.ReadFile != nil {
		return r.Env.ReadFile(p)
	}
	return os.ReadFile(p)
}

func (r *PathResolver) knownFolder(id [16]byte) (string, bool) {
	if r.Env.KnownFolder != nil {
		return r.Env.KnownFolder(id)
	}
	return platformKnownFolder(id)
}

func (r *PathResolver) homeDirRaw() (string, bool) {
	if r.effectiveGOOS() == "windows" {
		return r.knownFolder(FolderIDProfile)
	}
	if h, ok := r.getenv("HOME"); ok && h != "" {
		return h, true
	}
	if r.Env.LookupUserHome != nil {
		return r.Env.LookupUserHome()
	}
	// Fallback matching dirs-sys 0.5.0 without cgo: os/user.LookupId reads
	// /etc/passwd on Linux and local user DB on macOS.
	// Remaining gap: accounts that exist only in an external directory service
	// (e.g. LDAP) require getpwuid_r via purego.
	if u, err := user.LookupId(strconv.Itoa(os.Getuid())); err == nil && u.HomeDir != "" {
		return u.HomeDir, true
	}
	return "", false
}

func (r *PathResolver) xdgAbs(envKey string) (string, bool) {
	v, ok := r.getenv(envKey)
	if !ok || v == "" || !isRustAbsolute(v, r.effectiveGOOS()) {
		return "", false
	}
	return v, true
}

func (r *PathResolver) xdgOrHomeJoin(envKey, fallbackRel string) (string, bool) {
	if v, ok := r.xdgAbs(envKey); ok {
		return v, true
	}
	h, ok := r.homeDirRaw()
	if !ok {
		return "", false
	}
	return rustPathPush(h, fallbackRel, r.effectiveGOOS()), true
}

func (r *PathResolver) xdgUserDir(name string) (string, bool) {
	h, ok := r.homeDirRaw()
	if !ok {
		return "", false
	}
	cfgHome, ok := r.xdgOrHomeJoin("XDG_CONFIG_HOME", ".config")
	if !ok {
		return "", false
	}
	filePath := rustPathPush(cfgHome, "user-dirs.dirs", r.effectiveGOOS())
	data, err := r.readFile(filePath)
	if err != nil {
		return "", false
	}
	m := ParseXDGUserDirs(h, name, data)
	p, ok := m[name]
	return p, ok
}

// ParseXDGUserDirs mirrors dirs-sys 0.5.0 xdg_user_dirs::parse_user_dirs verbatim.
// Departure: malformed lines (such as a value consisting of a single quote) are
// skipped instead of panicking.
// If onlyKey is non-empty, stops after the first matching XDG_<onlyKey>_DIR entry.
func ParseXDGUserDirs(homeDir, onlyKey string, data []byte) map[string]string {
	out := make(map[string]string)
	for _, line := range splitBytes(data, '\n') {
		eq := indexByte(line, '=')
		if eq < 0 {
			continue
		}
		key := trimBlankBytes(line[:eq])
		if len(key) < 8 || string(key[:4]) != "XDG_" || string(key[len(key)-4:]) != "_DIR" {
			continue
		}
		name := string(key[4 : len(key)-4])
		singleFound := false
		if onlyKey != "" {
			if name != onlyKey {
				continue
			}
			singleFound = true
		}
		val := trimBlankBytes(line[eq+1:])
		if len(val) < 2 || val[0] != '"' || val[len(val)-1] != '"' {
			continue
		}
		val = val[1 : len(val)-1]
		var (
			isRel bool
			rest  []byte
		)
		if string(val) == "$HOME/" {
			// Disabled directory in xdg-user-dirs spec.
			continue
		} else if len(val) >= 6 && string(val[:6]) == "$HOME/" {
			isRel = true
			rest = val[6:]
		} else if len(val) >= 1 && val[0] == '/' {
			isRel = false
			rest = val
		} else {
			continue
		}
		unescaped := shellUnescapeBytes(rest)
		if isRel {
			out[name] = rustPathPush(homeDir, string(unescaped), "linux")
		} else {
			out[name] = string(unescaped)
		}
		if singleFound {
			break
		}
	}
	return out
}

func splitBytes(b []byte, sep byte) [][]byte {
	var parts [][]byte
	start := 0
	for i := 0; i < len(b); i++ {
		if b[i] == sep {
			parts = append(parts, b[start:i])
			start = i + 1
		}
	}
	return append(parts, b[start:])
}

func indexByte(b []byte, c byte) int {
	for i := 0; i < len(b); i++ {
		if b[i] == c {
			return i
		}
	}
	return -1
}

func trimBlankBytes(b []byte) []byte {
	i := 0
	for i < len(b) && (b[i] == ' ' || b[i] == '\t') {
		i++
	}
	j := len(b)
	for j > i && (b[j-1] == ' ' || b[j-1] == '\t') {
		j--
	}
	return b[i:j]
}

func shellUnescapeBytes(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		if b[i] == '\\' {
			if i+1 < len(b) {
				i++
				out = append(out, b[i])
			}
		} else {
			out = append(out, b[i])
		}
	}
	return out
}

func req(v string, ok bool) (string, error) {
	if !ok {
		return "", ErrUnknownPath
	}
	return v, nil
}

// FileName mirrors PathResolver::file_name (desktop.rs).
func (r *PathResolver) FileName(p string) (string, bool) {
	if r.effectiveGOOS() == "android" {
		return r.androidFileName(p)
	}
	return rustFileName(p, r.effectiveGOOS())
}

func (r *PathResolver) macAppSupport() (string, bool) {
	h, ok := r.homeDirRaw()
	if !ok {
		return "", false
	}
	return rustPathPush(h, "Library/Application Support", "darwin"), true
}

func (r *PathResolver) AudioDir() (string, error) {
	if r.effectiveGOOS() == "android" {
		return r.callResolve("getAudioDir")
	}
	switch r.effectiveGOOS() {
	case "darwin":
		h, ok := r.homeDirRaw()
		if !ok {
			return "", ErrUnknownPath
		}
		return rustPathPush(h, "Music", "darwin"), nil
	case "windows":
		return req(r.knownFolder(FolderIDMusic))
	default:
		return req(r.xdgUserDir("MUSIC"))
	}
}

func (r *PathResolver) CacheDir() (string, error) {
	if r.effectiveGOOS() == "android" {
		return r.callResolve("getExternalCacheDir")
	}
	switch r.effectiveGOOS() {
	case "darwin":
		h, ok := r.homeDirRaw()
		if !ok {
			return "", ErrUnknownPath
		}
		return rustPathPush(h, "Library/Caches", "darwin"), nil
	case "windows":
		return req(r.knownFolder(FolderIDLocalAppData))
	default:
		return req(r.xdgOrHomeJoin("XDG_CACHE_HOME", ".cache"))
	}
}

func (r *PathResolver) ConfigDir() (string, error) {
	if r.effectiveGOOS() == "android" {
		return r.callResolve("getConfigDir")
	}
	switch r.effectiveGOOS() {
	case "darwin":
		return req(r.macAppSupport())
	case "windows":
		return req(r.knownFolder(FolderIDRoamingAppData))
	default:
		return req(r.xdgOrHomeJoin("XDG_CONFIG_HOME", ".config"))
	}
}

func (r *PathResolver) DataDir() (string, error) {
	if r.effectiveGOOS() == "android" {
		return r.callResolve("getDataDir")
	}
	switch r.effectiveGOOS() {
	case "darwin":
		return req(r.macAppSupport())
	case "windows":
		return req(r.knownFolder(FolderIDRoamingAppData))
	default:
		return req(r.xdgOrHomeJoin("XDG_DATA_HOME", ".local/share"))
	}
}

func (r *PathResolver) LocalDataDir() (string, error) {
	if r.effectiveGOOS() == "android" {
		return r.callResolve("getDataDir")
	}
	switch r.effectiveGOOS() {
	case "darwin":
		return req(r.macAppSupport())
	case "windows":
		return req(r.knownFolder(FolderIDLocalAppData))
	default:
		return req(r.xdgOrHomeJoin("XDG_DATA_HOME", ".local/share"))
	}
}

func (r *PathResolver) DesktopDir() (string, error) {
	switch r.effectiveGOOS() {
	case "android":
		return "", ErrUnknownPath
	case "darwin":
		h, ok := r.homeDirRaw()
		if !ok {
			return "", ErrUnknownPath
		}
		return rustPathPush(h, "Desktop", "darwin"), nil
	case "windows":
		return req(r.knownFolder(FolderIDDesktop))
	default:
		return req(r.xdgUserDir("DESKTOP"))
	}
}

func (r *PathResolver) DocumentDir() (string, error) {
	if r.effectiveGOOS() == "android" {
		return r.callResolve("getDocumentDir")
	}
	switch r.effectiveGOOS() {
	case "darwin":
		h, ok := r.homeDirRaw()
		if !ok {
			return "", ErrUnknownPath
		}
		return rustPathPush(h, "Documents", "darwin"), nil
	case "windows":
		return req(r.knownFolder(FolderIDDocuments))
	default:
		return req(r.xdgUserDir("DOCUMENTS"))
	}
}

func (r *PathResolver) DownloadDir() (string, error) {
	if r.effectiveGOOS() == "android" {
		return r.callResolve("getDownloadDir")
	}
	switch r.effectiveGOOS() {
	case "darwin":
		h, ok := r.homeDirRaw()
		if !ok {
			return "", ErrUnknownPath
		}
		return rustPathPush(h, "Downloads", "darwin"), nil
	case "windows":
		return req(r.knownFolder(FolderIDDownloads))
	default:
		return req(r.xdgUserDir("DOWNLOAD"))
	}
}

func (r *PathResolver) ExecutableDir() (string, error) {
	switch r.effectiveGOOS() {
	case "android":
		return "", ErrUnknownPath
	case "darwin", "windows":
		return "", ErrUnknownPath
	default:
		return req(r.xdgOrHomeJoin("XDG_BIN_HOME", ".local/bin"))
	}
}

func (r *PathResolver) FontDir() (string, error) {
	switch r.effectiveGOOS() {
	case "android":
		return "", ErrUnknownPath
	case "darwin":
		h, ok := r.homeDirRaw()
		if !ok {
			return "", ErrUnknownPath
		}
		return rustPathPush(h, "Library/Fonts", "darwin"), nil
	case "windows":
		return "", ErrUnknownPath
	default:
		d, err := r.DataDir()
		if err != nil {
			return "", err
		}
		return rustPathPush(d, "fonts", r.effectiveGOOS()), nil
	}
}

func (r *PathResolver) HomeDir() (string, error) {
	if r.effectiveGOOS() == "android" {
		return r.callResolve("getHomeDir")
	}
	return req(r.homeDirRaw())
}

func (r *PathResolver) PictureDir() (string, error) {
	if r.effectiveGOOS() == "android" {
		return r.callResolve("getPictureDir")
	}
	switch r.effectiveGOOS() {
	case "darwin":
		h, ok := r.homeDirRaw()
		if !ok {
			return "", ErrUnknownPath
		}
		return rustPathPush(h, "Pictures", "darwin"), nil
	case "windows":
		return req(r.knownFolder(FolderIDPictures))
	default:
		return req(r.xdgUserDir("PICTURES"))
	}
}

func (r *PathResolver) PublicDir() (string, error) {
	if r.effectiveGOOS() == "android" {
		return r.callResolve("getPublicDir")
	}
	switch r.effectiveGOOS() {
	case "darwin":
		h, ok := r.homeDirRaw()
		if !ok {
			return "", ErrUnknownPath
		}
		return rustPathPush(h, "Public", "darwin"), nil
	case "windows":
		return req(r.knownFolder(FolderIDPublic))
	default:
		return req(r.xdgUserDir("PUBLICSHARE"))
	}
}

func (r *PathResolver) RuntimeDir() (string, error) {
	switch r.effectiveGOOS() {
	case "android":
		return "", ErrUnknownPath
	case "darwin", "windows":
		return "", ErrUnknownPath
	default:
		return req(r.xdgAbs("XDG_RUNTIME_DIR"))
	}
}

func (r *PathResolver) TemplateDir() (string, error) {
	switch r.effectiveGOOS() {
	case "android":
		return "", ErrUnknownPath
	case "darwin":
		return "", ErrUnknownPath
	case "windows":
		return req(r.knownFolder(FolderIDTemplates))
	default:
		return req(r.xdgUserDir("TEMPLATES"))
	}
}

func (r *PathResolver) VideoDir() (string, error) {
	if r.effectiveGOOS() == "android" {
		return r.callResolve("getVideoDir")
	}
	switch r.effectiveGOOS() {
	case "darwin":
		h, ok := r.homeDirRaw()
		if !ok {
			return "", ErrUnknownPath
		}
		return rustPathPush(h, "Movies", "darwin"), nil
	case "windows":
		return req(r.knownFolder(FolderIDVideos))
	default:
		return req(r.xdgUserDir("VIDEOS"))
	}
}

func (r *PathResolver) ResourceDir() (string, error) {
	if r.effectiveGOOS() == "android" {
		return r.callResolve("getResourcesDir")
	}
	bin := r.Env.CurrentBinary
	if bin == nil {
		bin = os.Executable
	}
	exe, err := bin()
	if err != nil {
		return "", ErrUnknownPath
	}
	appDir, hasAppDir := r.getenv("APPDIR")
	appImage, hasAppImage := r.getenv("APPIMAGE")
	if r.effectiveGOOS() == "linux" && ((hasAppDir && appDir != "") || (hasAppImage && appImage != "")) {
		tmpDir := r.tempDirValue()
		if !strings.HasPrefix(exe, tmpDir+"/.mount_") {
			slog.Warn("`APPDIR` or `APPIMAGE` environment variable found but this application was not detected as an AppImage; this might be a security issue.")
		}
	}
	res, err := ResourceDirFrom(exe, r.ProductName, appDir, r.effectiveGOOS(), r.Env.IsCargoOutDir, r.Env.Canonicalize)
	if err != nil {
		return "", ErrUnknownPath
	}
	return res, nil
}

func (r *PathResolver) AppConfigDir() (string, error) {
	return r.appDir(AppDirectoryConfig, func() (string, error) {
		if r.effectiveGOOS() == "android" {
			return r.callResolve("getConfigDir")
		}
		d, err := r.ConfigDir()
		if err != nil {
			return "", err
		}
		return rustPathPush(d, r.Identifier, r.effectiveGOOS()), nil
	})
}

func (r *PathResolver) AppDataDir() (string, error) {
	return r.appDir(AppDirectoryData, func() (string, error) {
		if r.effectiveGOOS() == "android" {
			return r.callResolve("getDataDir")
		}
		d, err := r.DataDir()
		if err != nil {
			return "", err
		}
		return rustPathPush(d, r.Identifier, r.effectiveGOOS()), nil
	})
}

func (r *PathResolver) AppLocalDataDir() (string, error) {
	return r.appDir(AppDirectoryLocalData, func() (string, error) {
		if r.effectiveGOOS() == "android" {
			return r.callResolve("getDataDir")
		}
		d, err := r.LocalDataDir()
		if err != nil {
			return "", err
		}
		return rustPathPush(d, r.Identifier, r.effectiveGOOS()), nil
	})
}

func (r *PathResolver) AppCacheDir() (string, error) {
	return r.appDir(AppDirectoryCache, func() (string, error) {
		if r.effectiveGOOS() == "android" {
			return r.callResolve("getCacheDir")
		}
		d, err := r.CacheDir()
		if err != nil {
			return "", err
		}
		return rustPathPush(d, r.Identifier, r.effectiveGOOS()), nil
	})
}

func (r *PathResolver) AppLogDir() (string, error) {
	return r.appDir(AppDirectoryLog, func() (string, error) {
		if r.effectiveGOOS() == "android" {
			v, err := r.callResolve("getConfigDir")
			if err != nil {
				return "", err
			}
			return rustPathPush(v, "logs", "android"), nil
		}
		if r.effectiveGOOS() == "darwin" {
			h, ok := r.homeDirRaw()
			if !ok {
				return "", ErrUnknownPath
			}
			return rustPathPush(rustPathPush(h, "Library/Logs", "darwin"), r.Identifier, "darwin"), nil
		}
		d, err := r.LocalDataDir()
		if err != nil {
			return "", err
		}
		return rustPathPush(rustPathPush(d, r.Identifier, r.effectiveGOOS()), "logs", r.effectiveGOOS()), nil
	})
}

func (r *PathResolver) tempDirValue() string {
	if r.Env.TempDir != nil {
		return r.Env.TempDir()
	}
	return platformTempDir()
}

func (r *PathResolver) TempDir() (string, error) {
	return r.tempDirValue(), nil
}

func (r *PathResolver) AppBinaryDir() (string, error) {
	// Match tauri 2.12.7 src/process.rs::current_binary: on Linux inside an
	// AppImage, use $APPIMAGE so relative overrides resolve beside the AppImage
	// file rather than inside the read-only mount.
	if r.effectiveGOOS() == "linux" {
		if appImage, ok := r.getenv("APPIMAGE"); ok {
			dir, ok := rustParent(appImage, "linux")
			if !ok {
				return "", ErrNoParent
			}
			return dir, nil
		}
	}
	bin := r.Env.CurrentBinary
	if bin == nil {
		bin = os.Executable
	}
	exe, err := bin()
	if err != nil {
		return "", err
	}
	dir, ok := rustParent(exe, r.effectiveGOOS())
	if !ok {
		return "", ErrNoParent
	}
	if r.effectiveGOOS() == "darwin" {
		if parent, ok := MacOSBundleParent(dir); ok {
			return parent, nil
		}
	}
	return dir, nil
}

// MacOSBundleParent mirrors macos_bundle_parent in src/path/desktop.rs:328-347:
// for `<dir>/<name>.app/Contents/MacOS`, returns `<dir>`.
func MacOSBundleParent(macosDir string) (string, bool) {
	fn, ok := rustFileName(macosDir, "darwin")
	if !ok || fn != "MacOS" {
		return "", false
	}
	contentsDir, ok := rustParent(macosDir, "darwin")
	if !ok {
		return "", false
	}
	cfn, ok := rustFileName(contentsDir, "darwin")
	if !ok || cfn != "Contents" {
		return "", false
	}
	bundle, ok := rustParent(contentsDir, "darwin")
	if !ok {
		return "", false
	}
	ext, ok := rustExtension(bundle, "darwin")
	if !ok || ext != "app" {
		return "", false
	}
	parent, ok := rustParent(bundle, "darwin")
	if !ok {
		return "", false
	}
	return parent, true
}

func rustDirname(p, goos string) string {
	parent, ok := rustParent(p, goos)
	if !ok {
		return ""
	}
	return parent
}

func init() {
	// Keep filepath/strings imported cleanly on all build tags.
	_ = filepath.Separator
	_ = strings.TrimSpace
}
