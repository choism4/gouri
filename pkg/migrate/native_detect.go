package migrate

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	nativeCargoCrateExact = map[string]bool{
		"cc":             true,
		"bindgen":        true,
		"cxx":            true,
		"cxx-build":      true,
		"pkg-config":     true,
		"cmake":          true,
		"wgpu":           true,
		"metal":          true,
		"vulkan":         true,
		"ash":            true,
		"opencv":         true,
		"ort":            true,
		"rusqlite":       true,
		"libsqlite3-sys": true,
		"openssl":        true,
		"openssl-sys":    true,
		"webkit2gtk":     true,
		"webkit2gtk-sys": true,
	}

	nativeCargoCratePrefixes = []string{
		"ffmpeg",
		"gstreamer",
		"candle",
		"coreaudio",
		"coremedia",
		"avfoundation",
		"vulkan-",
		"vulkano",
		"metal-",
		"sqlite",
	}

	buildRSNativePatterns = []*regexp.Regexp{
		regexp.MustCompile(`\bcc::Build\b`),
		regexp.MustCompile(`\bbindgen::Builder\b`),
		regexp.MustCompile(`\bcxx_build::`),
		regexp.MustCompile(`\bpkg_config::`),
		regexp.MustCompile(`\bcmake::Config\b`),
		regexp.MustCompile(`cargo:rustc-link-lib=`),
		regexp.MustCompile(`cargo:rustc-link-search=`),
		regexp.MustCompile(`extern\s+"C"`),
	}
)

// DetectNativeEngineSignals inspects Cargo.toml and build.rs contents and returns
// sorted native-engine / FFI signal strings requiring Rung 2 cdylib bridging.
// Standard Tauri v2 scaffolding (`[build-dependencies]` containing `tauri-build` and
// `build.rs` invoking `tauri_build::build()`) produces zero signals.
func DetectNativeEngineSignals(cargoToml, buildRS string) []string {
	seen := make(map[string]struct{})
	addSignal := func(s string) {
		if s != "" {
			seen[s] = struct{}{}
		}
	}

	// Scan Cargo.toml dependency sections cleanly without triggering on comments,
	// metadata, `[build-dependencies]` headers, or `tauri-build`.
	inDepsSection := false
	for _, rawLine := range strings.Split(cargoToml, "\n") {
		line := strings.TrimSpace(rawLine)
		if idx := strings.Index(line, "#"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			sec := strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			inDepsSection = sec == "dependencies" ||
				sec == "build-dependencies" ||
				sec == "dev-dependencies" ||
				strings.HasSuffix(sec, ".dependencies") ||
				strings.HasSuffix(sec, ".build-dependencies") ||
				strings.HasPrefix(sec, "dependencies.") ||
				strings.HasPrefix(sec, "build-dependencies.")
			if strings.HasPrefix(sec, "dependencies.") || strings.HasPrefix(sec, "build-dependencies.") {
				parts := strings.Split(sec, ".")
				crateName := parts[len(parts)-1]
				if isNativeEngineCrate(crateName) {
					addSignal("cargo:" + crateName)
				}
			}
			continue
		}
		if !inDepsSection {
			continue
		}
		eqIdx := strings.Index(line, "=")
		if eqIdx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eqIdx])
		key = strings.Trim(key, `"'`)
		if key == "" {
			continue
		}
		lowerKey := strings.ToLower(key)
		if isNativeEngineCrate(lowerKey) {
			addSignal("cargo:" + lowerKey)
		}
	}

	// Scan build.rs ignoring comments and standard tauri_build invocations.
	for _, rawLine := range strings.Split(buildRS, "\n") {
		line := strings.TrimSpace(rawLine)
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" {
			continue
		}
		if strings.Contains(line, "tauri_build::") &&
			!strings.Contains(line, "cc::") &&
			!strings.Contains(line, "bindgen::") &&
			!strings.Contains(line, "cxx_build::") {
			continue
		}
		for _, re := range buildRSNativePatterns {
			if m := re.FindString(line); m != "" {
				addSignal("build.rs:" + strings.TrimSpace(m))
			}
		}
	}

	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func isNativeEngineCrate(crate string) bool {
	c := strings.ToLower(strings.TrimSpace(crate))
	if c == "" || c == "tauri-build" || c == "tauri_build" || c == "tauri" || strings.HasPrefix(c, "tauri-plugin-") {
		return false
	}
	if nativeCargoCrateExact[c] {
		return true
	}
	for _, prefix := range nativeCargoCratePrefixes {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// DetectNativeEngineSignalsInDir reads Cargo.toml and build.rs inside srcTauriDir
// and returns any native-engine / FFI signals found.
func DetectNativeEngineSignalsInDir(srcTauriDir string) ([]string, error) {
	if strings.TrimSpace(srcTauriDir) == "" {
		return nil, nil
	}
	var cargoBytes, buildBytes []byte
	if b, err := os.ReadFile(filepath.Join(srcTauriDir, "Cargo.toml")); err == nil {
		cargoBytes = b
	}
	if b, err := os.ReadFile(filepath.Join(srcTauriDir, "build.rs")); err == nil {
		buildBytes = b
	}
	return DetectNativeEngineSignals(string(cargoBytes), string(buildBytes)), nil
}
