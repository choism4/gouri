// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/items/predefined.rs.

package muda

import (
	"fmt"
	"strings"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
)

// PredefinedKind identifies a PredefinedMenuItemType variant in upstream order.
type PredefinedKind int

const (
	PredefinedSeparator PredefinedKind = iota
	PredefinedSectionHeader
	PredefinedCopy
	PredefinedCut
	PredefinedPaste
	PredefinedPasteAndMatchStyle
	PredefinedDelete
	PredefinedSelectAll
	PredefinedUndo
	PredefinedRedo
	PredefinedMinimize
	PredefinedMaximize
	PredefinedActualSize
	PredefinedZoomIn
	PredefinedZoomOut
	PredefinedFullscreen
	PredefinedHide
	PredefinedHideOthers
	PredefinedShowAll
	PredefinedCloseWindow
	PredefinedQuit
	PredefinedAbout
	PredefinedServices
	PredefinedBringAllToFront
	PredefinedStartSpeaking
	PredefinedStopSpeaking
	PredefinedStartDictation
	PredefinedEmojiAndSymbols
)

// PredefinedMenuItemType is the kind and, for PredefinedAbout, the metadata if there is any. It owns
// the icon of the metadata.
type PredefinedMenuItemType struct {
	Kind  PredefinedKind
	About *AboutMetadata
}

// Clone returns a copy, which owns the icon too.
func (t PredefinedMenuItemType) Clone() PredefinedMenuItemType {
	if t.About != nil {
		about := t.About.Clone()
		t.About = &about
	}
	return t
}

// Close gives up the icon.
func (t PredefinedMenuItemType) Close() {
	if t.About != nil {
		t.About.Close()
	}
}

// Text returns the platform-dependent base label (src/items/predefined.rs:367).
func (t PredefinedMenuItemType) Text(os TargetOS) string {
	switch t.Kind {
	case PredefinedSeparator, PredefinedSectionHeader:
		return ""
	case PredefinedCopy:
		return "&Copy"
	case PredefinedCut:
		return "Cu&t"
	case PredefinedPaste:
		return "&Paste"
	case PredefinedPasteAndMatchStyle:
		return "Paste and Match Style"
	case PredefinedDelete:
		return "&Delete"
	case PredefinedSelectAll:
		return "Select &All"
	case PredefinedUndo:
		return "Undo"
	case PredefinedRedo:
		return "Redo"
	case PredefinedMinimize:
		return "&Minimize"
	case PredefinedMaximize:
		if os == TargetOSMacOS {
			return "Zoom"
		}
		return "Ma&ximize"
	case PredefinedActualSize:
		return "Actual Size"
	case PredefinedZoomIn:
		return "Zoom In"
	case PredefinedZoomOut:
		return "Zoom Out"
	case PredefinedFullscreen:
		return "Toggle Full Screen"
	case PredefinedHide:
		return "&Hide"
	case PredefinedHideOthers:
		return "Hide Others"
	case PredefinedShowAll:
		return "Show All"
	case PredefinedCloseWindow:
		if os == TargetOSWindows {
			return "Close"
		}
		return "C&lose Window"
	case PredefinedQuit:
		if os == TargetOSWindows {
			return "&Exit"
		}
		return "&Quit"
	case PredefinedAbout:
		return "&About"
	case PredefinedServices:
		return "Services"
	case PredefinedBringAllToFront:
		return "Bring All to Front"
	case PredefinedStartSpeaking:
		return "Start Speaking"
	case PredefinedStopSpeaking:
		return "Stop Speaking"
	case PredefinedStartDictation:
		return "Start Dictation…"
	case PredefinedEmojiAndSymbols:
		return "Emoji & Symbols"
	default:
		return ""
	}
}

// DefaultText returns the default label, splicing escaped appName on macOS for
// About, Hide, and Quit (src/items/predefined.rs:418).
func (t PredefinedMenuItemType) DefaultText(os TargetOS, appName *string) string {
	if os == TargetOSMacOS {
		named := func(verb string) string {
			if appName != nil {
				trimmed := strings.TrimSpace(*appName)
				if trimmed != "" {
					return fmt.Sprintf("%s %s", verb, escapeMnemonic(trimmed))
				}
			}
			return verb
		}
		switch t.Kind {
		case PredefinedAbout:
			return named("About")
		case PredefinedHide:
			return named("Hide")
		case PredefinedQuit:
			return named("Quit")
		}
	}
	return t.Text(os)
}

func escapeMnemonic(text string) string {
	return strings.ReplaceAll(text, "&", "&&")
}

