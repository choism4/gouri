package migrate

import (
	"strings"

	"github.com/choism4/gouri/internal/cargotarget"
)

// Cargo evaluates target tables for the build destination. The base file
// takes just unconditional dependencies, while the report includes the
// union so it can identify all the plugins used by a multi-platform app.
type cargoTarget struct {
	platform string
	arch     string
}

func cargoArchs(platform string) []string {
	switch platform {
	case "macos", "ios":
		return []string{"amd64", "arm64"}
	case "windows":
		return []string{"386", "amd64", "arm64"}
	case "linux":
		return []string{"386", "amd64", "arm", "arm64", "riscv64"}
	case "android":
		return []string{"386", "amd64", "arm", "arm64"}
	}
	return nil
}

func (t cargoTarget) goos() string {
	if t.platform == "macos" {
		return "darwin"
	}
	return t.platform
}

func (t cargoTarget) triple() string {
	switch t.platform {
	case "android":
		return map[string]string{"386": "i686-linux-android", "amd64": "x86_64-linux-android", "arm": "armv7-linux-androideabi", "arm64": "aarch64-linux-android"}[t.arch]
	case "ios":
		return map[string]string{"amd64": "x86_64-apple-ios", "arm64": "aarch64-apple-ios"}[t.arch]
	}
	triple, _ := cargotarget.DesktopTriple(t.goos(), t.arch)
	return triple
}

func (t cargoTarget) matches(selector string) bool {
	if t.platform == "*" {
		return true
	}
	if t.platform == "" {
		return false
	}
	selector = strings.TrimSpace(selector)
	if expr, ok := strings.CutPrefix(selector, "cfg("); ok && strings.HasSuffix(expr, ")") {
		return t.cfg(strings.TrimSuffix(expr, ")"))
	}
	return t.arch != "" && t.triple() == selector
}

func (t cargoTarget) cfg(expr string) bool {
	platform := t.platform
	s := strings.TrimSpace(expr)
	switch s {
	case "windows":
		return platform == "windows"
	case "unix":
		return platform != "windows"
	case "true":
		return true
	}
	if name, args, ok := strings.Cut(s, "("); ok && strings.HasSuffix(args, ")") {
		op := strings.TrimSpace(name)
		parts := splitTopLevel(strings.TrimSuffix(args, ")"), ',')
		if n := len(parts); n > 0 && strings.TrimSpace(parts[n-1]) == "" {
			parts = parts[:n-1]
		}
		if op == "not" {
			return len(parts) == 1 && !t.cfg(parts[0])
		}
		if op != "all" && op != "any" {
			return false
		}
		for _, part := range parts {
			if t.cfg(part) == (op == "any") {
				return op == "any"
			}
		}
		return op == "all"
	}
	key, raw, ok := strings.Cut(s, "=")
	if !ok {
		return false
	}
	value, ok := extractRustStringLiteral(raw)
	if !ok {
		return false
	}
	switch strings.TrimSpace(key) {
	case "target_family":
		return value == "windows" && platform == "windows" || value == "unix" && platform != "windows"
	case "target_os":
		return value == platform
	case "target_arch":
		arch := map[string]string{"386": "x86", "amd64": "x86_64", "arm": "arm", "arm64": "aarch64", "riscv64": "riscv64"}[t.arch]
		return arch != "" && value == arch
	case "target_pointer_width":
		if t.arch == "" {
			return false
		}
		if t.arch == "386" || t.arch == "arm" {
			return value == "32"
		}
		return value == "64"
	case "target_endian":
		return value == "little"
	case "target_env":
		switch platform {
		case "linux":
			return value == "gnu"
		case "windows":
			return value == "msvc"
		case "ios":
			if t.arch == "amd64" {
				return value == "sim"
			}
		}
		return value == ""
	case "target_abi":
		switch {
		case platform == "linux" && t.arch == "arm":
			return value == "eabihf"
		case platform == "android" && t.arch == "arm":
			return value == "eabi"
		case platform == "ios" && t.arch == "amd64":
			return value == "sim"
		}
		return value == ""
	case "target_vendor":
		vendor := "unknown"
		switch platform {
		case "macos", "ios":
			vendor = "apple"
		case "windows":
			vendor = "pc"
		}
		return value == vendor
	}
	return false
}
