// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/trayicon"
)

// headless is headless/muda.rs and headless/tray.rs of testdata/menutray: a menu and a tray system that
// make nothing native and print each call.
type headless struct {
	t    testing.TB
	os   muda.TargetOS
	made int // menus and items
	// failAt is the number of the menu that cannot be made.
	failAt int
	// fail is what making a tray icon and setting an icon return.
	fail error
	// noRect is true for a tray icon that has no place.
	noRect bool
	// tempDirs are the folders of the tray icons; Rust does not print them.
	tempDirs []string
	// icons and trays count the others.
	icons, trays int
	// onMain says if the caller is on the main thread; every call has to be. Icons are made anywhere.
	onMain func() bool

	mu   sync.Mutex
	out  strings.Builder
	open map[string]bool // native objects that are not released
	// during runs once, inside the next call that starts with the text.
	during struct {
		call string
		f    func()
	}
}

func (s *headless) printf(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	s.mu.Lock()
	fmt.Fprintln(&s.out, line)
	f := s.during.f
	if f != nil && strings.HasPrefix(strings.TrimSpace(line), s.during.call) {
		s.during.f = nil
	} else {
		f = nil
	}
	s.mu.Unlock()
	if f != nil {
		f()
	}
}

func (s *headless) native(name, format string, args ...any) {
	s.t.Helper()
	if !s.onMain() {
		s.t.Errorf("%s: %s is not on the main thread", name, fmt.Sprintf(format, args...))
	}
	s.printf("  "+name+" "+format, args...)
}

// take returns what was printed since the last time.
func (s *headless) take() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	text := s.out.String()
	s.out.Reset()
	return text
}

func (s *headless) hold(name string, held bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open == nil {
		s.open = map[string]bool{}
	}
	if s.open[name] == held {
		s.t.Errorf("%s: open is %v already", name, held)
	}
	if held {
		s.open[name] = true
	} else {
		delete(s.open, name)
	}
}

func (s *headless) targetOS() muda.TargetOS        { return s.os }
func (s *headless) AppName() (string, bool)        { return "recorder", true }
func (s *headless) DispatchOnMainThread(fn func()) { fn() }

type headlessIcon struct {
	s    *headless
	name string
	text string
}

func (i headlessIcon) String() string { return i.text }
func (i headlessIcon) Close()         { i.s.hold(i.name, false) }

func (s *headless) icon(rgba []byte, width, height uint32) headlessIcon {
	s.mu.Lock()
	s.icons++
	name := fmt.Sprint("icon ", s.icons)
	s.mu.Unlock()
	s.hold(name, true)
	return headlessIcon{s, name, fmt.Sprintf("%dx%d:%s", width, height, strings.ReplaceAll(fmt.Sprint(rgba), " ", ", "))}
}

func (s *headless) IconFromRGBA(rgba []byte, width, height uint32) (muda.PlatformIcon, muda.BadIcon) {
	return s.icon(rgba, width, height), nil
}

func iconTypeText(icon *muda.IconType) string {
	switch {
	case icon == nil:
		return "none"
	case icon.Native != nil:
		for _, x := range nativeIcons {
			if *icon.Native == muda.NativeIconFromKind(x.icon) {
				return x.name
			}
		}
		return "an unknown native icon"
	}
	return icon.Custom.String()
}

func acceleratorText(a *muda.MenuAccelerator) string {
	switch {
	case a == nil:
		return "none"
	case a.Physical != nil:
		return fmt.Sprintf("%d+%s", a.Physical.Modifiers(), a.Physical.Key())
	}
	return fmt.Sprint(a.Logical)
}

func numberOf(item muda.MenuItemKind) string {
	ref := item.Platform()
	defer ref.Close()
	return ref.Item().(*headlessMenu).name
}