// IsSupported reports whether this predefined item kind is supported on os.
// For Linux, gtkVersion selects 3 (GTK 3) or 4 (GTK 4); any other value
// matches neither gtk3 nor gtk4 enabled.
func (t PredefinedMenuItemType) IsSupported(os TargetOS, gtkVersion int) bool {
	switch os {
	case TargetOSWindows:
		switch t.Kind {
		case PredefinedSeparator, PredefinedCopy, PredefinedCut, PredefinedPaste,
			PredefinedSelectAll, PredefinedUndo, PredefinedRedo, PredefinedMinimize,
			PredefinedMaximize, PredefinedHide, PredefinedCloseWindow, PredefinedQuit,
			PredefinedAbout:
			return true
		default:
			return false
		}
	case TargetOSLinux:
		switch gtkVersion {
		case 3:
			switch t.Kind {
			case PredefinedSeparator, PredefinedCopy, PredefinedCut, PredefinedPaste,
				PredefinedSelectAll, PredefinedAbout:
				return true
			default:
				return false
			}
		case 4:
			switch t.Kind {
			case PredefinedSeparator, PredefinedMinimize, PredefinedMaximize, PredefinedFullscreen,
				PredefinedHide, PredefinedCloseWindow, PredefinedQuit, PredefinedAbout:
				return true
			default:
				return false
			}
		default:
			return t.Kind == PredefinedSeparator
		}
	case TargetOSMacOS:
		return t.Kind >= PredefinedSeparator && t.Kind <= PredefinedEmojiAndSymbols
	default:
		return false
	}
}

// IsEnabled reports whether this kind is enabled on os (section headers stay
// disabled even on macOS).
func (t PredefinedMenuItemType) IsEnabled(os TargetOS, gtkVersion int) bool {
	return t.IsSupported(os, gtkVersion) && t.Kind != PredefinedSectionHeader
}

// Accelerator returns the default accelerator for this predefined kind on os.
func (t PredefinedMenuItemType) Accelerator(os TargetOS) *MenuAccelerator {
	cmdOrCtrl := CmdOrCtrlFor(os)
	phys := func(m kt.Modifiers, k kt.Code) *MenuAccelerator {
		acc := NewAccelerator(m, k)
		return &MenuAccelerator{Physical: &acc}
	}
	switch t.Kind {
	case PredefinedCopy:
		return phys(cmdOrCtrl, kt.CodeKeyC)
	case PredefinedCut:
		return phys(cmdOrCtrl, kt.CodeKeyX)
	case PredefinedPaste:
		return phys(cmdOrCtrl, kt.CodeKeyV)
	case PredefinedPasteAndMatchStyle:
		if os == TargetOSMacOS {
			return phys(cmdOrCtrl|kt.ModifiersAlt|kt.ModifiersShift, kt.CodeKeyV)
		}
	case PredefinedUndo:
		return phys(cmdOrCtrl, kt.CodeKeyZ)
	case PredefinedRedo:
		if os == TargetOSMacOS {
			return phys(cmdOrCtrl|kt.ModifiersShift, kt.CodeKeyZ)
		}
		return phys(cmdOrCtrl, kt.CodeKeyY)
	case PredefinedSelectAll:
		return phys(cmdOrCtrl, kt.CodeKeyA)
	case PredefinedMinimize:
		return phys(cmdOrCtrl, kt.CodeKeyM)
	case PredefinedActualSize:
		if os == TargetOSMacOS {
			return phys(cmdOrCtrl, kt.CodeDigit0)
		}
	case PredefinedZoomIn:
		if os == TargetOSMacOS {
			return phys(cmdOrCtrl|kt.ModifiersShift, kt.CodeEqual)
		}
	case PredefinedZoomOut:
		if os == TargetOSMacOS {
			return phys(cmdOrCtrl, kt.CodeMinus)
		}
	case PredefinedFullscreen:
		if os == TargetOSMacOS {
			return phys(kt.ModifiersMeta|kt.ModifiersControl, kt.CodeKeyF)
		}
	case PredefinedHide:
		return phys(cmdOrCtrl, kt.CodeKeyH)
	case PredefinedHideOthers:
		return phys(cmdOrCtrl|kt.ModifiersAlt, kt.CodeKeyH)
	case PredefinedCloseWindow:
		if os == TargetOSMacOS {
			return phys(cmdOrCtrl, kt.CodeKeyW)
		}
		return phys(kt.ModifiersAlt, kt.CodeF4)
	case PredefinedQuit:
		if os == TargetOSMacOS {
			return phys(cmdOrCtrl, kt.CodeKeyQ)
		}
	case PredefinedEmojiAndSymbols:
		if os == TargetOSMacOS {
			return phys(kt.ModifiersMeta|kt.ModifiersControl, kt.CodeSpace)
		}
	}
	return nil
}

// PredefinedMenuItemState is the state of a PredefinedMenuItem. It owns the icon of its type.
type PredefinedMenuItemState struct {
	Text               string
	PredefinedItemType PredefinedMenuItemType
	Enabled            bool
	// OS decides about the accelerator. Upstream decides with cfg.
	OS TargetOS
}

// PredefinedMenuItem is a menu item whose action the system or muda provides. See the package comment
// for how handles are owned.
type PredefinedMenuItem struct {
	ref *owner[item[PredefinedMenuItemState]]
}

