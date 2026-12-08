//go:build darwin

package menu

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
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
		old := b.states[m]
		b.mu.Unlock()

		state, err := b.buildMenuOnMain(m)
		if err != nil {
			buildErr = err
			return
		}

		b.mu.Lock()
		b.states[m] = state
		b.byNS[uintptr(state.nsMenu)] = state
		if old != nil && old.nsMenu != 0 && old.nsMenu != state.nsMenu {
			delete(b.byNS, uintptr(old.nsMenu))
		}
		b.mu.Unlock()

		if old != nil {
			b.releaseStateOnMain(old)
		}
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

func (b *darwinBackend) Popup(m *Menu, _ string, pos *PopupPosition) error {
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
		var pt objc.NSPoint
		if pos != nil {
			pt = objc.NSMakePoint(pos.X, pos.Y)
		} else {
			nsEventCls := pureobjc.ID(objc.Class("NSEvent"))
			if nsEventCls != 0 {
				pt = objc.SendPoint(nsEventCls, objc.Sel("mouseLocation"))
			}
		}
		nsMenu.Send(objc.Sel("popUpMenuPositioningItem:atLocation:inView:"), pureobjc.ID(0), pt, pureobjc.ID(0))
	})
	return nil
}

func (b *darwinBackend) UpdateItem(item Item) error {
	if item == nil {
		return nil
	}
	owner := item.ownerMenu()
	if owner == nil {
		return nil
	}
	b.mu.RLock()
	state := b.states[owner]
	b.mu.RUnlock()
	if state == nil {
		return nil
	}
	nsItem := state.objByRID[item.RID()]
	if nsItem == 0 {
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

	objc.DispatchMainSync(func() {
		nsItem.Send(objc.Sel("setTitle:"), objc.NSString(text))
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

func (b *darwinBackend) buildMenuOnMain(m *Menu) (*darwinMenuState, error) {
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

	populateNSMenu(nsMenu, m.Items(), target, state)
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
	default:
		return ""
	}
}
