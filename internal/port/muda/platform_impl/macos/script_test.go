// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package macos

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
	"github.com/choism4/gouri/internal/port/muda"
)

// Scripts run in the published muda crate (testdata/upstream/src/main.rs) and here. After each step both
// sides read the native menus back and have to agree. This file is the Go side.

// step is the name of an operation and its arguments.
type step []any

func (s step) str(i int) string {
	if i < len(s) {
		if v, ok := s[i].(string); ok {
			return v
		}
	}
	return ""
}

func (s step) at(i int) any {
	if i < len(s) {
		return s[i]
	}
	return nil
}

func (s step) bool(i int) bool { return s.at(i) == true }

// outcome is what the Rust program prints for a step. The last one of a script has only Left.
type outcome struct {
	Result any      `json:"result"`
	Events []string `json:"events"`
	Alive  int      `json:"alive"`
	State  any      `json:"state"`
	Left   *int     `json:"left"`
}

// probe is what reading back needs beyond appKit. The Go code under test does not use it.
type probe interface {
	see(o id) // remember o weakly
	alive() int
	className(o id) string
	selName(o id) string // of the action
	imageName(o id) string
	// styled is the text of an attributed string and the ranges in the secondary colour.
	styled(o id) string
	popup(w *world, name string, position any) any
	// aboutPanel is what the About panel shows, which it closes.
	aboutPanel() []any
}

type world struct {
	t     testing.TB
	b     *Backend
	make  muda.PlatformBackend // b, or what records its items
	probe probe
	live  bool
	// withRefs compares the reference counts too.
	withRefs bool
	items    map[string]muda.MenuItemKind
	menus    map[string]*muda.Menu
	held     map[string]id
	places   map[id]string // where read saw an NSMenu first
	orphans  map[id]bool   // instances that a submenu left behind, see TestQuirkFailedChildLeaks
	forever  int           // how many of them are never freed
}

func accelerator(v any) (*muda.Accelerator, *muda.KeyAccelerator) {
	a, ok := v.([]any)
	if !ok {
		return nil, nil
	}
	mods, key := kt.Modifiers(uint32(a[0].(float64))), a[2].(string)
	switch a[1] {
	case "code":
		code, err := kt.ParseCode(key)
		if err != nil {
			panic(err)
		}
		out := muda.NewAccelerator(mods, code)
		return &out, nil
	case "named":
		named, err := kt.ParseNamedKey(key)
		if err != nil {
			panic(err)
		}
		out := muda.NewKeyAccelerator(mods, kt.KeyNamed{Value: named})
		return nil, &out
	}
	out := muda.NewKeyAccelerator(mods, kt.KeyCharacter{Value: key})
	return nil, &out
}

func (w *world) icon(v any) *muda.Icon {
	size, ok := v.([]any)
	if !ok {
		return nil
	}
	width, height := uint32(size[0].(float64)), uint32(size[1].(float64))
	rgba := make([]byte, width*height*4)
	for i := range rgba {
		rgba[i] = byte(i)
	}
	icon, err := muda.IconFromRGBA(w.b, rgba, width, height)
	if err != nil {
		panic(err)
	}
	return &icon
}

// nativeIcons are the names of the kinds, in order.
var nativeIcons = strings.Fields(`
Add Advanced Bluetooth Bookmarks Caution ColorPanel ColumnView Computer EnterFullScreen Everyone
ExitFullScreen FlowView Folder FolderBurnable FolderSmart FollowLinkFreestanding FontPanel GoLeft
GoRight Home IChatTheater IconView Info InvalidDataFreestanding LeftFacingTriangle ListView
LockLocked LockUnlocked MenuMixedState MenuOnState MobileMe MultipleDocuments Network Path
PreferencesGeneral QuickLook RefreshFreestanding Refresh Remove RevealFreestanding
RightFacingTriangle Share Slideshow SmartBadge StatusAvailable StatusNone StatusPartiallyAvailable
StatusUnavailable StopProgressFreestanding StopProgress TrashEmpty TrashFull User UserAccounts
UserGroup UserGuest`)

func nativeIcon(v any) *muda.NativeIconValue {
	name, ok := v.(string)
	if !ok {
		return nil
	}
	out := muda.NativeIconFromName(name)
	if kind := slices.Index(nativeIcons, name); kind >= 0 {
		out = muda.NativeIconFromKind(muda.NativeIcon(kind))
	}
	return &out
}

func closeIcon(icon *muda.Icon) {
	if icon != nil {
		icon.Close()
	}
}

const testOS = muda.TargetOSMacOS

