package updater

import (
	"fmt"
	"strings"
)

// ErrCodeVersionRejected reports an update whose version is not acceptable for the
// running app: not valid SemVer, or refused by the version comparator (by default,
// not strictly newer than the running version).
const ErrCodeVersionRejected = "ERR_UPDATE_VERSION_REJECTED"

// VersionComparator decides whether update may replace the running version current,
// like tauri-plugin-updater's version_comparator. Both versions are valid SemVer when
// it is called. The default accepts only updates strictly newer than current.
type VersionComparator func(current string, update UpdateInfo) bool

// WithVersionComparator replaces the default "update is strictly newer" rule. The
// comparator is applied when checking and again before downloading and installing,
// so a pending update registered from elsewhere cannot bypass it.
func WithVersionComparator(fn VersionComparator) Option {
	return func(p *Plugin) {
		p.comparator = fn
	}
}

// newerOnly is tauri-plugin-updater's default comparator: update.version > current.
func newerOnly(current string, update UpdateInfo) bool {
	return CompareVersions(update.Version, current) > 0
}

// differentVersion is what tauri-plugin-updater uses for check({ allowDowngrades: true }):
// any version other than the running one, so reinstalling the same release is still refused.
func differentVersion(current string, update UpdateInfo) bool {
	return CompareVersions(update.Version, current) != 0
}

// ValidateVersion reports whether v is a SemVer 2.0.0 version. A leading "v" is
// accepted, as tauri-plugin-updater strips it from manifest versions before parsing.
func ValidateVersion(v string) error {
	s := strings.TrimLeft(strings.TrimSpace(v), "v")
	if s == "" {
		return fmt.Errorf("empty version")
	}
	if i := strings.IndexByte(s, '+'); i >= 0 {
		if err := validateIdentifiers(s[i+1:], false); err != nil {
			return fmt.Errorf("version %q: build metadata: %v", v, err)
		}
		s = s[:i]
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		if err := validateIdentifiers(s[i+1:], true); err != nil {
			return fmt.Errorf("version %q: pre-release: %v", v, err)
		}
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return fmt.Errorf("version %q: want MAJOR.MINOR.PATCH", v)
	}
	for _, part := range parts {
		if !isNumericIdentifier(part) {
			return fmt.Errorf("version %q: %q is not a number without leading zeros", v, part)
		}
	}
	return nil
}

func validateIdentifiers(s string, noLeadingZeros bool) error {
	for _, id := range strings.Split(s, ".") {
		if id == "" {
			return fmt.Errorf("empty identifier")
		}
		allDigits := true
		for _, r := range id {
			switch {
			case r >= '0' && r <= '9':
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '-':
				allDigits = false
			default:
				return fmt.Errorf("invalid character %q in %q", r, id)
			}
		}
		if noLeadingZeros && allDigits && !isNumericIdentifier(id) {
			return fmt.Errorf("numeric identifier %q has a leading zero", id)
		}
	}
	return nil
}

func isNumericIdentifier(s string) bool {
	if s == "" || len(s) > 1 && s[0] == '0' {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// acceptVersion validates both versions and applies cmp (nil means the plugin's
// comparator, or newerOnly).
func (p *Plugin) acceptVersion(cmp VersionComparator, info UpdateInfo) error {
	current := p.currentVersion
	if err := ValidateVersion(current); err != nil {
		return fmt.Errorf("%s: running version is not valid SemVer: %v", ErrCodeVersionRejected, err)
	}
	if err := ValidateVersion(info.Version); err != nil {
		return fmt.Errorf("%s: update version is not valid SemVer: %v", ErrCodeVersionRejected, err)
	}
	if cmp == nil {
		cmp = p.comparator
	}
	if cmp == nil {
		cmp = newerOnly
	}
	if !cmp(current, info) {
		return fmt.Errorf("%s: update version %q is not accepted over running version %q (older or equal versions are refused)", ErrCodeVersionRejected, info.Version, current)
	}
	return nil
}
