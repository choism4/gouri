//go:build darwin

package darwin

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsEventModifierFlagShift   = uintptr(1 << 17)
	nsEventModifierFlagControl = uintptr(1 << 18)
	nsEventModifierFlagOption  = uintptr(1 << 19)
	nsEventModifierFlagCommand = uintptr(1 << 20)
)

var (
	menuTargetOnce sync.Once
	menuTargetCls  pureobjc.Class
	menuTargetErr  error

	menuTargetMu   sync.RWMutex
	menuTargetApps = make(map[pureobjc.ID]*App)
)

// SetMenu builds and attaches a custom macOS NSMenu bar from items.
// Passing nil or an empty slice restores core.DefaultMenu.
// Safe to call from any goroutine before or after Run().
func (a *App) SetMenu(items []core.MenuItem) error {
	cloned := cloneMenuItems(items)

	a.mu.Lock()
	a.menuItems = cloned
	applyNow := a.nsApp != 0 || a.running.Load()
	a.mu.Unlock()

	if !applyNow {
		return nil
	}

	var buildErr error
	objc.DispatchMainSync(func() {
		a.ensureNSAppOnMain()
		_, buildErr = a.installMainMenuOnMain()
	})
	return buildErr
}

// installDefaultMainMenu creates and attaches a standard macOS AppKit NSMenu
// with App, Edit, and Window submenus so standard shortcuts (Cmd+C/V/X/A/Z,
// Cmd+W, Cmd+M, Cmd+H, Cmd+Q) work natively inside WKWebView windows.
// Must be called on the main OS thread after NSApplication initialization.
func installDefaultMainMenu(appName string) pureobjc.ID {
	return installMenuItemsOnMain(nil, appName, core.DefaultMenu(appName))
}

func (a *App) installMainMenuOnMain() (pureobjc.ID, error) {
	if _, err := a.ensureMenuTargetOnMain(); err != nil {
		return 0, err
	}

	a.mu.RLock()
	items := cloneMenuItems(a.menuItems)
	a.mu.RUnlock()

	appName := a.appDisplayName()
	if len(items) == 0 {
		items = core.DefaultMenu(appName)
	}
	return installMenuItemsOnMain(a, appName, items), nil
}

func installMenuItemsOnMain(a *App, appName string, items []core.MenuItem) pureobjc.ID {
	name := strings.TrimSpace(appName)
	if name == "" {
		name = "Gouri"
	}

	nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
	if nsApp == 0 {
		return 0
	}

	menuCls := pureobjc.ID(objc.Class("NSMenu"))
	itemCls := pureobjc.ID(objc.Class("NSMenuItem"))
	if menuCls == 0 || itemCls == 0 {
		return 0
	}

	var menuTarget pureobjc.ID
	if a != nil {
		menuTarget, _ = a.ensureMenuTargetOnMain()
	}

	allocSel := objc.Sel("alloc")
	initSel := objc.Sel("init")
	initTitleSel := objc.Sel("initWithTitle:")
	initItemSel := objc.Sel("initWithTitle:action:keyEquivalent:")
	setModMaskSel := objc.Sel("setKeyEquivalentModifierMask:")
	setSubmenuSel := objc.Sel("setSubmenu:")
	setTargetSel := objc.Sel("setTarget:")
	setEnabledSel := objc.Sel("setEnabled:")
	setTitleSel := objc.Sel("setTitle:")
	addItemSel := objc.Sel("addItem:")
	sepSel := objc.Sel("separatorItem")
	clickSel := objc.Sel("gouriMenuItemClicked:")

	mainMenu := menuCls.Send(allocSel).Send(initSel)
	if mainMenu == 0 {
		return 0
	}

	itemIDs := make(map[pureobjc.ID]string)
	itemEnabled := make(map[pureobjc.ID]bool)

	var windowsMenu pureobjc.ID
	var helpMenu pureobjc.ID

	var populateMenu func(parent pureobjc.ID, children []core.MenuItem, topLevel bool)
	populateMenu = func(parent pureobjc.ID, children []core.MenuItem, topLevel bool) {
		for _, spec := range children {
			roleAction, fallbackLabel, isSep := roleToAction(spec.Role, name)
			if isSep {
				if sep := itemCls.Send(sepSel); sep != 0 {
					parent.Send(addItemSel, sep)
				}
				continue
			}

			title := spec.Label
			if title == "" {
				title = fallbackLabel
			}
			if title == "" {
				title = spec.ID
			}

			if len(spec.Submenu) > 0 {
				topItem := itemCls.Send(allocSel).Send(initSel)
				subMenu := menuCls.Send(allocSel).Send(initTitleSel, objc.NSString(title))
				if topItem == 0 || subMenu == 0 {
					objc.Release(topItem)
					objc.Release(subMenu)
					continue
				}
				if title != "" {
					topItem.Send(setTitleSel, objc.NSString(title))
				}
				populateMenu(subMenu, spec.Submenu, false)
				topItem.Send(setSubmenuSel, subMenu)
				if !spec.IsEnabled() {
					topItem.Send(setEnabledSel, false)
				}
				parent.Send(addItemSel, topItem)

				if topLevel {
					if strings.EqualFold(strings.TrimSpace(title), "Window") && windowsMenu == 0 {
						windowsMenu = objc.Retain(subMenu)
					} else if strings.EqualFold(strings.TrimSpace(title), "Help") && helpMenu == 0 {
						helpMenu = objc.Retain(subMenu)
					}
				}

				objc.Release(topItem)
				objc.Release(subMenu)
				continue
			}

			key, modMask := parseAccelerator(spec.Accelerator)
			enabled := spec.IsEnabled()

			var actSel pureobjc.SEL
			var target pureobjc.ID
			if roleAction != "" {
				if enabled {
					actSel = objc.Sel(roleAction)
				}
			} else if spec.ID != "" && menuTarget != 0 {
				actSel = clickSel
				target = menuTarget
			}

			nsItem := itemCls.Send(allocSel).Send(
				initItemSel,
				objc.NSString(title),
				actSel,
				objc.NSString(key),
			)
			if nsItem == 0 {
				continue
			}
			if key != "" {
				nsItem.Send(setModMaskSel, modMask)
			}
			if target != 0 {
				nsItem.Send(setTargetSel, target)
				itemIDs[nsItem] = spec.ID
				itemEnabled[nsItem] = enabled
			}
			if !enabled {
				nsItem.Send(setEnabledSel, false)
			}
			if spec.Checked != nil {
				state := uintptr(0)
				if *spec.Checked {
					state = 1
				}
				nsItem.Send(objc.Sel("setState:"), state)
			}

			parent.Send(addItemSel, nsItem)
			objc.Release(nsItem)
		}
	}

	populateMenu(mainMenu, items, true)

	if a != nil {
		a.menuMu.Lock()
		a.menuItemIDs = itemIDs
		a.menuItemEnabled = itemEnabled
		a.menuMu.Unlock()
	}

	nsApp.Send(objc.Sel("setMainMenu:"), mainMenu)
	if windowsMenu != 0 {
		nsApp.Send(objc.Sel("setWindowsMenu:"), windowsMenu)
		objc.Release(windowsMenu)
	}
	if helpMenu != 0 {
		nsApp.Send(objc.Sel("setHelpMenu:"), helpMenu)
		objc.Release(helpMenu)
	}
	objc.Release(mainMenu)

	return nsApp.Send(objc.Sel("mainMenu"))
}

