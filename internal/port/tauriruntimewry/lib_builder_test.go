// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// The names that Debug of Rust prints.
var (
	cursorNames = strings.Fields(`Default Crosshair Hand Arrow Move Text Wait Help Progress NotAllowed ContextMenu
		Cell VerticalText Alias Copy NoDrop Grab Grabbing AllScroll ZoomIn ZoomOut EResize NResize NeResize NwResize
		SResize SeResize SwResize WResize EwResize NsResize NeswResize NwseResize ColResize RowResize`)
	progressNames  = []string{"None", "Normal", "Indeterminate", "Paused", "Error"}
	attentionNames = []string{"Critical", "Informational"}
	filterNames    = []string{"Always", "Unfocused", "Never"}
	themeNames     = []string{"Light", "Dark"}
)

// debug prints the values in a window builder like Debug of Rust.
func debug(v any) string {
	if v == nil {
		return "None"
	}
	if r := reflect.ValueOf(v); r.Kind() == reflect.Pointer {
		if r.IsNil() {
			return "None"
		}
		return "Some(" + debug(r.Elem().Interface()) + ")"
	}
	switch v := v.(type) {
	case string:
		return strconv.Quote(v)
	case float64:
		if s := strconv.FormatFloat(v, 'f', -1, 64); strings.Contains(s, ".") {
			return s
		} else {
			return s + ".0"
		}
	case dpi.LogicalPixelUnit:
		return "Some(Logical(LogicalUnit(" + debug(v.Unit.Value) + ")))"
	case dpi.PhysicalPixelUnit:
		return fmt.Sprintf("Some(Physical(PhysicalUnit(%d)))", v.Unit.Value)
	case dpi.LogicalPosition:
		return fmt.Sprintf("Logical(LogicalPosition { x: %s, y: %s })", debug(v.X), debug(v.Y))
	case dpi.LogicalSize:
		return fmt.Sprintf("Logical(LogicalSize { width: %s, height: %s })", debug(v.Width), debug(v.Height))
	case dpi.PhysicalSize:
		return fmt.Sprintf("Physical(PhysicalSize { width: %d, height: %d })", v.Width, v.Height)
	case tao.Fullscreen:
		if v.Exclusive == nil && v.Monitor == nil {
			return "Borderless(None)"
		}
	case tao.Theme:
		return themeNames[v]
	case tao.RGBA:
		return fmt.Sprintf("(%d, %d, %d, %d)", v.R, v.G, v.B, v.A)
	case bool, uint64, int:
		return fmt.Sprint(v)
	}
	return fmt.Sprintf("<%T>", v)
}

func some(v any) string {
	if v == nil {
		return "None"
	}
	return "Some(" + debug(v) + ")"
}

func debugBuilder(b tauriruntime.WindowBuilder) string {
	w := b.(WindowBuilderWrapper)
	a := w.inner.Window
	c := a.InnerSizeConstraints
	return fmt.Sprintf("WindowBuilderWrapper { inner: WindowBuilder { window: WindowAttributes { inner_size: %s, "+
		"inner_size_constraints: WindowSizeConstraints { min_width: %s, min_height: %s, max_width: %s, max_height: %s }, "+
		"position: %s, resizable: %t, minimizable: %t, maximizable: %t, closable: %t, fullscreen: %s, title: %q, "+
		"maximized: %t, visible: %t, transparent: %t, decorations: %t, always_on_top: %t, always_on_bottom: %t, "+
		"window_icon: %s, preferred_theme: %s, focused: %t, focusable: %t, content_protection: %t, "+
		"visible_on_all_workspaces: %t, background_color: %s } }, center: %t, prevent_overflow: %s, tabbing_identifier: %s }",
		some(a.InnerSize), debug(c.MinWidth), debug(c.MinHeight), debug(c.MaxWidth), debug(c.MaxHeight), some(a.Position),
		a.Resizable, a.Minimizable, a.Maximizable, a.Closable, debug(a.Fullscreen), a.Title, a.Maximized, a.Visible,
		a.Transparent, a.Decorations, a.AlwaysOnTop, a.AlwaysOnBottom, debug(a.WindowIcon), debug(a.PreferredTheme),
		a.Focused, a.Focusable, a.ContentProtection, a.VisibleOnAllWorkspaces, debug(a.BackgroundColor), w.center,
		some(w.preventOverflow), debug(w.tabbingIdentifier))
}

