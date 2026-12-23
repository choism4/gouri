// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/pattern.rs (and scripts/pattern.js).

package tauri

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
)

// IsolationIframeSrcDomain mirrors tauri::pattern::ISOLATION_IFRAME_SRC_DOMAIN.
const IsolationIframeSrcDomain = "localhost"

// IsolationKeys mirrors tauri_utils::pattern::isolation::Keys (opaque holder
// until tauri-utils isolation crypto is ported).
type IsolationKeys struct {
	AESGCMKey []byte
}

// PatternKind identifies the active Pattern variant.
type PatternKind int

const (
	// PatternBrownfield is the default Tauri brownfield pattern.
	PatternBrownfield PatternKind = iota
	// PatternIsolation routes IPC through an isolated iframe with runtime keys.
	PatternIsolation
)

// Pattern mirrors tauri::pattern::Pattern.
type Pattern struct {
	Kind       PatternKind
	Assets     any
	Schema     string
	Key        string
	CryptoKeys *IsolationKeys
}

// NewBrownfieldPattern returns a Pattern configured for brownfield mode.
func NewBrownfieldPattern() Pattern {
	return Pattern{Kind: PatternBrownfield}
}

// NewIsolationPattern returns a Pattern configured for isolation mode with a
// freshly generated cryptographically random key (UUID v4 format matching
// tauri 2.12.7 src/manager/mod.rs:280 `uuid::Uuid::new_v4().to_string()`).
func NewIsolationPattern(schema string, assets any, cryptoKeys *IsolationKeys) (Pattern, error) {
	key, err := GenerateIsolationKey()
	if err != nil {
		return Pattern{}, err
	}
	return Pattern{
		Kind:       PatternIsolation,
		Assets:     assets,
		Schema:     schema,
		Key:        key,
		CryptoKeys: cryptoKeys,
	}, nil
}

// GenerateIsolationKey generates a lowercase UUID v4 string using crypto/rand,
// matching tauri 2.12.7 src/manager/mod.rs:280.
func GenerateIsolationKey() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("unable to generate random bytes from the operating system: %w", err)
	}
	// RFC 4122 / 9562 version 4 and variant 10xx bits.
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// IsolationSide mirrors tauri::pattern::IsolationSide.
type IsolationSide string

const (
	// IsolationSideOriginal is the default (original brownfield app frame).
	IsolationSideOriginal IsolationSide = "original"
	// IsolationSideSecure is the isolation security frame.
	IsolationSideSecure IsolationSide = "secure"
)

// PatternObject mirrors tauri::pattern::PatternObject (serde tag="pattern", lowercase).
type PatternObject struct {
	Pattern string        `json:"pattern"`
	Side    IsolationSide `json:"side,omitempty"`
}

// PatternObjectFrom mirrors From<&Pattern> for PatternObject.
func PatternObjectFrom(p *Pattern) PatternObject {
	if p != nil && p.Kind == PatternIsolation {
		return PatternObject{
			Pattern: "isolation",
			Side:    IsolationSideOriginal,
		}
	}
	return PatternObject{Pattern: "brownfield"}
}

// patternScriptTemplate is verbatim from tauri 2.12.7 scripts/pattern.js.
const patternScriptTemplate = `// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

;(function () {
  function __tauriDeepFreeze(object) {
    const props = Object.getOwnPropertyNames(object)

    for (const prop of props) {
      if (typeof object[prop] === 'object') {
        __tauriDeepFreeze(object[prop])
      }
    }

    return Object.freeze(object)
  }

  Object.defineProperty(window.__TAURI_INTERNALS__, '__TAURI_PATTERN__', {
    value: __tauriDeepFreeze(__TEMPLATE_pattern__)
  })
})()`

// RenderPatternScript renders scripts/pattern.js for the given PatternObject,
// matching PatternJavascript (serialize-to-javascript default_template).
func RenderPatternScript(obj PatternObject) (string, error) {
	raw, err := json.Marshal(obj)
	if err != nil {
		return "", err
	}
	return strings.Replace(patternScriptTemplate, "__TEMPLATE_pattern__", string(raw), 1), nil
}

// FormatRealSchemaForOS mirrors tauri::pattern::format_real_schema using
// protocol::origin(schema, https) for the specified target OS.
func FormatRealSchemaForOS(schema string, https bool, goos string) string {
	if goos == "windows" || goos == "android" {
		httpScheme := "http"
		if https {
			httpScheme = "https"
		}
		return fmt.Sprintf("%s://%s.localhost/", httpScheme, schema)
	}
	return fmt.Sprintf("%s://localhost/", schema)
}

// FormatRealSchema mirrors tauri::pattern::format_real_schema for runtime.GOOS.
func FormatRealSchema(schema string, https bool) string {
	return FormatRealSchemaForOS(schema, https, runtime.GOOS)
}