func (a *App) ensureMenuTargetOnMain() (pureobjc.ID, error) {
	a.mu.Lock()
	if a.menuTarget != 0 {
		target := a.menuTarget
		a.mu.Unlock()
		return target, nil
	}
	a.mu.Unlock()

	cls, err := ensureMenuTargetClass()
	if err != nil {
		return 0, err
	}
	target := pureobjc.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	if target == 0 {
		return 0, fmt.Errorf("alloc GouriMenuTarget returned nil")
	}

	menuTargetMu.Lock()
	menuTargetApps[target] = a
	menuTargetMu.Unlock()

	a.mu.Lock()
	a.menuTarget = target
	a.mu.Unlock()
	return target, nil
}

func (a *App) handleMenuItemClick(sender pureobjc.ID) {
	a.menuMu.RLock()
	id, ok := a.menuItemIDs[sender]
	enabled, hasEnabled := a.menuItemEnabled[sender]
	a.menuMu.RUnlock()
	if !ok || id == "" {
		return
	}
	if hasEnabled && !enabled {
		return
	}

	a.mu.RLock()
	handler := a.menuHandler
	a.mu.RUnlock()

	if handler != nil {
		go func(menuID string) {
			defer func() {
				if r := recover(); r != nil {
					a.Logger().Error("menu_handler_panic", "id", menuID, "panic", fmt.Sprintf("%v", r))
				}
			}()
			handler(menuID)
		}(id)
	}

	go func(menuID string) {
		if err := a.Emit("menu-event", map[string]any{"id": menuID}); err != nil {
			a.Logger().Error("menu_event_emit_failed", "id", menuID, "error", err.Error())
		}
	}(id)
}

func (a *App) isMenuItemEnabled(sender pureobjc.ID) bool {
	a.menuMu.RLock()
	enabled, ok := a.menuItemEnabled[sender]
	a.menuMu.RUnlock()
	if !ok {
		return true
	}
	return enabled
}

func ensureMenuTargetClass() (pureobjc.Class, error) {
	menuTargetOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			menuTargetErr = err
			return
		}
		var protocols []*pureobjc.Protocol
		if proto := pureobjc.GetProtocol("NSMenuItemValidation"); proto != nil {
			protocols = append(protocols, proto)
		}
		cls, err := pureobjc.RegisterClass(
			"GouriMenuTarget",
			pureobjc.GetClass("NSObject"),
			protocols,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("gouriMenuItemClicked:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, sender pureobjc.ID) {
						objc.AutoreleasePool(func() {
							menuTargetMu.RLock()
							app := menuTargetApps[self]
							menuTargetMu.RUnlock()
							if app != nil && sender != 0 {
								app.handleMenuItemClick(sender)
							}
						})
					},
				},
				{
					Cmd: objc.Sel("validateMenuItem:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, item pureobjc.ID) bool {
						menuTargetMu.RLock()
						app := menuTargetApps[self]
						menuTargetMu.RUnlock()
						if app == nil || item == 0 {
							return true
						}
						return app.isMenuItemEnabled(item)
					},
				},
			},
		)
		if err != nil {
			menuTargetErr = fmt.Errorf("register GouriMenuTarget: %w", err)
			return
		}
		menuTargetCls = cls
	})
	return menuTargetCls, menuTargetErr
}