var predefinedByName = map[string]func(muda.PlatformBackend, muda.TargetOS, int, *string) *muda.PredefinedMenuItem{
	"Copy":               muda.NewCopy,
	"Cut":                muda.NewCut,
	"Paste":              muda.NewPaste,
	"PasteAndMatchStyle": muda.NewPasteAndMatchStyle,
	"Delete":             muda.NewDelete,
	"SelectAll":          muda.NewSelectAll,
	"Undo":               muda.NewUndo,
	"Redo":               muda.NewRedo,
	"Minimize":           muda.NewMinimize,
	"Maximize":           muda.NewMaximize,
	"ActualSize":         muda.NewActualSize,
	"ZoomIn":             muda.NewZoomIn,
	"ZoomOut":            muda.NewZoomOut,
	"Fullscreen":         muda.NewFullscreen,
	"Hide":               muda.NewHide,
	"HideOthers":         muda.NewHideOthers,
	"ShowAll":            muda.NewShowAll,
	"CloseWindow":        muda.NewCloseWindow,
	"Quit":               muda.NewQuit,
	"Services":           muda.NewServices,
	"BringAllToFront":    muda.NewBringAllToFront,
	"StartSpeaking":      muda.NewStartSpeaking,
	"StopSpeaking":       muda.NewStopSpeaking,
	"StartDictation":     muda.NewStartDictation,
	"EmojiAndSymbols":    muda.NewEmojiAndSymbols,
}

func (w *world) predefined(s step) *muda.PredefinedMenuItem {
	var text *string
	if v, ok := s.at(3).(string); ok {
		text = &v
	}
	switch name := s.str(2); name {
	case "Separator":
		return muda.NewSeparator(w.make, testOS, 0)
	case "SectionHeader":
		header := "Header"
		if text != nil {
			header = *text
		}
		return muda.NewSectionHeader(w.make, testOS, 0, header)
	case "About":
		options, _ := s.at(4).(map[string]any)
		if options["about"] != true {
			return muda.NewAbout(w.make, testOS, 0, text, nil)
		}
		icon := w.icon([]any{2.0, 2.0})
		defer icon.Close()
		return muda.NewAbout(w.make, testOS, 0, text, &muda.AboutMetadata{Name: ptr("Name"), Version: ptr("1.2"),
			ShortVersion: ptr("3"), Copyright: ptr("(c)"), Credits: ptr("Thanks"), Icon: icon})
	default:
		return predefinedByName[name](w.make, testOS, 0, text)
	}
}

func ptr[T any](v T) *T { return &v }

func errorText(err error) any {
	if err == nil {
		return nil
	}
	return err.Error()
}

type container interface {
	muda.ContextMenu
	Append(muda.IsMenuItem) error
	Insert(muda.IsMenuItem, int) error
	Remove(muda.IsMenuItem) error
	RemoveAt(int) (muda.MenuItemKind, error)
}

func (w *world) menu(name string) container {
	if m, ok := w.menus[name]; ok {
		return m
	}
	return w.submenu(name)
}

func (w *world) submenu(name string) *muda.Submenu {
	return w.items[name].(muda.MenuItemKindSubmenu).Item
}

func (w *world) item(name string) muda.IsMenuItem {
	switch k := w.items[name].(type) {
	case muda.MenuItemKindNormal:
		return k.Item
	case muda.MenuItemKindSubmenu:
		return k.Item
	case muda.MenuItemKindPredefined:
		return k.Item
	case muda.MenuItemKindCheck:
		return k.Item
	case muda.MenuItemKindIcon:
		return k.Item
	}
	panic("no item " + name)
}

func (w *world) native(root string, path any) (item id) {
	menu := native(w.menu(root))
	for _, index := range path.([]any) {
		if item != 0 {
			menu = w.b.kit.send(item, "submenu")
		}
		item = w.b.kit.send(menu, "itemAtIndex:", int(index.(float64)))
	}
	return item
}

func (w *world) click(item id) any {
	action := w.probe.selName(item)
	if w.probe.className(item) != classMenuItem || action == "-" {
		return "not a MudaMenuItem"
	}
	if action != string(selCustomAction) && action != string(selCustomShowAboutPanel) {
		return "not a click for muda"
	}
	if fake, ok := w.b.kit.(*fakeAppKit); ok {
		fake.click(item)
	} else {
		w.b.kit.send(item, sel(action), item)
	}
	return nil
}