var predefinedNames = map[muda.PredefinedKind]string{
	muda.PredefinedSeparator: "Separator", muda.PredefinedCopy: "Copy", muda.PredefinedCut: "Cut", muda.PredefinedPaste: "Paste",
	muda.PredefinedSelectAll: "SelectAll", muda.PredefinedUndo: "Undo", muda.PredefinedRedo: "Redo", muda.PredefinedMinimize: "Minimize",
	muda.PredefinedMaximize: "Maximize", muda.PredefinedFullscreen: "Fullscreen", muda.PredefinedHide: "Hide",
	muda.PredefinedHideOthers: "HideOthers", muda.PredefinedShowAll: "ShowAll", muda.PredefinedCloseWindow: "CloseWindow",
	muda.PredefinedQuit: "Quit", muda.PredefinedServices: "Services", muda.PredefinedBringAllToFront: "BringAllToFront",
}

func aboutText(item muda.MenuItemKind) string {
	p, ok := item.(muda.MenuItemKindPredefined)
	if !ok {
		return ""
	}
	kind := p.Item.ItemType()
	if kind.Kind != muda.PredefinedAbout {
		return " " + predefinedNames[kind.Kind]
	}
	a := kind.About
	if a == nil {
		return " About(None)"
	}
	defer a.Close()
	var texts []string
	for _, text := range []*string{a.Name, a.Version, a.ShortVersion, a.Comments, a.Copyright, a.License, a.Website, a.WebsiteLabel, a.Credits} {
		if text == nil {
			texts = append(texts, "-")
		} else {
			texts = append(texts, *text)
		}
	}
	authors, icon := "-", "none"
	if a.Authors != nil {
		authors = strings.Join(a.Authors, "|")
	}
	if a.Icon != nil {
		icon = a.Icon.String()
	}
	return fmt.Sprintf(" About(%s authors=%s icon=%s)", strings.Join(texts, "|"), authors, icon)
}

func optionText(text *string) string {
	if text == nil {
		return "None"
	}
	return "Some(" + strconv.Quote(*text) + ")"
}

// float is Debug of f64.
func float(v float64) string {
	text := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return text
}

func positionText(p dpi.Position) string {
	switch p := p.(type) {
	case dpi.PhysicalPosition:
		return fmt.Sprintf("Some(Physical(PhysicalPosition { x: %d, y: %d }))", p.X, p.Y)
	case dpi.LogicalPosition:
		return fmt.Sprintf("Some(Logical(LogicalPosition { x: %s, y: %s }))", float(p.X), float(p.Y))
	}
	return "None"
}

// headlessMenu is PlatformMenu and PlatformMenuItem.
type headlessMenu struct {
	s         *headless
	name      string
	container bool
	menu      bool
}

func (s *headless) newMenu(kind string, action *muda.MenuItemAction) *headlessMenu {
	s.mu.Lock()
	s.made++
	m := &headlessMenu{s: s, name: fmt.Sprint("#", s.made), container: kind != "item", menu: kind == "menu"}
	s.mu.Unlock()
	s.hold(m.name, true)
	switch {
	case action == nil:
		s.native(m.name, "%s", kind)
	case action.Kind == muda.MenuItemActionEmit:
		s.native(m.name, "%s emit %q", kind, action.ID.Value)
	case action.Kind == muda.MenuItemActionToggle:
		s.native(m.name, "%s toggle %q", kind, action.ID.Value)
	default:
		s.native(m.name, "%s predefined", kind)
	}
	return m
}

var errHeadless = errors.New("the system makes no menu")

func (s *headless) NewMenu() (muda.PlatformMenu, error) {
	if s.made+1 == s.failAt {
		return nil, errHeadless
	}
	return s.newMenu("menu", nil), nil
}
func (s *headless) NewMenuItem(a muda.MenuItemAction) muda.PlatformMenuItem {
	return s.newMenu("item", &a)
}
func (s *headless) NewSubmenu(a muda.MenuItemAction) (muda.PlatformMenuItem, error) {
	if s.made+1 == s.failAt {
		return nil, errHeadless
	}
	return s.newMenu("submenu", &a), nil
}