// parseAccelerator converts a cross-platform accelerator string (e.g., "CmdOrCtrl+S",
// "Shift+Cmd+Z", "Alt+Cmd+I", "F5", "Cmd++") into a macOS NSMenuItem keyEquivalent
// string and NSEventModifierFlags bitmask.
func parseAccelerator(accel string) (string, uintptr) {
	trimmed := strings.TrimSpace(accel)
	if trimmed == "" {
		return "", 0
	}

	var modTokens []string
	var keyToken string

	switch {
	case trimmed == "+":
		keyToken = "+"
	case strings.HasSuffix(trimmed, "++"):
		prefix := strings.TrimSuffix(trimmed, "++")
		if prefix != "" {
			modTokens = strings.Split(prefix, "+")
		}
		keyToken = "+"
	default:
		parts := strings.Split(trimmed, "+")
		if len(parts) > 1 {
			modTokens = parts[:len(parts)-1]
		}
		keyToken = parts[len(parts)-1]
	}

	var modMask uintptr
	for _, tok := range modTokens {
		switch strings.ToLower(strings.TrimSpace(tok)) {
		case "cmd", "command", "cmdorctrl", "commandorcontrol", "super", "meta":
			modMask |= nsEventModifierFlagCommand
		case "shift":
			modMask |= nsEventModifierFlagShift
		case "alt", "option":
			modMask |= nsEventModifierFlagOption
		case "ctrl", "control":
			modMask |= nsEventModifierFlagControl
		}
	}

	key := normalizeKeyEquivalent(keyToken)
	if key == "" {
		return "", 0
	}
	return key, modMask
}

func normalizeKeyEquivalent(token string) string {
	t := strings.TrimSpace(token)
	if t == "" {
		return ""
	}

	lower := strings.ToLower(t)
	switch lower {
	case "enter", "return":
		return "\r"
	case "escape", "esc":
		return "\x1b"
	case "backspace":
		return "\x08"
	case "delete", "del":
		return string(rune(0xF728))
	case "tab":
		return "\t"
	case "space":
		return " "
	case "up", "arrowup":
		return string(rune(0xF700))
	case "down", "arrowdown":
		return string(rune(0xF701))
	case "left", "arrowleft":
		return string(rune(0xF702))
	case "right", "arrowright":
		return string(rune(0xF703))
	case "home":
		return string(rune(0xF729))
	case "end":
		return string(rune(0xF72B))
	case "pageup":
		return string(rune(0xF72C))
	case "pagedown":
		return string(rune(0xF72D))
	case "plus":
		return "+"
	case "minus":
		return "-"
	case "comma":
		return ","
	case "period":
		return "."
	case "slash":
		return "/"
	}

	if strings.HasPrefix(lower, "f") && len(lower) >= 2 && len(lower) <= 3 {
		if n, err := strconv.Atoi(lower[1:]); err == nil && n >= 1 && n <= 12 {
			return string(rune(0xF704 + n - 1))
		}
	}

	if len(t) == 1 {
		return strings.ToLower(t)
	}
	return lower
}

func roleToAction(role, appName string) (selector string, defaultLabel string, isSeparator bool) {
	normalized := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(role), "_", ""))
	switch normalized {
	case "separator":
		return "", "", true
	case "about":
		return "orderFrontStandardAboutPanel:", "About " + appName, false
	case "hide":
		return "hide:", "Hide " + appName, false
	case "hideothers":
		return "hideOtherApplications:", "Hide Others", false
	case "showall":
		return "unhideAllApplications:", "Show All", false
	case "quit":
		return "terminate:", "Quit " + appName, false
	case "undo":
		return "undo:", "Undo", false
	case "redo":
		return "redo:", "Redo", false
	case "cut":
		return "cut:", "Cut", false
	case "copy":
		return "copy:", "Copy", false
	case "paste":
		return "paste:", "Paste", false
	case "selectall":
		return "selectAll:", "Select All", false
	case "minimize":
		return "performMiniaturize:", "Minimize", false
	case "zoom":
		return "performZoom:", "Zoom", false
	case "close":
		return "performClose:", "Close Window", false
	case "togglefullscreen":
		return "toggleFullScreen:", "Toggle Full Screen", false
	default:
		return "", "", false
	}
}

func cloneMenuItems(items []core.MenuItem) []core.MenuItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]core.MenuItem, len(items))
	for i, item := range items {
		out[i] = item
		if item.Enabled != nil {
			v := *item.Enabled
			out[i].Enabled = &v
		}
		if len(item.Submenu) > 0 {
			out[i].Submenu = cloneMenuItems(item.Submenu)
		}
	}
	return out
}
