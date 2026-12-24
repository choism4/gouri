//go:build darwin && !ios && !gouri_port

package menu

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsEventModifierFlagShift   = uintptr(1 << 17)
	nsEventModifierFlagControl = uintptr(1 << 18)
	nsEventModifierFlagOption  = uintptr(1 << 19)
	nsEventModifierFlagCommand = uintptr(1 << 20)

	nsControlStateValueOff = int(0)
	nsControlStateValueOn  = int(1)
)

var (
	pluginMenuTargetOnce sync.Once
	pluginMenuTargetCls  pureobjc.Class
	pluginMenuTargetErr  error

	darwinMenuMu      sync.RWMutex
	darwinTargetMenus = make(map[pureobjc.ID]*darwinMenuState)
)

type darwinMenuState struct {
	menu      *Menu
	nsMenu    pureobjc.ID
	target    pureobjc.ID
	itemByObj map[pureobjc.ID]Item
	objByRID  map[uint64]pureobjc.ID
	// nsAppRoles maps an NSApplication submenu role to the submenu RID that holds it.
	// Rebuilds recreate submenu NSMenus, so the role is re-applied after each one.
	nsAppRoles map[NSAppMenuRole]uint64
}

type darwinBackend struct {
	mu     sync.RWMutex
	states map[*Menu]*darwinMenuState
	byNS   map[uintptr]*darwinMenuState
}

var (
	sharedDarwinBackendOnce sync.Once
	sharedDarwinBackend     *darwinBackend
)

func defaultBackend() Backend {
	sharedDarwinBackendOnce.Do(func() {
		sharedDarwinBackend = &darwinBackend{
			states: make(map[*Menu]*darwinMenuState),
			byNS:   make(map[uintptr]*darwinMenuState),
		}
	})
	return sharedDarwinBackend
}

func (b *darwinBackend) SyncMenu(m *Menu) (uintptr, error) {
	if m == nil {
		return 0, fmt.Errorf("menu must not be nil")
	}
	if err := objc.LoadFrameworks(); err != nil {
		return 0, err
	}

	var handle uintptr
	var buildErr error
	objc.DispatchMainSync(func() {
		b.mu.Lock()
		state := b.states[m]
		b.mu.Unlock()

		if state == nil {
			created, err := b.newMenuStateOnMain(m)
			if err != nil {
				buildErr = err
				return
			}
			state = created
			b.mu.Lock()
			b.states[m] = state
			b.byNS[uintptr(state.nsMenu)] = state
			b.mu.Unlock()
		} else {
			// Rebuild in place. The NSMenu and its target must stay the same objects:
			// NSStatusItem, NSApp.mainMenu and open popups keep referencing this NSMenu,
			// and NSMenuItem.target is a weak (unretained) reference, so replacing them
			// would leave live menus pointing at a released target.
			state.nsMenu.Send(objc.Sel("removeAllItems"))
			state.itemByObj = make(map[pureobjc.ID]Item)
			state.objByRID = make(map[uint64]pureobjc.ID)
		}

		populateNSMenu(state.nsMenu, m.Items(), state.target, state)
		applyNSAppRolesOnMain(state)
		handle = uintptr(state.nsMenu)
	})
	if buildErr != nil {
		return 0, buildErr
	}
	return handle, nil
}

func (b *darwinBackend) SetAsAppMenu(m *Menu) error {
	if err := objc.LoadFrameworks(); err != nil {
		return err
	}
	handle, err := b.SyncMenu(m)
	if err != nil {
		return err
	}
	objc.DispatchMainSync(func() {
		nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
		if nsApp != 0 && handle != 0 {
			nsApp.Send(objc.Sel("setMainMenu:"), pureobjc.ID(handle))
		}
	})
	return nil
}

func (b *darwinBackend) SetAsWindowMenu(m *Menu, _ string) error {
	// macOS uses a single global application menu bar.
	return b.SetAsAppMenu(m)
}

func (b *darwinBackend) Popup(m *Menu, windowLabel string, pos *PopupPosition) error {
	if err := objc.LoadFrameworks(); err != nil {
		return err
	}
	handle, err := b.SyncMenu(m)
	if err != nil {
		return err
	}
	objc.DispatchMainSync(func() {
		nsMenu := pureobjc.ID(handle)
		if nsMenu == 0 {
			return
		}
		popUpDarwinMenuOnMain(nsMenu, windowLabel, pos)
	})
	return nil
}