func (m *headlessMenu) Attach(item muda.MenuItemKind, op muda.AddOp) error {
	place := "at the end"
	if op.Kind == muda.AddOpInsert {
		place = fmt.Sprint("at ", op.Position)
	}
	a := item.PlatformAttachArgs()
	defer a.Close()
	m.s.native(m.name, "attach %s %s: %q enabled=%v checked=%v accelerator=%s icon=%s%s", numberOf(item), place, a.Text, a.Enabled, a.Checked,
		acceleratorText(a.Accelerator), iconTypeText(a.Icon), aboutText(item))
	return nil
}

func (m *headlessMenu) RemoveAt(position int, item muda.MenuItemKind) {
	m.s.native(m.name, "remove %s at %d", numberOf(item), position)
}

func (m *headlessMenu) Destroy(children []muda.MenuItemKind) {
	if m.container {
		names := ""
		for _, child := range children {
			names += " " + numberOf(child)
		}
		m.s.native(m.name, "destroy with%s", names)
	}
}

func (m *headlessMenu) Close() {
	m.s.hold(m.name, false)
	if !m.menu {
		m.s.native(m.name, "drop")
	}
}

func (m *headlessMenu) Text() (string, bool) { return "", false }
func (m *headlessMenu) SetText(text string, a *muda.MenuAccelerator) {
	m.s.native(m.name, "set_text %q %s", text, acceleratorText(a))
}
func (m *headlessMenu) SetStyledText(text string, _ []muda.StyledTextPart, _ *muda.MenuAccelerator) {
	m.s.native(m.name, "set_styled_text %q", text)
}
func (m *headlessMenu) IsEnabled() (bool, bool) { return false, false }
func (m *headlessMenu) SetEnabled(enabled bool) { m.s.native(m.name, "set_enabled %v", enabled) }
func (m *headlessMenu) SetAccelerator(text string, a *muda.MenuAccelerator) error {
	m.s.native(m.name, "set_accelerator %q %s", text, acceleratorText(a))
	return nil
}
func (m *headlessMenu) IsChecked() (bool, bool) { return false, false }
func (m *headlessMenu) SetChecked(checked bool) { m.s.native(m.name, "set_checked %v", checked) }
func (m *headlessMenu) SetIcon(icon *muda.IconType) error {
	m.s.native(m.name, "set_icon %s", iconTypeText(icon))
	return m.s.fail
}

func menuNumber(menu muda.ContextMenu) (name string) {
	if menu == nil {
		return "none"
	}
	if err := menu.WithPlatform(func(c muda.PlatformContainer) { name = c.(*headlessMenu).name }); err != nil {
		return err.Error()
	}
	return name
}

func (s *headless) popup(menu muda.ContextMenu, _ *Window, position dpi.Position) error {
	s.native(menuNumber(menu), "show %s", positionText(position))
	return nil
}

// headlessMacos also has the menu of the application.
type headlessMacos struct{ *headless }

func (s headlessMacos) initForApp(menu *muda.Menu) error {
	s.native(menuNumber(menu), "init for the application")
	return nil
}
func (s headlessMacos) removeForApp(menu *muda.Menu) error {
	s.native(menuNumber(menu), "remove for the application")
	return nil
}
func (s headlessMacos) setAsWindowsMenu(menu *muda.Submenu) error {
	s.native(menuNumber(menu), "set as the windows menu")
	return nil
}
func (s headlessMacos) setAsHelpMenu(menu *muda.Submenu) error {
	s.native(menuNumber(menu), "set as the help menu")
	return nil
}

type headlessTrays struct{ *headless }

func (s headlessTrays) IconFromRGBA(rgba []byte, width, height uint32) (trayicon.PlatformIcon, trayicon.BadIcon) {
	return s.icon(rgba, width, height), nil
}

func trayIconText(icon *trayicon.Icon) string {
	if icon == nil {
		return "none"
	}
	return icon.String()
}

