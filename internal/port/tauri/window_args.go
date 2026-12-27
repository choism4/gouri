// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in tauri: what #[derive(Deserialize)] does for the arguments of src/window/plugin.rs. The types
// have decoders in the packages that own them, whose error texts are not all those of serde. A shape
// looks at an argument first, as serde would, and says what serde says. It also gives the value the one
// form that every decoder reads: serde takes an array of the fields for a struct, and an object with
// null for a variant without data.

package tauri

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

// shape returns a value that serdejson.Parse returned in the form for the decoders, or the error of
// serde.
type shape func(v any) (any, error)

func scalar[T any](v any) (any, error) {
	var dst T
	return v, ipc.DecodeValue(v, &dst)
}

func optional(s shape) shape {
	return func(v any) (any, error) {
		if v == nil {
			return nil, nil
		}
		return s(v)
	}
}

func expectString(what string) shape {
	return func(v any) (any, error) {
		if _, ok := v.(string); !ok {
			return nil, ipc.InvalidType(v, what)
		}
		return v, nil
	}
}

func sequence(item shape) shape {
	return func(v any) (any, error) {
		seq, ok := v.([]any)
		if !ok {
			return nil, ipc.InvalidType(v, "a sequence")
		}
		return each(seq, item)
	}
}

func each(seq []any, item shape) ([]any, error) {
	out := make([]any, len(seq))
	for i, x := range seq {
		var err error
		if out[i], err = item(x); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// tuple is a sequence of a fixed length.
func tuple(what string, n int, item shape) shape {
	return func(v any) (any, error) {
		seq, ok := v.([]any)
		if !ok {
			return nil, ipc.InvalidType(v, what)
		}
		out, err := each(seq[:min(n, len(seq))], item)
		if err != nil {
			return nil, err
		}
		return out, lengthError(len(seq), n, what)
	}
}

func lengthError(got, want int, what string) error {
	if got < want {
		return fmt.Errorf("invalid length %d, expected %s", got, what)
	}
	if got > want {
		return fmt.Errorf("invalid length %d, expected fewer elements in array", got)
	}
	return nil
}

// absence is what serde does if a field is not there.
type absence int

const (
	required   absence = iota
	isOption           // None in an object; an array needs it
	hasDefault         // #[serde(default)]
)

type shapeField struct {
	names  []string // the name, and its aliases
	shape  shape
	absent absence
}

// structure is a derived struct: an object, or an array of the fields in order. strict is
// #[serde(deny_unknown_fields)].
func structure(name string, strict bool, fields ...shapeField) shape {
	return func(v any) (any, error) {
		out := &serdejson.Object{}
		set := func(f shapeField, v any) error {
			v, err := f.shape(v)
			out.Pairs = append(out.Pairs, serdejson.Pair{Key: f.names[0], Val: v})
			return err
		}
		switch x := v.(type) {
		case *serdejson.Object:
			seen := make([]bool, len(fields))
			for _, p := range x.Pairs {
				i := slices.IndexFunc(fields, func(f shapeField) bool { return slices.Contains(f.names, p.Key) })
				if i < 0 {
					if strict {
						return nil, unknown("field", p.Key, fieldNames(fields))
					}
					continue
				}
				if seen[i] {
					return nil, fmt.Errorf("duplicate field `%s`", fields[i].names[0])
				}
				seen[i] = true
				if err := set(fields[i], p.Val); err != nil {
					return nil, err
				}
			}
			for i, f := range fields {
				if !seen[i] && f.absent == required {
					return nil, fmt.Errorf("missing field `%s`", f.names[0])
				}
			}
			return out, nil
		case []any:
			for i, f := range fields {
				if i < len(x) {
					if err := set(f, x[i]); err != nil {
						return nil, err
					}
				} else if f.absent != hasDefault {
					return nil, lengthError(i, len(fields), fmt.Sprintf("struct %s with %d elements", name, len(fields)))
				}
			}
			return out, lengthError(max(len(x), len(fields)), len(fields), "")
		}
		return nil, ipc.InvalidType(v, "struct "+name)
	}
}

// fieldNames is the list in the error for an unknown field: serde sorts the names of one field.
func fieldNames(fields []shapeField) []string {
	var names []string
	for _, f := range fields {
		names = append(names, slices.Sorted(slices.Values(f.names))...)
	}
	return names
}

func unknown(kind, name string, known []string) error {
	list := "`" + strings.Join(known, "`, `") + "`"
	switch len(known) {
	case 1:
		return fmt.Errorf("unknown %s `%s`, expected %s", kind, name, list)
	case 2:
		return fmt.Errorf("unknown %s `%s`, expected `%s` or `%s`", kind, name, known[0], known[1])
	}
	return fmt.Errorf("unknown %s `%s`, expected one of %s", kind, name, list)
}

type variant struct {
	name    string
	content shape // nil for a variant without data
}

// enumeration is a derived enum: the name of a variant without data, or an object with the name and
// the content.
func enumeration(all ...variant) shape {
	var names []string
	for _, x := range all {
		names = append(names, x.name)
	}
	return func(v any) (any, error) {
		var content any
		name, isName := v.(string)
		if !isName {
			obj, ok := v.(*serdejson.Object)
			if !ok {
				return nil, ipc.InvalidType(v, "string or map")
			}
			if len(obj.Pairs) != 1 {
				return nil, errors.New("invalid value: map, expected map with a single key")
			}
			name, content = obj.Pairs[0].Key, obj.Pairs[0].Val
		}
		i := slices.Index(names, name)
		switch {
		case i < 0:
			return nil, unknown("variant", name, names)
		case all[i].content == nil:
			if content != nil {
				return nil, ipc.InvalidType(content, "unit")
			}
			return name, nil
		case isName:
			return nil, errors.New("invalid type: unit variant, expected newtype variant")
		}
		content, err := all[i].content(content)
		return &serdejson.Object{Pairs: []serdejson.Pair{{Key: name, Val: content}}}, err
	}
}

func variants(names ...string) shape {
	var all []variant
	for _, name := range names {
		all = append(all, variant{name, nil})
	}
	return enumeration(all...)
}

// untagged is an enum with #[serde(untagged)], which says nothing about its variants.
func untagged(name string, all ...shape) shape {
	return func(v any) (any, error) {
		for _, s := range all {
			if out, err := s(v); err == nil {
				return out, nil
			}
		}
		return nil, fmt.Errorf("data did not match any variant of untagged enum %s", name)
	}
}

func coordinates[T any](name, a, b string) shape {
	return structure(name, false, shapeField{[]string{a}, scalar[T], required}, shapeField{[]string{b}, scalar[T], required})
}

func attentionShape(v any) (any, error) {
	what := "internally tagged enum UserAttentionType"
	var tag any
	rest := 0
	switch x := v.(type) {
	case *serdejson.Object:
		i := slices.IndexFunc(x.Pairs, func(p serdejson.Pair) bool { return p.Key == "type" })
		if i < 0 {
			return nil, errors.New("missing field `type`")
		}
		tag = x.Pairs[i].Val
	case []any:
		if len(x) == 0 {
			return nil, errors.New("missing field `type`")
		}
		tag, rest = x[0], len(x)-1
	default:
		return nil, ipc.InvalidType(v, what)
	}
	name, ok := tag.(string)
	if !ok {
		return nil, ipc.InvalidType(tag, "variant identifier")
	}
	if name != "Critical" && name != "Informational" {
		return nil, unknown("variant", name, []string{"Critical", "Informational"})
	}
	if rest > 0 {
		return nil, fmt.Errorf("invalid length %d, expected 0 elements in sequence", rest)
	}
	return v, nil
}

var (
	sizeShape = enumeration(
		variant{"Physical", coordinates[uint32]("PhysicalSize", "width", "height")},
		variant{"Logical", coordinates[float64]("LogicalSize", "width", "height")})
	positionShape = enumeration(
		variant{"Physical", coordinates[int32]("PhysicalPosition", "x", "y")},
		variant{"Logical", coordinates[float64]("LogicalPosition", "x", "y")})
	pointShape       = coordinates[float64]("PhysicalPosition", "x", "y")
	pixelShape       = optional(enumeration(variant{"Physical", scalar[int32]}, variant{"Logical", scalar[float64]}))
	constraintsShape = structure("WindowSizeConstraints", false,
		shapeField{[]string{"minWidth"}, pixelShape, isOption}, shapeField{[]string{"minHeight"}, pixelShape, isOption},
		shapeField{[]string{"maxWidth"}, pixelShape, isOption}, shapeField{[]string{"maxHeight"}, pixelShape, isOption})
	directionShape = variants("East", "North", "NorthEast", "NorthWest", "South", "SouthEast", "SouthWest", "West")
	progressShape  = structure("ProgressBarState", false,
		shapeField{[]string{"status"}, optional(variants("none", "normal", "indeterminate", "paused", "error")), isOption},
		shapeField{[]string{"progress"}, optional(scalar[uint64]), isOption})
	bytesShape = sequence(scalar[uint8])
	imageShape = untagged("JsImage", expectString("path string"), bytesShape, scalar[uint32], func(v any) (any, error) {
		if _, ok := v.(*serdejson.Object); !ok {
			return nil, errors.New("not an object")
		}
		return structure("", false, shapeField{[]string{"rgba"}, bytesShape, required},
			shapeField{[]string{"width"}, scalar[uint32], required}, shapeField{[]string{"height"}, scalar[uint32], required})(v)
	})
	effectsShape = structure("WindowEffectsConfig", true,
		shapeField{[]string{"effects"}, sequence(variants(
			"appearanceBased", "light", "dark", "mediumLight", "ultraDark", "titlebar", "selection", "menu", "popover",
			"sidebar", "headerView", "sheet", "windowBackground", "hudWindow", "fullScreenUI", "tooltip",
			"contentBackground", "underWindowBackground", "underPageBackground", "liquidGlassRegular",
			"liquidGlassClear", "mica", "micaDark", "micaLight", "tabbed", "tabbedDark", "tabbedLight", "blur", "acrylic",
		)), required},
		shapeField{[]string{"state"}, optional(variants("followsWindowActiveState", "active", "inactive")), isOption},
		shapeField{[]string{"radius"}, optional(scalar[float64]), isOption},
		shapeField{[]string{"color"}, optional(colorShape), isOption},
		shapeField{[]string{"interactive"}, scalar[bool], hasDefault})
	windowConfigShape   = structure("WindowConfig", true, windowConfigFields(false)...)
	windowConfigShape13 = structure("WindowConfig", true, windowConfigFields(true)...)
)

// colorShape asks the decoder of tauriutils, whose texts are those of upstream.
func colorShape(v any) (any, error) {
	_, err := decodeColor(v)
	return v, err
}

func windowConfigFields(modern bool) []shapeField {
	webviewURL := untagged("WebviewUrlDeserializer", scalar[string])
	margin := structure("PreventOverflowMargin", true,
		shapeField{[]string{"width"}, scalar[uint32], required}, shapeField{[]string{"height"}, scalar[uint32], required})
	preventOverflow := untagged("PreventOverflowConfig", scalar[bool], margin)
	trafficLight := structure("LogicalPosition", true,
		shapeField{[]string{"x"}, scalar[float64], required}, shapeField{[]string{"y"}, scalar[float64], required})
	proxyURL := func(v any) (any, error) {
		if _, err := expectString("a string representing an URL")(v); err != nil {
			return nil, err
		}
		if _, err := url.Parse(v.(string)); err != nil {
			return nil, fmt.Errorf("%w: %s", err, serdejson.Quote(v.(string)))
		}
		return v, nil
	}
	text, flag, number := optional(scalar[string]), scalar[bool], optional(scalar[float64])
	fields := []shapeField{
		{[]string{"label"}, scalar[string], hasDefault},
		{[]string{"create"}, flag, hasDefault},
		{[]string{"url"}, webviewURL, hasDefault},
		{[]string{"userAgent", "user-agent"}, text, isOption},
		{[]string{"dragDropEnabled", "drag-drop-enabled"}, flag, hasDefault},
		{[]string{"center"}, flag, hasDefault},
		{[]string{"x"}, number, isOption},
		{[]string{"y"}, number, isOption},
		{[]string{"width"}, scalar[float64], hasDefault},
		{[]string{"height"}, scalar[float64], hasDefault},
		{[]string{"minWidth", "min-width"}, number, isOption},
		{[]string{"minHeight", "min-height"}, number, isOption},
		{[]string{"maxWidth", "max-width"}, number, isOption},
		{[]string{"maxHeight", "max-height"}, number, isOption},
		{[]string{"preventOverflow", "prevent-overflow"}, optional(preventOverflow), isOption},
		{[]string{"resizable"}, flag, hasDefault},
		{[]string{"maximizable"}, flag, hasDefault},
		{[]string{"minimizable"}, flag, hasDefault},
		{[]string{"closable"}, flag, hasDefault},
		{[]string{"title"}, scalar[string], hasDefault},
		{[]string{"fullscreen"}, flag, hasDefault},
		{[]string{"focus"}, flag, hasDefault},
		{[]string{"focusable"}, flag, hasDefault},
		{[]string{"transparent"}, flag, hasDefault},
		{[]string{"maximized"}, flag, hasDefault},
		{[]string{"visible"}, flag, hasDefault},
		{[]string{"decorations"}, flag, hasDefault},
		{[]string{"alwaysOnBottom", "always-on-bottom"}, flag, hasDefault},
		{[]string{"alwaysOnTop", "always-on-top"}, flag, hasDefault},
		{[]string{"visibleOnAllWorkspaces", "visible-on-all-workspaces"}, flag, hasDefault},
		{[]string{"contentProtected", "content-protected"}, flag, hasDefault},
		{[]string{"skipTaskbar", "skip-taskbar"}, flag, hasDefault},
		{[]string{"windowClassname"}, text, isOption},
		{[]string{"noRedirectionBitmap", "no-redirection-bitmap"}, flag, hasDefault},
		{[]string{"theme"}, text, isOption},
		{[]string{"titleBarStyle", "title-bar-style"}, scalar[string], hasDefault},
		{[]string{"trafficLightPosition", "traffic-light-position"}, optional(trafficLight), hasDefault},
		{[]string{"hiddenTitle", "hidden-title"}, flag, hasDefault},
		{[]string{"acceptFirstMouse", "accept-first-mouse"}, flag, hasDefault},
		{[]string{"tabbingIdentifier", "tabbing-identifier"}, text, hasDefault},
		{[]string{"additionalBrowserArgs", "additional-browser-args"}, text, hasDefault},
		{[]string{"shadow"}, flag, hasDefault},
		{[]string{"windowEffects", "window-effects"}, optional(effectsShape), hasDefault},
		{[]string{"incognito"}, flag, hasDefault},
		{[]string{"parent"}, text, isOption},
		{[]string{"proxyUrl", "proxy-url"}, optional(proxyURL), isOption},
		{[]string{"zoomHotkeysEnabled", "zoom-hotkeys-enabled"}, flag, hasDefault},
		{[]string{"browserExtensionsEnabled", "browser-extensions-enabled"}, flag, hasDefault},
		{[]string{"browserAcceleratorKeys", "browser-accelerator-keys"}, flag, hasDefault},
		{[]string{"useHttpsScheme", "use-https-scheme"}, flag, hasDefault},
		{[]string{"devtools"}, optional(flag), isOption},
		{[]string{"backgroundColor", "background-color"}, optional(colorShape), isOption},
		{[]string{"backgroundThrottling", "background-throttling"}, optional(variants("disabled", "suspend", "throttle")), hasDefault},
		{[]string{"javascriptDisabled", "javascript-disabled"}, flag, hasDefault},
		{[]string{"allowLinkPreview", "allow-link-preview"}, flag, hasDefault},
		{[]string{"disableInputAccessoryView", "disable-input-accessory-view", "disable_input_accessory_view"}, flag, hasDefault},
		{[]string{"dataDirectory", "data-directory"}, optional(expectString("path string")), hasDefault},
		{[]string{"dataStoreIdentifier", "data-store-identifier"}, optional(tuple("an array of length 16", 16, scalar[uint8])), hasDefault},
		{[]string{"profileIdentifier", "profile-identifier"}, optional(tuple("an array of length 16", 16, scalar[uint8])), hasDefault},
		{[]string{"scrollBarStyle", "scroll-bar-style"}, variants("default", "fluentOverlay"), hasDefault},
		{[]string{"limitNavigationsToAppBoundDomains", "limit-navigations-to-app-bound-domains"}, flag, hasDefault},
		{[]string{"activityName", "activity-name"}, text, hasDefault},
		{[]string{"createdByActivityName", "created-by-activity-name"}, text, hasDefault},
		{[]string{"requestedBySceneIdentifier", "requested-by-scene-identifier"}, text, hasDefault},
		{[]string{"generalAutofillEnabled", "general-autofill-enabled"}, flag, hasDefault},
		{[]string{"onNewWindow", "on-new-window"}, func(v any) (any, error) { return v, nil }, hasDefault},
	}
	if modern {
		return fields
	}
	return slices.DeleteFunc(fields, func(field shapeField) bool {
		switch field.names[0] {
		case "browserAcceleratorKeys", "profileIdentifier", "onNewWindow":
			return true
		}
		return false
	})
}

// configWith decodes a window configuration in which v is the value of key, or v itself.
func configWith(key string, v any) (tauriutils.WindowConfig, error) {
	if key != "" {
		v = &serdejson.Object{Pairs: []serdejson.Pair{{Key: key, Val: v}}}
	}
	text, err := serdejson.Marshal(v)
	if err != nil {
		return tauriutils.WindowConfig{}, err
	}
	cfg, err := tauriutils.UnmarshalConfigJSON(`{"identifier":"_","app":{"windows":[` + text + `]}}`)
	if err != nil {
		return tauriutils.WindowConfig{}, err
	}
	return cfg.App.Windows[0], nil
}