func (w *world) step(s step) (out any) {
	name := s.str(1)
	physical := func(i int) *muda.Accelerator { a, _ := accelerator(s.at(i)); return a }
	switch s.str(0) {
	case "submenu":
		w.items[name] = muda.MenuItemKindSubmenu{Item: made(muda.NewSubmenuWithID(w.make, muda.NewMenuId(name), s.str(2), s.bool(3)))}
	case "menu":
		w.menus[name] = made(muda.NewMenuWithID(w.make, muda.NewMenuId(name)))
	case "item":
		item := muda.NewMenuItemWithID(w.make, muda.NewMenuId(name), s.str(2), s.bool(3), physical(4))
		if _, key := accelerator(s.at(4)); key != nil {
			_ = item.SetKeyAccelerator(key)
		}
		w.items[name] = muda.MenuItemKindNormal{Item: item}
	case "check":
		w.items[name] = muda.MenuItemKindCheck{Item: muda.NewCheckMenuItemWithID(w.make, muda.NewMenuId(name), s.str(2), s.bool(3), s.bool(5), physical(4))}
	case "icon":
		var item *muda.IconMenuItem
		if native := nativeIcon(s.at(5)); native != nil {
			item = muda.NewIconMenuItemWithIDAndNativeIcon(w.make, muda.NewMenuId(name), s.str(2), s.bool(3), native, physical(4))
		} else {
			icon := w.icon(s.at(5))
			item = muda.NewIconMenuItemWithID(w.make, muda.NewMenuId(name), s.str(2), s.bool(3), icon, physical(4))
			closeIcon(icon)
		}
		w.items[name] = muda.MenuItemKindIcon{Item: item}
	case "predefined":
		w.items[name] = muda.MenuItemKindPredefined{Item: w.predefined(s)}
	case "insert":
		before, err := maps.Clone(w.b.owners), error(nil)
		if position, ok := s.at(3).(float64); ok {
			err = w.menu(name).Insert(w.item(s.str(2)), int(position))
		} else {
			err = w.menu(name).Append(w.item(s.str(2)))
		}
		if err != nil && strings.Contains(err.Error(), "Couldn't recognize") {
			w.checkOrphans(w.items[s.str(2)], before)
		}
		return errorText(err)
	case "remove":
		return errorText(w.menu(name).Remove(w.item(s.str(2))))
	case "remove_at":
		removed, err := w.menu(name).RemoveAt(int(s[2].(float64)))
		must(w.t, err)
		if removed != nil {
			removed.Close()
		}
		return removed != nil
	case "text":
		must(w.t, w.item(name).(interface{ SetText(string) error }).SetText(s.str(2)))
	case "styled":
		var parts []muda.StyledTextPart
		for _, p := range s[2].([]any) {
			part := p.([]any)
			parts = append(parts, muda.StyledTextPart{Text: part[0].(string), Style: muda.TextStyle(int(part[1].(float64)))})
		}
		switch item := w.item(name).(type) {
		case *muda.PredefinedMenuItem:
		case interface {
			SetStyledText([]muda.StyledTextPart) error
		}:
			must(w.t, item.SetStyledText(parts))
		default:
			panic("SetStyledText")
		}
	case "enable":
		switch item := w.item(name).(type) {
		case *muda.PredefinedMenuItem:
		case interface{ SetEnabled(bool) error }:
			must(w.t, item.SetEnabled(s.bool(2)))
		}
	case "accelerator":
		code, key := accelerator(s.at(2))
		switch item := w.item(name).(type) {
		case *muda.MenuItem:
			if key != nil {
				return errorText(item.SetKeyAccelerator(key))
			}
			return errorText(item.SetAccelerator(code))
		case *muda.CheckMenuItem:
			return errorText(item.SetAccelerator(code))
		case *muda.IconMenuItem:
			return errorText(item.SetAccelerator(code))
		}
	case "checked":
		must(w.t, w.item(name).(*muda.CheckMenuItem).SetChecked(s.bool(2)))
	case "set_icon":
		icon, native := w.icon(s.at(2)), nativeIcon(s.at(2))
		defer closeIcon(icon)
		switch item := w.item(name).(type) {
		case *muda.IconMenuItem:
			if native != nil {
				must(w.t, item.SetNativeIcon(native))
			} else {
				must(w.t, item.SetIcon(icon))
			}
		case *muda.Submenu:
			if native != nil {
				must(w.t, item.SetNativeIcon(native))
			} else {
				must(w.t, item.SetIcon(icon))
			}
		}
	case "click":
		return w.click(w.native(name, s[2]))
	case "hold":
		item := w.native(s.str(2), s[3])
		w.b.kit.retain(item)
		w.held[name] = item
	case "click_held":
		return w.click(w.held[name])
	case "release":
		w.b.kit.release(w.held[name])
		delete(w.held, name)
	case "close":
		if item, ok := w.items[name]; ok {
			item.Close()
			delete(w.items, name)
		} else {
			w.menus[name].Close()
			delete(w.menus, name)
		}
	case "init_for_nsapp":
		must(w.t, InitForNSApp(w.menus[name]))
	case "remove_for_nsapp":
		must(w.t, RemoveForNSApp(w.menus[name]))
	case "windows_menu":
		must(w.t, SetAsWindowsMenuForNSApp(w.submenu(name)))
	case "help_menu":
		must(w.t, SetAsHelpMenuForNSApp(w.submenu(name)))
	case "popup":
		return w.probe.popup(w, name, s.at(2))
	case "about_panel":
		shown := w.probe.aboutPanel()
		for _, text := range s[1:] {
			if !strings.Contains(fmt.Sprint(shown...), text.(string)) {
				w.t.Errorf("the About panel does not show %q: %q", text, shown)
			}
		}
		return shown
	default:
		panic(s.str(0))
	}
	return nil
}