type builder = tauriruntime.WindowBuilder

var builderMethods = map[string]func(b builder) builder{
	"center":         func(b builder) builder { return b.Center() },
	"position":       func(b builder) builder { return b.Position(1.5, -2) },
	"inner_size":     func(b builder) builder { return b.InnerSize(300, 200.5) },
	"min_inner_size": func(b builder) builder { return b.MinInnerSize(3, 4) },
	"max_inner_size": func(b builder) builder { return b.MaxInnerSize(5, 6) },
	"min_and_max":    func(b builder) builder { return b.MinInnerSize(3, 4).MaxInnerSize(5, 6) },
	"constraints": func(b builder) builder {
		return b.InnerSizeConstraints(tauriruntime.WindowSizeConstraints{
			MinWidth: dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: 1}},
			MaxWidth: dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 9}},
		})
	},
	"prevent_overflow": func(b builder) builder { return b.PreventOverflow() },
	"prevent_overflow_with_margin": func(b builder) builder {
		return b.PreventOverflowWithMargin(dpi.PhysicalSize{Width: 7, Height: 8})
	},
	"resizable":                 func(b builder) builder { return b.Resizable(false) },
	"maximizable":               func(b builder) builder { return b.Maximizable(false) },
	"minimizable":               func(b builder) builder { return b.Minimizable(false) },
	"closable":                  func(b builder) builder { return b.Closable(false) },
	"title":                     func(b builder) builder { return b.Title("Another") },
	"fullscreen":                func(b builder) builder { return b.Fullscreen(true) },
	"fullscreen_off":            func(b builder) builder { return b.Fullscreen(true).Fullscreen(false) },
	"focused":                   func(b builder) builder { return b.Focused(false) },
	"focusable":                 func(b builder) builder { return b.Focusable(false) },
	"maximized":                 func(b builder) builder { return b.Maximized(true) },
	"visible":                   func(b builder) builder { return b.Visible(false) },
	"decorations":               func(b builder) builder { return b.Decorations(false) },
	"always_on_bottom":          func(b builder) builder { return b.AlwaysOnBottom(true) },
	"always_on_top":             func(b builder) builder { return b.AlwaysOnTop(true) },
	"visible_on_all_workspaces": func(b builder) builder { return b.VisibleOnAllWorkspaces(true) },
	"content_protected":         func(b builder) builder { return b.ContentProtected(true) },
	"shadow":                    func(b builder) builder { return b.Shadow(false) },
	"skip_taskbar":              func(b builder) builder { return b.SkipTaskbar(true) },
	"background_color":          func(b builder) builder { return b.BackgroundColor(tauriutils.Color{R: 1, G: 2, B: 3, A: 4}) },
	"theme_dark":                func(b builder) builder { return b.Theme(ptr(tauriutils.ThemeDark)) },
	"theme_light":               func(b builder) builder { return b.Theme(ptr(tauriutils.ThemeLight)) },
	"theme_none":                func(b builder) builder { return b.Theme(ptr(tauriutils.ThemeDark)).Theme(nil) },
	"window_classname":          func(b builder) builder { return b.WindowClassname("Class") },
	"no_redirection_bitmap":     func(b builder) builder { return b.NoRedirectionBitmap(true) },
	"title_bar_visible":         func(b builder) builder { return b.TitleBarStyle(tauriutils.TitleBarStyleVisible) },
	"title_bar_transparent":     func(b builder) builder { return b.TitleBarStyle(tauriutils.TitleBarStyleTransparent) },
	"title_bar_overlay":         func(b builder) builder { return b.TitleBarStyle(tauriutils.TitleBarStyleOverlay) },
	"traffic_light_position":    func(b builder) builder { return b.TrafficLightPosition(dpi.LogicalPosition{X: 3, Y: 4}) },
	"hidden_title":              func(b builder) builder { return b.HiddenTitle(true) },
	"tabbing_identifier":        func(b builder) builder { return b.TabbingIdentifier("tabs") },
}

