package migrate

import "strings"

// Cargo evaluates target tables for the build destination. The base file
// takes just unconditional dependencies, while the report includes the
// union so it can identify all the plugins used by a multi-platform app.
const allCargoTargets = "*"

func cargoTargetMatches(selector, platform string) bool {
	if platform == allCargoTargets {
		return true
	}
	if platform == "" {
		return false
	}
	selector = strings.TrimSpace(selector)
	if expr, ok := strings.CutPrefix(selector, "cfg("); ok && strings.HasSuffix(expr, ")") {
		return cargoCfg(strings.TrimSuffix(expr, ")"), platform)
	}
	switch {
	case strings.HasSuffix(selector, "-apple-darwin"):
		return platform == "macos"
	case strings.Contains(selector, "-apple-ios"):
		return platform == "ios"
	case strings.Contains(selector, "-linux-android"):
		return platform == "android"
	case strings.Contains(selector, "-pc-windows-"):
		return platform == "windows"
	case strings.Contains(selector, "-unknown-linux-"):
		return platform == "linux"
	}
	return false
}

func cargoCfg(expr, platform string) bool {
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
			return len(parts) == 1 && !cargoCfg(parts[0], platform)
		}
		if op != "all" && op != "any" {
			return false
		}
		for _, part := range parts {
			if cargoCfg(part, platform) == (op == "any") {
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