// orphansOf is how many instances with an owner are made if kind is attached, and whether it can be. If
// not, they stay behind. forever leaves out those in a submenu that was complete: they go with it.
func orphansOf(kind muda.MenuItemKind) (now, forever int, ok bool) {
	args := kind.PlatformAttachArgs()
	defer args.Close()
	if args.Accelerator != nil {
		if _, err := keyEquivalent(args.Accelerator); err != nil {
			return 0, 0, false
		}
	}
	if _, submenu := muda.AsSubmenu(kind); submenu {
		ok = true
		for _, child := range kind.Items() {
			if ok {
				var n, m int
				n, m, ok = orphansOf(child)
				now, forever = now+n, forever+m
			}
			child.Close()
		}
		if ok {
			forever = 0
		}
		return now, forever, ok
	}
	if predefined, is := kind.(muda.MenuItemKindPredefined); is {
		itemType := predefined.Item.ItemType()
		defer itemType.Close()
		if itemType.Kind != muda.PredefinedAbout {
			return 0, 0, true
		}
	}
	return 1, 1, true
}

// checkOrphans is called when kind could not be created. before are the owners before that.
func (w *world) checkOrphans(kind muda.MenuItemKind, before map[id]muda.PlatformItemRef) {
	now, forever, ok := orphansOf(kind)
	equal(w.t, "can be created", ok, false)
	w.forever += forever
	n := 0
	for item := range w.b.owners {
		if _, known := before[item]; !known {
			w.orphans[item] = true
			n++
		}
	}
	equal(w.t, "instances left behind", n, now)
}

// brief leaves out what most items have.
var brief = strings.NewReplacer(` key=""`, "", " target=-", "", " state=0", "", " separator=false", "", " image=-", "", " styled=-", "")

type line struct {
	text string
	o    id
}

func (w *world) read(root string, menu id, depth int, lines *[]line) {
	kit := w.b.kit
	str := func(o id) string {
		s, ok := kit.goString(o)
		if !ok {
			return "null"
		}
		return jsonString(s)
	}
	or := func(o id, name func(id) string) string {
		if o == 0 {
			return "-"
		}
		return name(o)
	}
	indent := strings.Repeat(" ", depth)
	w.probe.see(menu)
	if _, known := w.places[menu]; !known {
		w.places[menu] = fmt.Sprintf("%s:%d", root, len(*lines))
	}
	*lines = append(*lines, line{fmt.Sprintf("%smenu %s auto=%t delegate=%s", indent, str(kit.send(menu, "title")),
		kit.sendBool(menu, "autoenablesItems"), or(kit.send(menu, "delegate"), w.probe.className)), menu})
	for i := range kit.sendInt(menu, "numberOfItems") {
		item := kit.send(menu, "itemAtIndex:", i)
		w.probe.see(item)
		target := "-"
		if t := kit.send(item, "target"); t == item {
			target = "self"
		} else if t != 0 {
			target = "other"
		}
		image := or(kit.send(item, "image"), func(o id) string {
			size := kit.sendSize(o, "size")
			return fmt.Sprintf("%vx%v:%s", size.width, size.height, w.probe.imageName(o))
		})
		*lines = append(*lines, line{brief.Replace(fmt.Sprintf("%s %s %s key=%s mask=%d action=%s target=%s enabled=%t state=%d separator=%t image=%s styled=%s",
			indent, w.probe.className(item), str(kit.send(item, "title")), str(kit.send(item, "keyEquivalent")),
			kit.sendInt(item, "keyEquivalentModifierMask"), w.probe.selName(item), target, kit.sendBool(item, "isEnabled"),
			kit.sendInt(item, "state"), kit.sendBool(item, "isSeparatorItem"), image,
			or(kit.send(item, "attributedTitle"), w.probe.styled))), item})
		if submenu := kit.send(item, "submenu"); submenu != 0 {
			w.read(root, submenu, depth+2, lines)
		}
	}
}