// popUpDarwinMenuOnMain shows nsMenu as a context menu. Like muda, an explicit position
// is relative to the top-left corner of the window content area (logical points), so it
// is converted into the content view's bottom-left coordinate space. Without a position
// the menu opens at the cursor in screen coordinates.
func popUpDarwinMenuOnMain(nsMenu pureobjc.ID, windowLabel string, pos *PopupPosition) {
	if pos != nil {
		if view := darwinPopupAnchorViewOnMain(windowLabel); view != 0 {
			bounds := objc.SendRect(view, objc.Sel("bounds"))
			x, y := pos.X, pos.Y
			if pos.Physical {
				if win := view.Send(objc.Sel("window")); win != 0 {
					if scale := objc.SendFloat64(win, objc.Sel("backingScaleFactor")); scale > 0 {
						x, y = x/scale, y/scale
					}
				}
			}
			if !objc.SendBool(view, objc.Sel("isFlipped")) {
				y = bounds.Size.Height - y
			}
			nsMenu.Send(objc.Sel("popUpMenuPositioningItem:atLocation:inView:"), pureobjc.ID(0), objc.NSMakePoint(x, y), view)
			return
		}
	}
	var pt objc.NSPoint
	if nsEventCls := pureobjc.ID(objc.Class("NSEvent")); nsEventCls != 0 {
		pt = objc.SendPoint(nsEventCls, objc.Sel("mouseLocation"))
	}
	nsMenu.Send(objc.Sel("popUpMenuPositioningItem:atLocation:inView:"), pureobjc.ID(0), pt, pureobjc.ID(0))
}

// darwinPopupAnchorViewOnMain returns the content view of the window the popup is for,
// as muda does: the window labelled windowLabel (the runtime sets the label as the
// NSWindow identifier), else the key or main window, which is normally the window whose
// web view invoked the popup.
func darwinPopupAnchorViewOnMain(windowLabel string) pureobjc.ID {
	nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
	if nsApp == 0 {
		return 0
	}
	var win pureobjc.ID
	if windowLabel != "" {
		win = darwinWindowWithIdentifierOnMain(nsApp, windowLabel)
	}
	if win == 0 {
		win = nsApp.Send(objc.Sel("keyWindow"))
	}
	if win == 0 {
		win = nsApp.Send(objc.Sel("mainWindow"))
	}
	if win == 0 {
		return 0
	}
	return win.Send(objc.Sel("contentView"))
}

// darwinWindowWithIdentifierOnMain returns the app window whose identifier is label.
func darwinWindowWithIdentifierOnMain(nsApp pureobjc.ID, label string) pureobjc.ID {
	windows := nsApp.Send(objc.Sel("windows"))
	if windows == 0 {
		return 0
	}
	n := objc.SendUintptr(windows, objc.Sel("count"))
	for i := uintptr(0); i < n; i++ {
		win := windows.Send(objc.Sel("objectAtIndex:"), i)
		if id := win.Send(objc.Sel("identifier")); id != 0 && objc.GoString(id) == label {
			return win
		}
	}
	return 0
}

func (b *darwinBackend) UpdateItem(item Item) error {
	if item == nil {
		return nil
	}
	owner := item.ownerMenu()
	if owner == nil {
		return nil
	}

	text := item.Text()
	enabled := item.IsEnabled()
	isCheck := false
	checked := false
	if chk, ok := item.(*CheckMenuItem); ok {
		isCheck = true
		checked = chk.IsChecked()
	}
	rid := item.RID()

	// The state maps are rebuilt by SyncMenu on the main thread, so they are only
	// read there as well.
	objc.DispatchMainSync(func() {
		b.mu.RLock()
		state := b.states[owner]
		b.mu.RUnlock()
		if state == nil {
			return
		}
		nsItem := state.objByRID[rid]
		if nsItem == 0 {
			return
		}
		nsItem.Send(objc.Sel("setTitle:"), objc.NSString(text))
		if sub := nsItem.Send(objc.Sel("submenu")); sub != 0 {
			sub.Send(objc.Sel("setTitle:"), objc.NSString(text))
		}
		nsItem.Send(objc.Sel("setEnabled:"), enabled)
		if isCheck {
			st := nsControlStateValueOff
			if checked {
				st = nsControlStateValueOn
			}
			nsItem.Send(objc.Sel("setState:"), st)
		}
	})
	return nil
}

