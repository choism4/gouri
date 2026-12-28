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
	tupleEffectsShape   = windowEffectsShape(false, tauriutils.TupleColor)
	classicEffectsShape = windowEffectsShape(false, tauriutils.RadixColor)
	radixEffectsShape   = windowEffectsShape(true, tauriutils.RadixColor)
	effectsShape        = windowEffectsShape(true, tauriutils.CurrentColor)
	windowConfigShape   = windowSchema{minor: 10}.configShape()
	windowConfigShape13 = windowSchema{minor: 11}.configShape()
)

func windowEffectsShape(liquidGlass bool, format tauriutils.ColorFormat) shape {
	names := []string{"appearanceBased", "light", "dark", "mediumLight", "ultraDark", "titlebar", "selection", "menu", "popover",
		"sidebar", "headerView", "sheet", "windowBackground", "hudWindow", "fullScreenUI", "tooltip",
		"contentBackground", "underWindowBackground", "underPageBackground"}
	if liquidGlass {
		names = append(names, "liquidGlassRegular", "liquidGlassClear")
	}
	names = append(names, "mica", "micaDark", "micaLight", "tabbed", "tabbedDark", "tabbedLight", "blur", "acrylic")
	fields := []shapeField{
		{[]string{"effects"}, sequence(variants(names...)), required},
		{[]string{"state"}, optional(variants("followsWindowActiveState", "active", "inactive")), isOption},
		{[]string{"radius"}, optional(scalar[float64]), isOption},
		{[]string{"color"}, optional(colorShape(format)), isOption},
	}
	if liquidGlass {
		fields = append(fields, shapeField{[]string{"interactive"}, scalar[bool], hasDefault})
	}
	return structure("WindowEffectsConfig", true, fields...)
}

// WindowConfig and WindowEffectsConfig come from tauri-utils. Their
// serde formats can change independently of the tauri crate.
type windowSchema struct {
	minor uint64
	color tauriutils.ColorFormat
}

func (s windowSchema) effects() shape {
	switch {
	case s.minor == 0:
		return tupleEffectsShape
	case s.minor < 10:
		return classicEffectsShape
	case s.color == tauriutils.RadixColor:
		return radixEffectsShape
	default:
		return effectsShape
	}
}

func colorShape(format tauriutils.ColorFormat) shape {
	return func(v any) (any, error) {
		c, err := format.Decode(v)
		if err != nil {
			return nil, err
		}
		// Normalize here so the shared config reader does not parse
		// valid legacy strings again under the current rules.
		return []any{uint64(c.R), uint64(c.G), uint64(c.B), uint64(c.A)}, nil
	}
}

func onNewWindowShape(v any) (any, error) {
	_, err := configWith("onNewWindow", v)
	return v, err
}