func (w *world) state() []any {
	var out []any
	w.places = map[id]string{}
	names := slices.Sorted(maps.Keys(w.menus))
	for _, name := range slices.Sorted(maps.Keys(w.items)) {
		if _, ok := muda.AsSubmenu(w.items[name]); ok {
			names = append(names, name)
		}
	}
	for _, name := range names {
		var lines []line
		w.b.kit.pool(func() { w.read(name, native(w.menu(name)), 0, &lines) })
		out = append(out, "["+name+"]")
		w.b.kit.pool(func() {
			for _, l := range lines {
				out = append(out, fmt.Sprintf("%s refs=%d", l.text, w.b.kit.sendInt(l.o, "retainCount")))
			}
		})
	}
	for _, name := range slices.Sorted(maps.Keys(w.items)) {
		enabled, checked := "true", "null"
		item := w.item(name)
		if _, ok := item.(*muda.PredefinedMenuItem); !ok {
			enabled = fmt.Sprint(item.(interface{ IsEnabled() bool }).IsEnabled())
		}
		text := jsonString(item.(interface{ Text() string }).Text())
		differentTitles, differentStates := w.instancesDisagree(w.items[name])
		if differentTitles {
			text = anyText
		}
		if differentStates {
			enabled = anyBool
		}
		if check, ok := item.(*muda.CheckMenuItem); ok {
			checked = fmt.Sprint(check.IsChecked())
		}
		out = append(out, fmt.Sprintf("%s: %s %s %s", name, text, enabled, checked))
	}
	if w.live {
		w.b.kit.pool(func() {
			app := w.b.sharedApplication()
			var slots []string
			for _, slot := range []sel{"mainMenu", "windowsMenu", "helpMenu", "servicesMenu"} {
				menu := w.b.kit.send(app, slot)
				if menu == 0 {
					slots = append(slots, jsonString("-"))
					continue
				}
				title, _ := w.b.kit.goString(w.b.kit.send(menu, "title"))
				place, ok := w.places[menu]
				if !ok {
					place = "nowhere"
				}
				slots = append(slots, jsonString(fmt.Sprintf("%q %d %s", title, w.b.kit.sendInt(menu, "numberOfItems"), place)))
			}
			out = append(out, "app: ["+strings.Join(slots, ",")+"]")
		})
	}
	return out
}

// These stand for what upstream takes from some instance, which one is random. The text of a menu cannot
// look like that, because jsonString escapes it.
const (
	anyText = "\x00text"
	anyBool = "\x00bool"
)

const jsonText = `"(?:[^"\\]|\\.)*"`

var anything = strings.NewReplacer(anyText, jsonText, anyBool, "(?:true|false)")

// instancesDisagree compares the instances of an item. AppKit says of the items in the menu of a disabled
// item that they are disabled too, and gives a new item with styled text another title than setTitle:
// gives the older ones.
func (w *world) instancesDisagree(kind muda.MenuItemKind) (title, enabled bool) {
	ref := kind.Platform()
	defer ref.Close()
	titles, states := map[string]bool{}, map[bool]bool{}
	w.b.kit.pool(func() {
		for _, item := range byParent(ref.Item().(*PlatformMenuItem).nsMenuItems) {
			text, _ := w.b.kit.goString(w.b.kit.send(item, "title"))
			titles[text] = true
			states[w.b.kit.sendBool(item, "isEnabled")] = true
		}
	})
	return len(titles) > 1, len(states) > 1
}

// sameState compares got with the recorded state.
func sameState(got, want string) bool {
	if !strings.Contains(got, "\x00") {
		return got == want
	}
	return regexp.MustCompile("^" + anything.Replace(regexp.QuoteMeta(got)) + "$").MatchString(want)
}

// difference is the lines after the common ones at the start.
func difference(got, want string) string {
	a, b := strings.Split(got, "\n"), strings.Split(want, "\n")
	i := 0
	for i < len(a) && i < len(b) && sameState(a[i], b[i]) {
		i++
	}
	return fmt.Sprintf("%s\nwant:\n%s", strings.Join(a[i:min(i+3, len(a))], "\n"), strings.Join(b[i:min(i+3, len(b))], "\n"))
}