func (b *darwinBackend) SetSubmenuNSAppRole(owner *Menu, sub *Submenu, role NSAppMenuRole) error {
	if owner == nil || sub == nil {
		return fmt.Errorf("submenu and owner menu must not be nil")
	}
	if role != NSAppWindowsMenu && role != NSAppHelpMenu {
		return fmt.Errorf("unknown NSApplication menu role %q", role)
	}
	if _, err := b.SyncMenu(owner); err != nil {
		return err
	}
	var setErr error
	objc.DispatchMainSync(func() {
		b.mu.RLock()
		state := b.states[owner]
		b.mu.RUnlock()
		if state == nil {
			setErr = fmt.Errorf("menu %q has no native state", owner.ID())
			return
		}
		if state.objByRID[sub.RID()] == 0 {
			setErr = fmt.Errorf("submenu %q is not part of menu %q", sub.ID(), owner.ID())
			return
		}
		if state.nsAppRoles == nil {
			state.nsAppRoles = make(map[NSAppMenuRole]uint64)
		}
		state.nsAppRoles[role] = sub.RID()
		applyNSAppRolesOnMain(state)
	})
	return setErr
}

// applyNSAppRolesOnMain points NSApp.windowsMenu / helpMenu at the current NSMenu of
// the submenus that hold those roles.
func applyNSAppRolesOnMain(state *darwinMenuState) {
	if len(state.nsAppRoles) == 0 {
		return
	}
	nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
	if nsApp == 0 {
		return
	}
	for role, rid := range state.nsAppRoles {
		item := state.objByRID[rid]
		if item == 0 {
			continue
		}
		sub := item.Send(objc.Sel("submenu"))
		if sub == 0 {
			continue
		}
		switch role {
		case NSAppWindowsMenu:
			nsApp.Send(objc.Sel("setWindowsMenu:"), sub)
		case NSAppHelpMenu:
			nsApp.Send(objc.Sel("setHelpMenu:"), sub)
		}
	}
}

func (b *darwinBackend) DestroyMenu(handle uintptr) error {
	if handle == 0 {
		return nil
	}
	b.mu.Lock()
	state := b.byNS[handle]
	if state != nil {
		delete(b.byNS, handle)
		if b.states[state.menu] == state {
			delete(b.states, state.menu)
		}
	}
	b.mu.Unlock()

	if state == nil {
		return nil
	}
	objc.DispatchMainSync(func() {
		b.releaseStateOnMain(state)
	})
	return nil
}

func (b *darwinBackend) newMenuStateOnMain(m *Menu) (*darwinMenuState, error) {
	cls, err := ensurePluginMenuTargetClass()
	if err != nil {
		return nil, err
	}
	target := pureobjc.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	if target == 0 {
		return nil, fmt.Errorf("alloc GouriPluginMenuTarget returned nil")
	}

	menuCls := pureobjc.ID(objc.Class("NSMenu"))
	itemCls := pureobjc.ID(objc.Class("NSMenuItem"))
	if menuCls == 0 || itemCls == 0 {
		objc.Release(target)
		return nil, fmt.Errorf("AppKit NSMenu/NSMenuItem classes unavailable")
	}

	nsMenu := menuCls.Send(objc.Sel("alloc")).Send(objc.Sel("initWithTitle:"), objc.NSString(m.ID()))
	if nsMenu == 0 {
		objc.Release(target)
		return nil, fmt.Errorf("alloc NSMenu returned nil")
	}

	state := &darwinMenuState{
		menu:      m,
		nsMenu:    nsMenu,
		target:    target,
		itemByObj: make(map[pureobjc.ID]Item),
		objByRID:  make(map[uint64]pureobjc.ID),
	}

	darwinMenuMu.Lock()
	darwinTargetMenus[target] = state
	darwinMenuMu.Unlock()
	return state, nil
}