// Through 2.5, create_webview took the label separately and deserialized
// WebviewConfig. That type ignored unknown fields, required all four bounds,
// and accepted null for dragDropEnabled. Only copy fields the old builder
// actually used into the shared window configuration.
func childWebviewConfig(version, label string, effects shape) func(any) (tauriutils.WindowConfig, error) {
	flag := scalar[bool]
	number := scalar[float64]
	fields := []shapeField{
		{[]string{"url"}, untagged("WebviewUrlDeserializer", scalar[string]), hasDefault},
		{[]string{"userAgent"}, optional(scalar[string]), isOption},
		{[]string{"dragDropEnabled"}, optional(flag), isOption},
		{[]string{"x"}, number, required},
		{[]string{"y"}, number, required},
		{[]string{"width"}, number, required},
		{[]string{"height"}, number, required},
		{[]string{"transparent"}, flag, hasDefault},
	}
	if !coreBefore(version, 1) {
		fields = append(fields, shapeField{[]string{"focus"}, flag, hasDefault})
	}
	fields = append(fields,
		shapeField{[]string{"acceptFirstMouse"}, flag, hasDefault},
		shapeField{[]string{"windowEffects"}, optional(effects), isOption},
		shapeField{[]string{"incognito"}, flag, hasDefault},
		shapeField{[]string{"zoomHotkeysEnabled"}, flag, hasDefault},
	)
	if !coreBefore(version, 3) {
		fields = append(fields, shapeField{[]string{"backgroundThrottling"}, optional(variants("disabled", "suspend", "throttle")), hasDefault})
	}
	if !coreBefore(version, 4) {
		fields = append(fields, shapeField{[]string{"javascriptDisabled"}, flag, hasDefault})
	}
	if !coreBefore(version, 5) {
		fields = append(fields, shapeField{[]string{"allowLinkPreview"}, flag, hasDefault},
			shapeField{[]string{"disableInputAccessoryView"}, flag, hasDefault})
	}
	validate := structure("WebviewConfig", false, fields...)
	return func(v any) (tauriutils.WindowConfig, error) {
		value, err := validate(v)
		if err != nil {
			return tauriutils.WindowConfig{}, err
		}
		pairs := value.(*serdejson.Object).Pairs
		for i, p := range pairs {
			if p.Key == "dragDropEnabled" && p.Val == nil {
				pairs[i].Val = true
			}
		}
		cfg, err := configWith("", value)
		cfg.Label = label
		return cfg, err
	}
}

func (s windowSchema) configShape() shape {
	minor, format := s.minor, s.color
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
		{[]string{"windowEffects", "window-effects"}, optional(s.effects()), hasDefault},
		{[]string{"incognito"}, flag, hasDefault},
		{[]string{"parent"}, text, isOption},
		{[]string{"proxyUrl", "proxy-url"}, optional(proxyURL), isOption},
		{[]string{"zoomHotkeysEnabled", "zoom-hotkeys-enabled"}, flag, hasDefault},
		{[]string{"browserExtensionsEnabled", "browser-extensions-enabled"}, flag, hasDefault},
		{[]string{"browserAcceleratorKeys", "browser-accelerator-keys"}, flag, hasDefault},
		{[]string{"useHttpsScheme", "use-https-scheme"}, flag, hasDefault},
		{[]string{"devtools"}, optional(flag), isOption},
		{[]string{"backgroundColor", "background-color"}, optional(colorShape(format)), isOption},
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
		{[]string{"onNewWindow", "on-new-window"}, onNewWindowShape, hasDefault},
	}
	if minor == 0 {
		// These kebab-case aliases first appeared in tauri-utils 2.1.
		for i, f := range fields {
			switch f.names[0] {
			case "proxyUrl", "zoomHotkeysEnabled", "browserExtensionsEnabled":
				fields[i].names = f.names[:1]
			}
		}
	}
	fields = slices.DeleteFunc(fields, func(field shapeField) bool {
		return minor < windowFieldSince(field.names[0])
	})
	return structure("WindowConfig", true, fields...)
}

// Keep the declaration order for sequence values and serde's unknown-field
// diagnostics. Versions here belong to tauri-utils, not tauri.
func windowFieldSince(name string) uint64 {
	switch name {
	case "windowClassname", "useHttpsScheme", "devtools", "backgroundColor":
		return 1
	case "backgroundThrottling":
		return 2
	case "trafficLightPosition", "javascriptDisabled":
		return 3
	case "preventOverflow", "allowLinkPreview", "disableInputAccessoryView":
		return 4
	case "focusable":
		return 7
	case "dataDirectory", "dataStoreIdentifier", "scrollBarStyle":
		return 8
	case "activityName", "createdByActivityName", "requestedBySceneIdentifier", "generalAutofillEnabled":
		return 9
	case "noRedirectionBitmap", "limitNavigationsToAppBoundDomains":
		return 10
	case "browserAcceleratorKeys", "profileIdentifier", "onNewWindow":
		return 11
	}
	return 0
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