// refs is left out for the fake, because AppKit holds references of its own.
var refs = regexp.MustCompile(` refs=\d+`)

// itemLine is a line of read with an image: what is before the image, the action, and the image.
var itemLine = regexp.MustCompile(`^( *\w+ ` + jsonText + `(?: key=` + jsonText + `)? mask=\d+ action=(\S+)(?: target=\w+)? enabled=\w+` +
	`(?: state=-?\d+)?(?: separator=true)?) image=[^:]+:(?:null|` + jsonText + `)`)

// withoutSystemImage leaves out the image that newer versions of macOS give an item by themselves, for
// actions they know. muda never sets one on those items.
func withoutSystemImage(line string) string {
	m := itemLine.FindStringSubmatch(line)
	if m == nil || m[2] == "-" || m[2] == string(selCustomAction) || m[2] == "submenuAction:" {
		return line
	}
	return m[1] + line[len(m[0]):]
}

func normalized(state []any, withRefs bool) string {
	var out []string
	for _, l := range state {
		text := withoutSystemImage(l.(string))
		if !withRefs {
			text = refs.ReplaceAllString(text, "")
		}
		out = append(out, text)
	}
	return strings.Join(out, "\n")
}

// runScript compares each step with what the crate did.
func runScript(t testing.TB, w *world, script []step, want []outcome) {
	t.Helper()
	receivedIDs()
	var last string
	for i, s := range script {
		var result any
		w.b.kit.pool(func() { result = w.step(s) })
		var state []any
		w.b.kit.pool(func() { state = w.state() })
		got := normalized(state, w.withRefs)
		wanted := last
		if full, ok := want[i].State.([]any); ok {
			wanted = normalized(full, w.withRefs)
		}
		last = wanted
		failed := false
		if !sameState(got, wanted) {
			failed = true
			t.Errorf("step %d %v, menus:\n%s", i, s, difference(got, wanted))
		}
		if fmt.Sprint(result) != fmt.Sprint(want[i].Result) {
			failed = true
			t.Errorf("step %d %v returned %v, want %v", i, s, result, want[i].Result)
		}
		if events := receivedIDs(); !slices.Equal(events, want[i].Events) {
			failed = true
			t.Errorf("step %d %v sent %q, want %q", i, s, events, want[i].Events)
		}
		if alive := w.probe.alive(); alive != want[i].Alive {
			failed = true
			t.Errorf("step %d %v: %d native objects alive, want %d", i, s, alive, want[i].Alive)
		}
		if failed {
			t.Fatalf("the script up to there: %v", script[:i+1])
		}
	}
	w.b.kit.pool(func() {
		for _, name := range slices.Sorted(maps.Keys(w.items)) {
			w.items[name].Close()
		}
		for _, name := range slices.Sorted(maps.Keys(w.menus)) {
			w.menus[name].Close()
		}
		for _, held := range w.held {
			w.b.kit.release(held)
		}
	})
	for item := range w.b.owners {
		if !w.orphans[item] {
			t.Error("an instance has an owner still")
		}
	}
	equal(t, "instances left behind at the end", len(w.b.owners), w.forever)
	if left := w.probe.alive(); left != *want[len(script)].Left {
		t.Errorf("%d native objects left at the end, want %d; script %v", left, *want[len(script)].Left, script)
	}
}

func newWorld(t testing.TB, b *Backend, p probe) *world {
	w := &world{t: t, b: b, make: b, probe: p, items: map[string]muda.MenuItemKind{}, menus: map[string]*muda.Menu{}, held: map[string]id{}, orphans: map[id]bool{}}
	if f, ok := b.kit.(*fakeAppKit); ok {
		w.make = f
	}
	return w
}

func readJSON(t testing.TB, path string, out any) {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	must(t, json.Unmarshal(data, out))
}

type fakeProbe struct {
	f    *fakeAppKit
	seen map[id]string
}

func (p *fakeProbe) see(o id) { p.seen[o] = p.f.nameOf(o) }
func (p *fakeProbe) alive() (n int) {
	for o, name := range p.seen {
		if object, ok := p.f.objects[o]; ok && object.name == name {
			n++
		}
	}
	return n
}
func (p *fakeProbe) className(o id) string {
	return p.f.get(o, "class").class
}
func (p *fakeProbe) selName(o id) string {
	if action := p.f.get(o, "action").action; action != "" {
		return string(action)
	}
	return "-"
}