func populateNSMenu(parent pureobjc.ID, items []Item, target pureobjc.ID, state *darwinMenuState) {
	menuCls := pureobjc.ID(objc.Class("NSMenu"))
	itemCls := pureobjc.ID(objc.Class("NSMenuItem"))

	allocSel := objc.Sel("alloc")
	initTitleSel := objc.Sel("initWithTitle:")
	initItemSel := objc.Sel("initWithTitle:action:keyEquivalent:")
	setModMaskSel := objc.Sel("setKeyEquivalentModifierMask:")
	setSubmenuSel := objc.Sel("setSubmenu:")
	setTargetSel := objc.Sel("setTarget:")
	setEnabledSel := objc.Sel("setEnabled:")
	setStateSel := objc.Sel("setState:")
	addItemSel := objc.Sel("addItem:")
	sepSel := objc.Sel("separatorItem")
	clickSel := objc.Sel("gouriPluginMenuItemClicked:")

	for _, it := range items {
		if it == nil {
			continue
		}
		switch v := it.(type) {
		case *PredefinedMenuItem:
			if v.Predefined() == PredefinedSeparator {
				if sep := itemCls.Send(sepSel); sep != 0 {
					parent.Send(addItemSel, sep)
				}
				continue
			}
			key, modMask := darwinKeyEquivalent(v.Accelerator())
			var actSel pureobjc.SEL
			if selName := darwinPredefinedSelector(v.Predefined()); selName != "" && v.IsEnabled() {
				actSel = objc.Sel(selName)
			}
			nsItem := itemCls.Send(allocSel).Send(
				initItemSel,
				objc.NSString(v.Text()),
				actSel,
				objc.NSString(key),
			)
			if nsItem == 0 {
				continue
			}
			if key != "" {
				nsItem.Send(setModMaskSel, modMask)
			}
			nsItem.Send(setEnabledSel, v.IsEnabled())
			if v.Predefined() == PredefinedServices {
				// Like muda: give AppKit an empty menu to fill with the system services.
				services := menuCls.Send(allocSel).Send(initTitleSel, objc.NSString(v.Text()))
				if services != 0 {
					nsItem.Send(setSubmenuSel, services)
					nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
					if nsApp != 0 {
						nsApp.Send(objc.Sel("setServicesMenu:"), services)
					}
					objc.Release(services)
				}
			}
			parent.Send(addItemSel, nsItem)
			state.objByRID[v.RID()] = nsItem
			objc.Release(nsItem)

		case *Submenu:
			topItem := itemCls.Send(allocSel).Send(
				initItemSel,
				objc.NSString(v.Text()),
				pureobjc.SEL(0),
				objc.NSString(""),
			)
			subMenu := menuCls.Send(allocSel).Send(initTitleSel, objc.NSString(v.Text()))
			if topItem == 0 || subMenu == 0 {
				objc.Release(topItem)
				objc.Release(subMenu)
				continue
			}
			populateNSMenu(subMenu, v.Items(), target, state)
			topItem.Send(setSubmenuSel, subMenu)
			topItem.Send(setEnabledSel, v.IsEnabled())
			parent.Send(addItemSel, topItem)
			state.objByRID[v.RID()] = topItem
			objc.Release(topItem)
			objc.Release(subMenu)

		case *CheckMenuItem:
			key, modMask := darwinKeyEquivalent(v.Accelerator())
			nsItem := itemCls.Send(allocSel).Send(
				initItemSel,
				objc.NSString(v.Text()),
				clickSel,
				objc.NSString(key),
			)
			if nsItem == 0 {
				continue
			}
			if key != "" {
				nsItem.Send(setModMaskSel, modMask)
			}
			nsItem.Send(setTargetSel, target)
			nsItem.Send(setEnabledSel, v.IsEnabled())
			st := nsControlStateValueOff
			if v.IsChecked() {
				st = nsControlStateValueOn
			}
			nsItem.Send(setStateSel, st)
			parent.Send(addItemSel, nsItem)
			state.itemByObj[nsItem] = v
			state.objByRID[v.RID()] = nsItem
			objc.Release(nsItem)

		case *MenuItem:
			key, modMask := darwinKeyEquivalent(v.Accelerator())
			nsItem := itemCls.Send(allocSel).Send(
				initItemSel,
				objc.NSString(v.Text()),
				clickSel,
				objc.NSString(key),
			)
			if nsItem == 0 {
				continue
			}
			if key != "" {
				nsItem.Send(setModMaskSel, modMask)
			}
			nsItem.Send(setTargetSel, target)
			nsItem.Send(setEnabledSel, v.IsEnabled())
			parent.Send(addItemSel, nsItem)
			state.itemByObj[nsItem] = v
			state.objByRID[v.RID()] = nsItem
			objc.Release(nsItem)
		}
	}
}

func (b *darwinBackend) releaseStateOnMain(state *darwinMenuState) {
	if state == nil {
		return
	}
	if state.nsMenu != 0 {
		// Detach every item from the target before it is released: an NSMenu that is
		// still installed elsewhere (status item, main menu) must not keep items whose
		// weak target points at freed memory.
		state.nsMenu.Send(objc.Sel("removeAllItems"))
	}
	state.itemByObj = make(map[pureobjc.ID]Item)
	state.objByRID = make(map[uint64]pureobjc.ID)
	if state.target != 0 {
		darwinMenuMu.Lock()
		delete(darwinTargetMenus, state.target)
		darwinMenuMu.Unlock()
		objc.Release(state.target)
		state.target = 0
	}
	if state.nsMenu != 0 {
		objc.Release(state.nsMenu)
		state.nsMenu = 0
	}
}