// NewPredefinedMenuItem creates an item of the given type for os; gtkVersion counts on Linux only. Without
// text it has the default label.
func NewPredefinedMenuItem(backend PlatformBackend, os TargetOS, gtkVersion int, itemType PredefinedMenuItemType, text *string) *PredefinedMenuItem {
	id := NextId(nil)
	var resolved string
	if text != nil {
		resolved = *text
	} else {
		var appName *string
		if os == TargetOSMacOS {
			if name, ok := backend.AppName(); ok {
				appName = &name
			}
		}
		resolved = itemType.DefaultText(os, appName)
	}
	state := newStateCell(PredefinedMenuItemState{
		Text:               resolved,
		PredefinedItemType: itemType.Clone(),
		Enabled:            itemType.IsEnabled(os, gtkVersion),
		OS:                 os,
	}, func(s *PredefinedMenuItemState) { s.PredefinedItemType.Close() })
	platform := backend.NewMenuItem(MenuItemAction{Kind: MenuItemActionPredefined, Predef: state.Downgrade()})
	return &PredefinedMenuItem{ref: newItem(backend, id, state, platform, dropItem)}
}

func NewSeparator(b PlatformBackend, os TargetOS, gtk int) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedSeparator}, nil)
}
func NewSectionHeader(b PlatformBackend, os TargetOS, gtk int, text string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedSectionHeader}, &text)
}
func NewCopy(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedCopy}, text)
}
func NewCut(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedCut}, text)
}
func NewPaste(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedPaste}, text)
}
func NewPasteAndMatchStyle(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedPasteAndMatchStyle}, text)
}
func NewDelete(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedDelete}, text)
}
func NewSelectAll(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedSelectAll}, text)
}
func NewUndo(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedUndo}, text)
}
func NewRedo(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedRedo}, text)
}
func NewMinimize(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedMinimize}, text)
}
func NewMaximize(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedMaximize}, text)
}
func NewZoom(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewMaximize(b, os, gtk, text)
}
func NewActualSize(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedActualSize}, text)
}
func NewZoomIn(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedZoomIn}, text)
}
func NewZoomOut(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedZoomOut}, text)
}
func NewFullscreen(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedFullscreen}, text)
}
func NewHide(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedHide}, text)
}
func NewHideOthers(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedHideOthers}, text)
}
func NewShowAll(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedShowAll}, text)
}
func NewCloseWindow(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedCloseWindow}, text)
}
func NewQuit(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedQuit}, text)
}
func NewAbout(b PlatformBackend, os TargetOS, gtk int, text *string, metadata *AboutMetadata) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedAbout, About: metadata}, text)
}
func NewServices(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedServices}, text)
}
func NewBringAllToFront(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedBringAllToFront}, text)
}
func NewStartSpeaking(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedStartSpeaking}, text)
}
func NewStopSpeaking(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedStopSpeaking}, text)
}
func NewStartDictation(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedStartDictation}, text)
}
func NewEmojiAndSymbols(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(b, os, gtk, PredefinedMenuItemType{Kind: PredefinedEmojiAndSymbols}, text)
}

func (p *PredefinedMenuItem) sealed() {}

// handle is the owner behind p, or nil. All methods go through it, so none of them reaches the
// native item after Close.
func (p *PredefinedMenuItem) handle() *owner[item[PredefinedMenuItemState]] {
	if p == nil {
		return nil
	}
	return p.ref
}

// Clone returns another owner of the same item, or nil if this one is closed.
func (p *PredefinedMenuItem) Clone() *PredefinedMenuItem {
	ref := p.handle().clone()
	if ref == nil {
		return nil
	}
	return &PredefinedMenuItem{ref: ref}
}

// Close gives up this owner. Further calls, also on plain copies, do nothing.
func (p *PredefinedMenuItem) Close() { p.handle().close() }

// Kind implements IsMenuItem.
func (p *PredefinedMenuItem) Kind() MenuItemKind { return MenuItemKindPredefined{Item: p.Clone()} }

// ID returns the identifier of this item. It still does after Close.
func (p *PredefinedMenuItem) ID() MenuId { return itemID(p.handle()) }

// IntoID closes this handle and returns the identifier.
func (p *PredefinedMenuItem) IntoID() MenuId {
	id := p.ID()
	p.Close()
	return id
}

// ItemType returns a copy of the type, to be closed.
func (p *PredefinedMenuItem) ItemType() (out PredefinedMenuItemType) {
	p.handle().with(func(i *item[PredefinedMenuItemState]) {
		i.state.Read(func(s *PredefinedMenuItemState) { out = s.PredefinedItemType.Clone() })
	})
	return out
}

// Text returns the text of this item, as the native item has it if there is one.
func (p *PredefinedMenuItem) Text() (out string) {
	p.handle().with(func(i *item[PredefinedMenuItemState]) {
		text, ok := i.platform.Item().Text()
		if !ok {
			i.state.Read(func(s *PredefinedMenuItemState) { text = s.Text })
		}
		out = text
	})
	return out
}

// SetText sets the text.
func (p *PredefinedMenuItem) SetText(text string) error {
	return change(p.handle(), func(i *item[PredefinedMenuItemState], native PlatformMenuItem) error {
		var acc *MenuAccelerator
		i.state.Mut(func(s *PredefinedMenuItemState) {
			s.Text = text
			acc = s.PredefinedItemType.Accelerator(s.OS)
		})
		native.SetText(text, acc)
		return nil
	})
}