func (p *fakeProbe) imageName(o id) string {
	name := p.f.nameOf(o)
	if image, ok := strings.CutSuffix(name, " image"); ok {
		return jsonString(image)
	}
	return "null"
}

func (p *fakeProbe) styled(o id) string {
	object := p.f.get(o, "styled")
	out := jsonString(object.text)
	for _, r := range object.secondary {
		out += fmt.Sprintf("/%d+%d:true", r.location, r.length)
	}
	return out
}
func (p *fakeProbe) popup(*world, string, any) any { panic("not here") }
func (p *fakeProbe) aboutPanel() []any             { panic("not here") }

// TestScriptsMatchUpstream runs recorded scripts on the fake.
func TestScriptsMatchUpstream(t *testing.T) {
	var scripts [][]step
	var want [][]outcome
	readJSON(t, "testdata/scripts.json", &scripts)
	readJSON(t, "testdata/upstream_scripts.json", &want)
	equal(t, "scripts", len(scripts), len(want))
	for i, script := range scripts {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			runOnFake(t, script, want[i])
		})
	}
}

func runOnFake(t *testing.T, script []step, want []outcome) {
	f := newFake(t)
	w := newWorld(t, f.b, &fakeProbe{f: f, seen: map[id]string{}})
	runScript(t, w, script, want)
	// Nothing is left but the instances that nobody can find, and what they own.
	expected := map[id]bool{}
	for orphan := range f.b.owners {
		o := f.get(orphan, "orphan")
		for _, owned := range []id{orphan, o.image, o.attributed} {
			if owned != 0 && f.objects[owned].refs >= 0 {
				expected[owned] = true
			}
		}
	}
	for left, o := range f.objects {
		if o.refs >= 0 && !expected[left] {
			t.Errorf("%s is left over", o.name)
		}
	}
	f.leaks = len(expected)
}

// randomScript makes a script without anything that panics upstream.
func randomScript(r *rand.Rand, steps int, live bool) (out []step) {
	texts := []string{"Open", "&File", "A && B", "&&&x", "", "Größe 🎉", "tab\tx", "Quit&"}
	keys := []any{nil, nil, []any{0, "code", "KeyA"}, []any{8 + 512, "code", "KeyR"}, []any{64, "code", "Numpad5"},
		[]any{1, "named", "F5"}, []any{64, "character", "+"}, []any{8192, "character", "A"}, []any{8, "code", "F12"},
		[]any{8, "code", "AltLeft"}, []any{8, "character", "ab"}}
	codes := func() any {
		for {
			if k := keys[r.IntN(len(keys))]; k == nil || k.([]any)[1] == "code" {
				return k
			}
		}
	}
	icons := []any{nil, []any{1, 1}, []any{36, 18}, []any{4, 16}, "Add", "Folder", "User", "NSCaution", "no such icon"}
	kinds := slices.Sorted(maps.Keys(predefinedByName))
	pick := func(list []string) string { return list[r.IntN(len(list))] }
	text := func() string { return texts[r.IntN(len(texts))] }

	type node struct {
		kind     string
		children []string
	}
	nodes := map[string]*node{}
	names := func(kinds ...string) (out []string) {
		for _, n := range slices.Sorted(maps.Keys(nodes)) {
			if len(kinds) == 0 || slices.Contains(kinds, nodes[n].kind) {
				out = append(out, n)
			}
		}
		return out
	}
	add := func(s ...any) { out = append(out, s) }
	number := 0
	create := func(kind string) {
		number++
		name := fmt.Sprintf("%s%02d", kind[:1], number)
		nodes[name] = &node{kind: kind}
		switch kind {
		case "submenu":
			add(kind, name, text(), r.IntN(4) > 0)
		case "menu":
			name2 := "z" + name
			nodes[name2] = nodes[name]
			delete(nodes, name)
			add(kind, name2)
		case "item":
			add(kind, name, text(), r.IntN(4) > 0, keys[r.IntN(len(keys))])
		case "check":
			add(kind, name, text(), r.IntN(4) > 0, codes(), r.IntN(2) == 0)
		case "icon":
			add(kind, name, text(), r.IntN(4) > 0, codes(), icons[r.IntN(len(icons))])
		case "predefined":
			which := []string{"Separator", "SectionHeader", "About", pick(kinds), pick(kinds)}[r.IntN(5)]
			if which == "Services" && !live {
				which = "Copy"
			}
			var label any
			// The default text of these has the name of the application in it.
			if r.IntN(2) == 0 || which == "About" || which == "Hide" || which == "Quit" {
				label = text()
			}
			add(kind, name, which, label)
		}
	}
	containers := []string{"submenu"}
	create("submenu")
	create("submenu")
	if live {
		containers = append(containers, "menu")
		create("menu")
	}
	for len(out) < steps {
		menus := names(containers...)
		all := names("submenu", "item", "check", "icon", "predefined")
		switch op := r.IntN(20); {
		case op < 4:
			create([]string{"submenu", "item", "check", "icon", "predefined"}[r.IntN(5)])
		case op < 10 && len(menus) > 0 && len(all) > 0:
			// Only results say whether it worked, so positions are kept low.
			parent, child := pick(menus), pick(all)
			if r.IntN(3) == 0 {
				add("insert", parent, child, 0)
			} else {
				add("insert", parent, child)
			}
		case op == 10 && len(menus) > 0 && len(all) > 0:
			add("remove", pick(menus), pick(all))
		case op == 11 && len(menus) > 0:
			add("remove_at", pick(menus), r.IntN(3))
		case op == 12 && len(all) > 0:
			add("text", pick(all), text())
		case op == 13 && len(all) > 0:
			add("styled", pick(all), []any{[]any{text(), 0}, []any{text(), 1}, []any{text(), r.IntN(2)}})
		case op == 14 && len(all) > 0:
			add("enable", pick(all), r.IntN(2) == 0)
		case op == 15 && len(all) > 0:
			if n := pick(all); nodes[n].kind == "item" {
				add("accelerator", n, keys[r.IntN(len(keys))])
			} else {
				add("accelerator", n, codes())
			}
		case op == 16:
			if checks := names("check"); len(checks) > 0 {
				add("checked", pick(checks), r.IntN(2) == 0)
			}
		case op == 17 && len(all) > 0:
			add("set_icon", pick(all), icons[r.IntN(len(icons))])
		case op == 18 && len(all) > 2:
			n := pick(append(all, names("menu")...))
			add("close", n)
			delete(nodes, n)
		case op == 19 && live:
			switch r.IntN(4) {
			case 0:
				if bars := names("menu"); len(bars) > 0 {
					add("init_for_nsapp", pick(bars))
				}
			case 1:
				if bars := names("menu"); len(bars) > 0 && r.IntN(3) == 0 {
					add("remove_for_nsapp", pick(bars))
				}
			case 2:
				if subs := names("submenu"); len(subs) > 0 {
					add("windows_menu", pick(subs))
				}
			case 3:
				if subs := names("submenu"); len(subs) > 0 {
					add("help_menu", pick(subs))
				}
			}
		}
	}
	return out
}