func ensurePluginMenuTargetClass() (pureobjc.Class, error) {
	pluginMenuTargetOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			pluginMenuTargetErr = err
			return
		}
		var protocols []*pureobjc.Protocol
		if proto := pureobjc.GetProtocol("NSMenuItemValidation"); proto != nil {
			protocols = append(protocols, proto)
		}
		cls, err := pureobjc.RegisterClass(
			"GouriPluginMenuTarget",
			pureobjc.GetClass("NSObject"),
			protocols,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("gouriPluginMenuItemClicked:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, sender pureobjc.ID) {
						objc.AutoreleasePool(func() {
							darwinMenuMu.RLock()
							state := darwinTargetMenus[self]
							darwinMenuMu.RUnlock()
							if state == nil || sender == 0 {
								return
							}
							it, ok := state.itemByObj[sender]
							if !ok || it == nil {
								return
							}
							go state.menu.DispatchClick(it.ID())
						})
					},
				},
				{
					Cmd: objc.Sel("validateMenuItem:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, item pureobjc.ID) bool {
						darwinMenuMu.RLock()
						state := darwinTargetMenus[self]
						darwinMenuMu.RUnlock()
						if state == nil || item == 0 {
							return true
						}
						if it, ok := state.itemByObj[item]; ok && it != nil {
							return it.IsEnabled()
						}
						return true
					},
				},
			},
		)
		if err != nil {
			pluginMenuTargetErr = fmt.Errorf("register GouriPluginMenuTarget: %w", err)
			return
		}
		pluginMenuTargetCls = cls
	})
	return pluginMenuTargetCls, pluginMenuTargetErr
}

func darwinKeyEquivalent(accel string) (string, uintptr) {
	parsed := ParseAccelerator(accel)
	if parsed.Key == "" {
		return "", 0
	}

	var modMask uintptr
	if parsed.Modifiers&ModCommandOrControl != 0 || parsed.Modifiers&ModSuper != 0 {
		modMask |= nsEventModifierFlagCommand
	}
	if parsed.Modifiers&ModShift != 0 {
		modMask |= nsEventModifierFlagShift
	}
	if parsed.Modifiers&ModAlt != 0 {
		modMask |= nsEventModifierFlagOption
	}
	if parsed.Modifiers&ModControl != 0 {
		modMask |= nsEventModifierFlagControl
	}

	var key string
	switch strings.ToLower(parsed.Key) {
	case "enter":
		key = "\r"
	case "escape":
		key = "\x1b"
	case "backspace":
		key = "\x08"
	case "delete":
		key = string(rune(0xF728))
	case "tab":
		key = "\t"
	case "space":
		key = " "
	case "up":
		key = string(rune(0xF700))
	case "down":
		key = string(rune(0xF701))
	case "left":
		key = string(rune(0xF702))
	case "right":
		key = string(rune(0xF703))
	case "home":
		key = string(rune(0xF729))
	case "end":
		key = string(rune(0xF72B))
	case "pageup":
		key = string(rune(0xF72C))
	case "pagedown":
		key = string(rune(0xF72D))
	default:
		lower := strings.ToLower(parsed.Key)
		if strings.HasPrefix(lower, "f") && len(lower) >= 2 && len(lower) <= 3 {
			if n, err := strconv.Atoi(lower[1:]); err == nil && n >= 1 && n <= 12 {
				key = string(rune(0xF704 + n - 1))
			}
		}
		if key == "" {
			key = strings.ToLower(parsed.Key)
		}
	}
	return key, modMask
}

func darwinPredefinedSelector(kind PredefinedKind) string {
	switch kind {
	case PredefinedAbout:
		return "orderFrontStandardAboutPanel:"
	case PredefinedHide:
		return "hide:"
	case PredefinedHideOthers:
		return "hideOtherApplications:"
	case PredefinedShowAll:
		return "unhideAllApplications:"
	case PredefinedQuit:
		return "terminate:"
	case PredefinedUndo:
		return "undo:"
	case PredefinedRedo:
		return "redo:"
	case PredefinedCut:
		return "cut:"
	case PredefinedCopy:
		return "copy:"
	case PredefinedPaste:
		return "paste:"
	case PredefinedSelectAll:
		return "selectAll:"
	case PredefinedMinimize:
		return "performMiniaturize:"
	case PredefinedMaximize:
		return "performZoom:"
	case PredefinedCloseWindow:
		return "performClose:"
	case PredefinedFullscreen:
		return "toggleFullScreen:"
	case PredefinedBringAllToFront:
		return "arrangeInFront:"
	default:
		return ""
	}
}