// TestBuilderRecording compares with what the crate itself makes of the same arguments on macOS.
func TestBuilderRecording(t *testing.T) {
	file, err := os.Open("testdata/builder/recording-macos.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	system := newFakeSystem(OSMacOS)
	start := func() builder { return newWindowBuilder(system) }
	number := func(s string) int { n, _ := strconv.Atoi(s); return n }
	counts := map[string]int{}
	for lines := bufio.NewScanner(file); lines.Scan(); {
		parts := strings.SplitN(lines.Text(), "\t", 3)
		if len(parts) != 3 {
			t.Fatalf("line %q", lines.Text())
		}
		name, argument, got := parts[0], parts[1], ""
		counts[name]++
		switch name {
		case "new":
			got = debugBuilder(start())
		case "method":
			if method := builderMethods[argument]; method != nil {
				got = debugBuilder(method(start()))
			}
		case "config":
			config, err := tauriutils.ParseJSON(`{"identifier":"a.b","app":{"windows":[`+argument+`]}}`, "tauri.conf.json")
			if err != nil {
				t.Fatal(err)
			}
			got = debugBuilder(newWindowBuilderWithConfig(system, &config.App.Windows[0]))
		case "get_theme":
			var themes []string
			for _, theme := range []*tauriutils.Theme{nil, ptr(tauriutils.ThemeDark), ptr(tauriutils.ThemeLight)} {
				if theme = start().Theme(theme).GetTheme(); theme == nil {
					themes = append(themes, "None")
				} else {
					themes = append(themes, "Some("+themeNames[*toTaoTheme(theme)]+")")
				}
			}
			got = "[" + strings.Join(themes, ", ") + "]"
		case "has_icon":
			with, err := start().Icon(tauriruntime.Icon{RGBA: make([]byte, 4), Width: 1, Height: 1})
			if err != nil {
				t.Fatal(err)
			}
			got = fmt.Sprintf("(%t, %t)", start().HasIcon(), with.HasIcon())
			with.Close()
		case "icon":
			var length int
			var width, height uint32
			if _, err := fmt.Sscan(argument, &length, &width, &height); err != nil {
				t.Fatal(err)
			}
			icon, err := taoIcon(system, tauriruntime.Icon{RGBA: make([]byte, length), Width: width, Height: height})
			if got = `Ok("icon")`; err != nil {
				got = fmt.Sprintf("Err(%q)", err.Error())
			}
			icon.Close()
		case "cursor":
			got = cursorNames[cursorIcon(tauriruntime.CursorIcon(number(argument)))]
		case "progress":
			var state tauriruntime.ProgressBarState
			if argument != "" {
				state = tauriruntime.ProgressBarState{
					Status: ptr(tauriruntime.ProgressBarStatus(number(argument))), Progress: ptr(uint64(40)), DesktopFilename: ptr("x"),
				}
			}
			out, status := progressBarState(state), "None"
			if out.State != nil {
				status = fmt.Sprintf("Some(%q)", progressNames[*out.State])
			}
			got = fmt.Sprintf("(%s, %s, %s)", status, debug(out.Progress), debug(out.DesktopFilename))
		case "attention":
			got = attentionNames[userAttentionType(tauriruntime.UserAttentionType(number(argument)))]
		case "device":
			got = filterNames[deviceEventFilter(tauriruntime.DeviceEventFilter(number(argument)))]
		case "theme":
			got = fmt.Sprintf("(%s, %s)", themeNames[*toTaoTheme(ptr(mapTheme(tao.ThemeLight)))], themeNames[*toTaoTheme(ptr(mapTheme(tao.ThemeDark)))])
		case "rect":
			rect := rectFromWry(rectToWry(tauriruntime.Rect{Position: dpi.LogicalPosition{X: 1, Y: 2}, Size: dpi.LogicalSize{Width: 3, Height: 4}}))
			got = fmt.Sprintf("Rect { position: %s, size: %s }", debug(rect.Position), debug(rect.Size))
		}
		if got != parts[2] {
			t.Errorf("%s %s:\ngot  %s\nwant %s", name, argument, got, parts[2])
		}
	}
	if counts["new"] != 1 || counts["method"] != len(builderMethods) || counts["config"] != 25 || counts["icon"] != 6 ||
		counts["cursor"] != len(cursorNames) || counts["progress"] != 6 {
		t.Errorf("the recording has %v", counts)
	}
}

// TestPlatformAttributes: Debug of the crate leaves out what only one system has, so this is read from the
// source: which method changes what on which system, and that it changes nothing elsewhere.
func TestPlatformAttributes(t *testing.T) {
	type attributes = PlatformAttributes
	all := []OS{OSMacOS, OSWindows, OSLinux, OSIOS, OSAndroid}
	parent := new(int)
	for name, tc := range map[string]struct {
		change func(b builder) builder
		on     map[OS]func(a *attributes)
	}{
		"Shadow": {func(b builder) builder { return b.Shadow(false) }, map[OS]func(*attributes){
			OSMacOS:   func(a *attributes) { a.HasShadow = false },
			OSWindows: func(a *attributes) { a.UndecoratedShadow = false },
		}},
		"Owner": {func(b builder) builder { return b.Parent(4).Owner(5) }, map[OS]func(*attributes){
			OSMacOS:   func(a *attributes) { a.ParentWindow = 4 },
			OSWindows: func(a *attributes) { a.OwnerWindow = 5 },
		}},
		"Parent": {func(b builder) builder { return b.Owner(5).Parent(6) }, map[OS]func(*attributes){
			OSMacOS:   func(a *attributes) { a.ParentWindow = 6 },
			OSWindows: func(a *attributes) { a.ParentWindow = 6 },
		}},
		"TransientFor": {func(b builder) builder { return b.TransientFor(parent) }, map[OS]func(*attributes){
			OSLinux: func(a *attributes) { a.TransientFor = parent },
		}},
		"DragAndDrop": {func(b builder) builder { return b.DragAndDrop(false) }, map[OS]func(*attributes){
			OSWindows: func(a *attributes) { a.DragAndDrop = false },
		}},
		"TitleBarStyle": {func(b builder) builder { return b.TitleBarStyle(tauriutils.TitleBarStyleOverlay) }, map[OS]func(*attributes){
			OSMacOS: func(a *attributes) { a.TitlebarTransparent, a.FullsizeContentView = true, true },
		}},
		"TrafficLightPosition": {builderMethods["traffic_light_position"], map[OS]func(*attributes){
			OSMacOS: func(a *attributes) { a.TrafficLightInset = dpi.LogicalPosition{X: 3, Y: 4} },
		}},
		"HiddenTitle": {builderMethods["hidden_title"], map[OS]func(*attributes){
			OSMacOS: func(a *attributes) { a.TitleHidden = true },
		}},
		"TabbingIdentifier": {builderMethods["tabbing_identifier"], map[OS]func(*attributes){
			OSMacOS: func(a *attributes) { a.TabbingIdentifier = ptr("tabs") },
		}},
		"SkipTaskbar": {builderMethods["skip_taskbar"], map[OS]func(*attributes){
			OSWindows: func(a *attributes) { a.SkipTaskbar = true },
			OSLinux:   func(a *attributes) { a.SkipTaskbar = true },
		}},
		"WindowClassname": {builderMethods["window_classname"], map[OS]func(*attributes){
			OSWindows: func(a *attributes) { a.WindowClassname = "Class" },
		}},
		"NoRedirectionBitmap": {builderMethods["no_redirection_bitmap"], map[OS]func(*attributes){
			OSWindows: func(a *attributes) { a.NoRedirectionBitmap = true },
		}},
		"ActivityName": {func(b builder) builder { return b.ActivityName("Main") }, map[OS]func(*attributes){
			OSAndroid: func(a *attributes) { a.ActivityName = ptr("Main") },
		}},
		"CreatedByActivityName": {func(b builder) builder { return b.CreatedByActivityName("First") }, map[OS]func(*attributes){
			OSAndroid: func(a *attributes) { a.CreatedByActivityName = ptr("First") },
		}},
		"RequestedBySceneIdentifier": {func(b builder) builder { return b.RequestedBySceneIdentifier("scene") }, map[OS]func(*attributes){
			OSIOS: func(a *attributes) { a.RequestingSceneIdentifier = ptr("scene") },
		}},
	} {
		for _, os := range all {
			start := newWindowBuilder(newFakeSystem(os))
			want := start.(WindowBuilderWrapper).inner.Platform
			if change := tc.on[os]; change != nil {
				change(&want)
			}
			if got := tc.change(start).(WindowBuilderWrapper).inner.Platform; !reflect.DeepEqual(got, want) {
				g, _ := json.Marshal(got)
				w, _ := json.Marshal(want)
				t.Errorf("%s on system %v:\ngot  %s\nwant %s", name, os, g, w)
			}
		}
	}
}