// TestStatesDiffer: what the comparison must not overlook.
func TestStatesDiffer(t *testing.T) {
	for _, c := range []struct {
		got, want string
		same      bool
	}{
		{`x: "(anything)" true null`, `x: "other" true null`, false},
		{`x: ` + anyText + ` true null`, `x: "a \" b" true null`, true},
		{`x: ` + anyText + ` true null`, `x: "a" false null`, false},
		{`x: ` + anyText + ` true null`, `x: "a" true null true null`, false},
		{`x: "a" ` + anyBool + ` null`, `x: "a" false null`, true},
		{`x: "a" ` + anyBool + ` null`, `x: "b" false null`, false},
		{` MudaMenuItem "a" mask=0 action=customAction: target=self enabled=true image=18x18:null`, ` MudaMenuItem "a" mask=0 action=customAction: target=self enabled=true`, false},
		{` NSMenuItem "a" mask=0 action=submenuAction: target=other enabled=true image=18x18:"NSCaution"`, ` NSMenuItem "a" mask=0 action=submenuAction: target=other enabled=true image=18x18:"NSUser"`, false},
		{` MudaMenuItem "a" mask=0 action=copy: enabled=true image=18x18:"a b"`, ` MudaMenuItem "a" mask=0 action=copy: enabled=true`, true},
		{` MudaMenuItem "a" mask=0 action=copy: enabled=true image=18x18:null styled="a"`, ` MudaMenuItem "a" mask=0 action=copy: enabled=true styled="b"`, false},
		{` MudaMenuItem " action=copy: enabled=true image=1" mask=0 action=copy: enabled=true`, ` MudaMenuItem " action=copy: enabled=true image=2" mask=0 action=copy: enabled=true`, false},
	} {
		if sameState(normalized([]any{c.got}, true), normalized([]any{c.want}, true)) != c.same {
			t.Errorf("%q and %q", c.got, c.want)
		}
	}
}