type headlessTray struct {
	s         *headless
	name, key string
	template  bool
	menu      muda.ContextMenu
}

func (s headlessTrays) NewTrayIcon(id trayicon.TrayIconId, a trayicon.TrayIconAttributes) (trayicon.PlatformTrayIcon, error) {
	if s.fail != nil {
		return nil, s.fail
	}
	if a.TempDirPath != nil {
		s.tempDirs = append(s.tempDirs, *a.TempDirPath)
	}
	t := &headlessTray{s: s.headless, template: a.IconIsTemplate, name: fmt.Sprintf("tray %q", id)}
	if a.Menu != nil {
		t.menu = a.Menu.CloneContextMenu()
	}
	s.mu.Lock()
	s.trays++
	key := s.trays
	s.mu.Unlock()
	t.key = fmt.Sprint("tray ", key)
	s.hold(t.key, true)
	t.log("new menu=%s icon=%s tooltip=%s title=%s template=%v left=%v right=%v", menuNumber(a.Menu), trayIconText(a.Icon), optionText(a.Tooltip),
		optionText(a.Title), a.IconIsTemplate, a.MenuOnLeftClick, a.MenuOnRightClick)
	return t, nil
}

func (t *headlessTray) log(format string, args ...any) { t.s.native(t.name, format, args...) }

func (t *headlessTray) SetNativeIcon(icon *muda.NativeIconValue) error {
	t.template = false
	if icon == nil {
		t.log("set_native_icon None")
	} else {
		t.log("set_native_icon %s", icon.FreedesktopName(false))
	}
	return nil
}
func (t *headlessTray) SetIcon(icon *trayicon.Icon) error {
	t.template = false
	t.log("set_icon %s", trayIconText(icon))
	return nil
}
func (t *headlessTray) SetMenu(menu muda.ContextMenu) error {
	t.log("set_menu %s", menuNumber(menu))
	old := t.menu
	if t.menu = nil; menu != nil {
		t.menu = menu.CloneContextMenu()
	}
	if old != nil {
		old.Close()
	}
	return nil
}
func (t *headlessTray) SetTooltip(tooltip *string) error {
	t.log("set_tooltip %s", optionText(tooltip))
	return nil
}
func (t *headlessTray) SetTitle(title *string) { t.log("set_title %s", optionText(title)) }
func (t *headlessTray) SetVisible(visible bool) error {
	t.log("set_visible %v", visible)
	return nil
}
func (t *headlessTray) SetTempDirPath(path *string) {
	t.s.tempDirs = append(t.s.tempDirs, optionText(path))
}
func (t *headlessTray) IconIsTemplate() bool { return t.template }
func (t *headlessTray) SetIconAsTemplate(isTemplate bool) {
	t.template = isTemplate
	t.log("set_icon_as_template %v", isTemplate)
}
func (t *headlessTray) SetIconWithAsTemplate(icon *trayicon.Icon, isTemplate bool) error {
	t.template = isTemplate
	t.log("set_icon_with_as_template %s %v", trayIconText(icon), isTemplate)
	return nil
}
func (t *headlessTray) SetShowMenuOnLeftClick(enable bool) {
	t.log("set_show_menu_on_left_click %v", enable)
}
func (t *headlessTray) SetShowMenuOnRightClick(enable bool) {
	t.log("set_show_menu_on_right_click %v", enable)
}
func (t *headlessTray) ShowMenu() { t.log("show_menu") }
func (t *headlessTray) Rect() (trayicon.Rect, bool) {
	return trayicon.Rect{Position: dpi.PhysicalPositionF64{X: 1.5, Y: -2.5}, Size: dpi.PhysicalSize{Width: 3, Height: 4}}, !t.s.noRect
}
func (t *headlessTray) Close() {
	t.s.hold(t.key, false)
	t.log("drop")
	if t.menu != nil {
		t.menu.Close()
	}
}
