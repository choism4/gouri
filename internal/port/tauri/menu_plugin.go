// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/plugin.rs.

package tauri

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"syscall"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// What follows until the commands are the types that serde makes from the arguments. The names of the
// structs are part of the messages.

// decodeJSON reads JSON as serde_json::from_value does.
func decodeJSON(data []byte, dst any) error {
	return ipc.NewInvokeResponseBodyJSON(string(data)).DeserializeInto(dst)
}

// enumVariant reads an externally tagged enum: its name, or an object with the name and the content.
func enumVariant(data []byte, names []string) (index int, content json.RawMessage, err error) {
	v, err := serdejson.Parse(data)
	if err != nil {
		return 0, nil, err
	}
	var name string
	switch v := v.(type) {
	case string:
		name = v
	case *serdejson.Object:
		if len(v.Pairs) != 1 {
			return 0, nil, errors.New("invalid value: map, expected map with a single key")
		}
		name = v.Pairs[0].Key
		text, err := serdejson.Marshal(v.Pairs[0].Val)
		if err != nil {
			return 0, nil, err
		}
		content = json.RawMessage(text)
	default:
		var s string
		err := decodeJSON(data, &s)
		return 0, nil, errors.New(strings.TrimSuffix(err.Error(), "a string") + "string or map")
	}
	for i, x := range names {
		if x == name {
			return i, content, nil
		}
	}
	expected := "`" + strings.Join(names, "`, `") + "`"
	switch len(names) {
	case 1:
	case 2:
		expected = "`" + names[0] + "` or `" + names[1] + "`"
	default:
		expected = "one of " + expected
	}
	return 0, nil, fmt.Errorf("unknown variant `%s`, expected %s", name, expected)
}

func unitContent(content json.RawMessage) error {
	if content == nil || string(content) == "null" {
		return nil
	}
	var s struct{}
	err := decodeJSON(content, &s)
	if err == nil {
		return errors.New("invalid type: map, expected unit")
	}
	text, _, _ := strings.Cut(err.Error(), ", expected")
	return errors.New(text + ", expected unit")
}

// unitVariant reads an enum without content.
func unitVariant(data []byte, names []string) (int, error) {
	i, content, err := enumVariant(data, names)
	if err == nil {
		err = unitContent(content)
	}
	return i, err
}

func noVariant(name string) error {
	return errors.New("data did not match any variant of untagged enum " + name)
}

// ItemKind is the kind of a menu or an item in the messages.
type ItemKind uint8

const (
	itemKindMenu ItemKind = iota
	itemKindMenuItem
	itemKindPredefined
	itemKindSubmenu
	itemKindCheck
	itemKindIcon
)

var itemKindNames = []string{"Menu", "MenuItem", "Predefined", "Submenu", "Check", "Icon"}

// MarshalJSON writes the name.
func (k ItemKind) MarshalJSON() ([]byte, error) { return json.Marshal(itemKindNames[k]) }

// UnmarshalJSON reads the name.
func (k *ItemKind) UnmarshalJSON(data []byte) error {
	i, err := unitVariant(data, itemKindNames)
	if err == nil {
		*k = ItemKind(i)
	}
	return err
}

// itemRef is (ResourceId, ItemKind).
type itemRef struct {
	rid  resources.ResourceId
	kind ItemKind
}

func (r *itemRef) UnmarshalJSON(data []byte) error {
	var seq []json.RawMessage
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	if _, ok := v.([]any); !ok {
		err := decodeJSON(data, &seq)
		return errors.New(strings.TrimSuffix(err.Error(), "a sequence") + "a tuple of size 2")
	}
	if err := json.Unmarshal(data, &seq); err != nil {
		return err
	}
	var out itemRef
	if len(seq) > 0 {
		if err := decodeJSON(seq[0], &out.rid); err != nil {
			return err
		}
	}
	if len(seq) > 1 {
		if err := decodeJSON(seq[1], &out.kind); err != nil {
			return err
		}
	}
	if len(seq) < 2 {
		return fmt.Errorf("invalid length %d, expected a tuple of size 2", len(seq))
	}
	if len(seq) > 2 {
		return fmt.Errorf("invalid length %d, expected fewer elements in array", len(seq))
	}
	*r = out
	return nil
}

// usize is that of Rust on a system with 64 bits.
type usize uint64

func (n *usize) UnmarshalJSON(data []byte) error {
	var v uint64
	if err := decodeJSON(data, &v); err != nil {
		return errors.New(strings.TrimSuffix(err.Error(), "u64") + "usize")
	}
	*n = usize(v)
	return nil
}

// int returns n, or the largest int if it does not fit. No menu is that long.
func (n usize) int() int { return int(min(uint64(n), math.MaxInt)) }

// jsImage is JsImage with the message of serde.
type jsImage struct{ image.JsImage }

func (i *jsImage) UnmarshalJSON(data []byte) error {
	if i.JsImage.UnmarshalJSON(data) != nil {
		return noVariant("JsImage")
	}
	return nil
}

// into is JsImage::into_img with a copy of the image, nil for nil.
func (i *jsImage) into(w *Webview) (*image.Image, error) {
	if i == nil {
		return nil, nil
	}
	img, err := w.ResolveImage(i.JsImage)
	if err != nil {
		return nil, ioError(err)
	}
	out := img.ToOwned()
	return &out, nil
}

// ioError gives an error of the system the text of std::io::Error, which has no path in it.
func ioError(err error) error {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return err
	}
	text := errno.Error()
	return &Error{Kind: ErrKindIo, Cause: fmt.Errorf("%s (os error %d)", strings.ToUpper(text[:1])+text[1:], int(errno))}
}

// iconPayload is Icon. One of the fields is set.
type iconPayload struct {
	native *NativeIcon
	image  *jsImage
}

func (i *iconPayload) UnmarshalJSON(data []byte) error {
	var native NativeIcon
	if native.UnmarshalJSON(data) == nil {
		*i = iconPayload{native: &native}
		return nil
	}
	var img jsImage
	if img.UnmarshalJSON(data) != nil {
		return noVariant("Icon")
	}
	*i = iconPayload{image: &img}
	return nil
}

// menuPosition is dpi::Position.
type menuPosition struct{ dpi.Position }

func (p *menuPosition) UnmarshalJSON(data []byte) error {
	i, content, err := enumVariant(data, []string{"Physical", "Logical"})
	if err != nil {
		return err
	}
	if content == nil {
		return errors.New("invalid type: unit variant, expected newtype variant")
	}
	if i == 0 {
		type PhysicalPosition struct {
			X int32 `json:"x"`
			Y int32 `json:"y"`
		}
		var v PhysicalPosition
		if err := decodeJSON(content, &v); err != nil {
			return err
		}
		p.Position = dpi.PhysicalPosition(v)
		return nil
	}
	type LogicalPosition struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	}
	var v LogicalPosition
	if err := decodeJSON(content, &v); err != nil {
		return err
	}
	p.Position = dpi.LogicalPosition(v)
	return nil
}

// aboutPayload is AboutMetadata in plugin.rs.
type aboutPayload struct {
	AboutMetadata
	icon *jsImage
}

func (a *aboutPayload) UnmarshalJSON(data []byte) error {
	type AboutMetadata struct {
		Name         *string   `json:"name"`
		Version      *string   `json:"version"`
		ShortVersion *string   `json:"shortVersion"`
		Authors      *[]string `json:"authors"`
		Comments     *string   `json:"comments"`
		Copyright    *string   `json:"copyright"`
		License      *string   `json:"license"`
		Website      *string   `json:"website"`
		WebsiteLabel *string   `json:"websiteLabel"`
		Credits      *string   `json:"credits"`
		Icon         *jsImage  `json:"icon"`
	}
	var v AboutMetadata
	if err := decodeJSON(data, &v); err != nil {
		return err
	}
	a.Name, a.Version, a.ShortVersion, a.Comments, a.Copyright = v.Name, v.Version, v.ShortVersion, v.Comments, v.Copyright
	a.License, a.Website, a.WebsiteLabel, a.Credits, a.icon = v.License, v.Website, v.WebsiteLabel, v.Credits, v.Icon
	if v.Authors != nil {
		a.Authors = *v.Authors
	}
	return nil
}

// intoMetadata is AboutMetadata::into_metadata.
func (a *aboutPayload) intoMetadata(w *Webview) (*AboutMetadata, error) {
	if a == nil {
		return nil, nil
	}
	icon, err := a.icon.into(w)
	if err != nil {
		return nil, err
	}
	out := a.AboutMetadata
	out.Icon = icon
	return &out, nil
}

// The order in src/menu/plugin.rs is observable in serde's unknown-variant
// error. Keep the schema local to each command, including nested submenus.
type predefinedConstructor func(Manager, *string) (*PredefinedMenuItem, error)

type predefinedSchema struct {
	names        []string
	constructors []predefinedConstructor
}

func makePredefinedSchema(include13 bool) predefinedSchema {
	items := [...]struct {
		name    string
		create  predefinedConstructor // nil for About
		since13 bool
	}{
		{"Separator", func(m Manager, _ *string) (*PredefinedMenuItem, error) { return NewSeparator(m) }, false},
		{"SectionHeader", func(m Manager, text *string) (*PredefinedMenuItem, error) { return NewSectionHeader(m, orZero(text)) }, true},
		{"Copy", NewCopy, false}, {"Cut", NewCut, false}, {"Paste", NewPaste, false},
		{"PasteAndMatchStyle", NewPasteAndMatchStyle, true}, {"Delete", NewDelete, true},
		{"SelectAll", NewSelectAll, false}, {"Undo", NewUndo, false}, {"Redo", NewRedo, false},
		{"Minimize", NewMinimize, false}, {"Maximize", NewMaximize, false},
		{"Zoom", NewZoom, true}, {"ActualSize", NewActualSize, true}, {"ZoomIn", NewZoomIn, true}, {"ZoomOut", NewZoomOut, true},
		{"Fullscreen", NewFullscreen, false}, {"Hide", NewHide, false}, {"HideOthers", NewHideOthers, false},
		{"ShowAll", NewShowAll, false}, {"CloseWindow", NewCloseWindow, false}, {"Quit", NewQuit, false},
		{"About", nil, false}, {"Services", NewServices, false}, {"BringAllToFront", NewBringAllToFront, false},
		{"StartSpeaking", NewStartSpeaking, true}, {"StopSpeaking", NewStopSpeaking, true},
		{"StartDictation", NewStartDictation, true}, {"EmojiAndSymbols", NewEmojiAndSymbols, true},
	}

	var schema predefinedSchema
	for _, x := range items {
		if !x.since13 || include13 {
			schema.names = append(schema.names, x.name)
			schema.constructors = append(schema.constructors, x.create)
		}
	}
	return schema
}

var presets12, presets13 = makePredefinedSchema(false), makePredefinedSchema(true)

// NewPredefinedMenuItem uses the same native constructors as a guest menu.
// The name comes from a Go backend, so it can use all supported roles.
func NewPredefinedMenuItem(m Manager, name string, text *string) (*PredefinedMenuItem, error) {
	switch name {
	case "close":
		name = "CloseWindow"
	case "toggleFullscreen":
		name = "Fullscreen"
	}
	for i, key := range presets13.names {
		if strings.EqualFold(key, name) {
			if build := presets13.constructors[i]; build != nil {
				return build(m, text)
			}
			return NewAbout(m, text, nil)
		}
	}
	return nil, fmt.Errorf("unknown predefined menu item %q", name)
}

type predefined struct {
	construct predefinedConstructor
	about     *aboutPayload
}
type predefined13 predefined
type menuPreset interface{ predefined | predefined13 }

func (p *predefined) UnmarshalJSON(data []byte) error { return p.decode(data, presets12) }
func (p *predefined13) UnmarshalJSON(data []byte) error {
	return (*predefined)(p).decode(data, presets13)
}

func (p *predefined) decode(data []byte, schema predefinedSchema) error {
	i, content, err := enumVariant(data, schema.names)
	if err != nil {
		return err
	}
	out := predefined{construct: schema.constructors[i]}
	if out.construct != nil {
		err = unitContent(content)
	} else if content == nil {
		err = errors.New("invalid type: unit variant, expected newtype variant")
	} else {
		err = decodeJSON(content, &out.about)
	}
	if err == nil {
		*p = out
	}
	return err
}

// The payloads. create makes the item, which belongs to the caller.
type (
	SubmenuPayload[P menuPreset] struct {
		ID      *string              `json:"id"`
		Text    string               `json:"text"`
		Enabled *bool                `json:"enabled"`
		Items   []itemPayloadKind[P] `json:"items"`
		Icon    *iconPayload         `json:"icon"`
	}
	CheckMenuItemPayload struct {
		Handler     *ipc.JavaScriptChannelID `json:"handler"`
		ID          *string                  `json:"id"`
		Text        string                   `json:"text"`
		Checked     bool                     `json:"checked"`
		Enabled     *bool                    `json:"enabled"`
		Accelerator *string                  `json:"accelerator"`
	}
	IconMenuItemPayload struct {
		Handler     *ipc.JavaScriptChannelID `json:"handler"`
		ID          *string                  `json:"id"`
		Text        string                   `json:"text"`
		Icon        iconPayload              `json:"icon"`
		Enabled     *bool                    `json:"enabled"`
		Accelerator *string                  `json:"accelerator"`
	}
	MenuItemPayload struct {
		Handler     *ipc.JavaScriptChannelID `json:"handler"`
		ID          *string                  `json:"id"`
		Text        string                   `json:"text"`
		Enabled     *bool                    `json:"enabled"`
		Accelerator *string                  `json:"accelerator"`
	}
	PredefinedMenuItemPayload[P menuPreset] struct {
		Item P       `json:"item"`
		Text *string `json:"text"`
	}
	// NewOptions are the options of the command new.
	NewOptions[P menuPreset] struct {
		ID             *string               `json:"id"`
		Text           *string               `json:"text"`
		Enabled        *bool                 `json:"enabled"`
		Checked        *bool                 `json:"checked"`
		Accelerator    *string               `json:"accelerator"`
		PredefinedItem *P                    `json:"item"`
		Icon           *iconPayload          `json:"icon"`
		Items          *[]itemPayloadKind[P] `json:"items"`
	}
)

func (p SubmenuPayload[P]) create(w *Webview) (*Submenu, error) {
	b := NewSubmenuBuilder(w, p.Text)
	b.id = p.ID
	defer b.Close()
	if p.Enabled != nil {
		b.Enabled(*p.Enabled)
	}
	if p.Icon != nil {
		if p.Icon.native != nil {
			b.SubmenuNativeIcon(*p.Icon.native)
		} else {
			icon, err := p.Icon.image.into(w)
			if err != nil {
				return nil, err
			}
			b.SubmenuIcon(*icon)
		}
	}
	for _, item := range p.Items {
		if err := item.with(w, func(i IsMenuItem) error { b.Item(i); return nil }); err != nil {
			return nil, err
		}
	}
	return b.Build()
}

func enabledOr(enabled *bool) bool { return enabled == nil || *enabled }

func (p CheckMenuItemPayload) create(w *Webview) (*CheckMenuItem, error) {
	item, err := newCheckMenuItem(w, p.ID, p.Text, enabledOr(p.Enabled), p.Checked, p.Accelerator)
	if err == nil {
		addHandler(w, item.ID(), p.Handler)
	}
	return item, err
}

func (p IconMenuItemPayload) create(w *Webview) (item *IconMenuItem, err error) {
	if p.Icon.native != nil {
		item, err = newNativeIconMenuItem(w, p.ID, p.Text, enabledOr(p.Enabled), p.Icon.native, p.Accelerator)
	} else {
		var icon *image.Image
		if icon, err = p.Icon.image.into(w); err == nil {
			item, err = newIconMenuItem(w, p.ID, p.Text, enabledOr(p.Enabled), icon, p.Accelerator)
		}
	}
	if err == nil {
		addHandler(w, item.ID(), p.Handler)
	}
	return item, err
}

func (p MenuItemPayload) create(w *Webview) (*MenuItem, error) {
	item, err := newMenuItem(w, p.ID, p.Text, enabledOr(p.Enabled), p.Accelerator)
	if err == nil {
		addHandler(w, item.ID(), p.Handler)
	}
	return item, err
}

func (p PredefinedMenuItemPayload[P]) create(w *Webview) (*PredefinedMenuItem, error) {
	item := predefined(p.Item)
	if create := item.construct; create != nil {
		return create(w, p.Text)
	}
	metadata, err := item.about.intoMetadata(w)
	if err != nil {
		return nil, err
	}
	return NewAbout(w, p.Text, metadata)
}

// itemPayloadKind is MenuItemPayloadKind. with is with_item.
type itemPayloadKind[P menuPreset] struct {
	with func(w *Webview, f func(IsMenuItem) error) error
}

func createWith[P interface{ create(*Webview) (I, error) }, I IsMenuItem](data []byte) (func(*Webview, func(IsMenuItem) error) error, bool) {
	var p P
	if decodeJSON(data, &p) != nil {
		return nil, false
	}
	return func(w *Webview, f func(IsMenuItem) error) error {
		item, err := p.create(w)
		if err != nil {
			return err
		}
		defer item.Close()
		return f(item)
	}, true
}

// UnmarshalJSON takes the first variant that fits, in the order of upstream.
func (p *itemPayloadKind[P]) UnmarshalJSON(data []byte) (err error) {
	var existing itemRef
	if existing.UnmarshalJSON(data) == nil {
		p.with = func(w *Webview, f func(IsMenuItem) error) error {
			item, err := menuItemResource(w.ResourcesTable(), existing)
			if err != nil {
				return err
			}
			return f(item)
		}
		return nil
	}
	for _, try := range []func([]byte) (func(*Webview, func(IsMenuItem) error) error, bool){
		createWith[PredefinedMenuItemPayload[P]], createWith[CheckMenuItemPayload], createWith[IconMenuItemPayload],
		createWith[SubmenuPayload[P]], createWith[MenuItemPayload],
	} {
		if with, ok := try(data); ok {
			p.with = with
			return nil
		}
	}
	return noVariant("MenuItemPayloadKind")
}

func unexpectedMenuKind() error { return &Error{Kind: ErrKindUnexpectedMenuKind} }

func resourceItem[T interface {
	resources.Resource
	IsMenuItem
}](t *resources.ResourceTable, rid resources.ResourceId) (IsMenuItem, error) {
	item, err := resources.Get[T](t, rid)
	if err != nil {
		return nil, err
	}
	return item, nil
}

// menuItemResource is do_menu_item!. The kinds in not are refused before the table is asked. The item
// belongs to the table.
func menuItemResource(t *resources.ResourceTable, r itemRef, not ...ItemKind) (IsMenuItem, error) {
	for _, k := range not {
		if k == r.kind {
			return nil, unexpectedMenuKind()
		}
	}
	switch r.kind {
	case itemKindSubmenu:
		return resourceItem[*Submenu](t, r.rid)
	case itemKindMenuItem:
		return resourceItem[*MenuItem](t, r.rid)
	case itemKindPredefined:
		return resourceItem[*PredefinedMenuItem](t, r.rid)
	case itemKindCheck:
		return resourceItem[*CheckMenuItem](t, r.rid)
	case itemKindIcon:
		return resourceItem[*IconMenuItem](t, r.rid)
	}
	return nil, unexpectedMenuKind()
}

// menuResource is a Menu or Submenu of the table.
type menuResource interface {
	ContextMenu
	Append(IsMenuItem) error
	Prepend(IsMenuItem) error
	Insert(IsMenuItem, int) error
	Remove(IsMenuItem) error
	RemoveAt(int) (MenuItemKind, bool, error)
	Get(string) (MenuItemKind, bool)
	Items() ([]MenuItemKind, error)
}

func menuOf(t *resources.ResourceTable, r itemRef) (menuResource, error) {
	switch r.kind {
	case itemKindMenu:
		m, err := resources.Get[*Menu](t, r.rid)
		if err != nil {
			return nil, err
		}
		return m, nil
	case itemKindSubmenu:
		m, err := resources.Get[*Submenu](t, r.rid)
		if err != nil {
			return nil, err
		}
		return m, nil
	}
	return nil, unexpectedMenuKind()
}

// addItem is make_item_resource!: the item goes into the table, and the answer names it.
func addItem(t *resources.ResourceTable, k MenuItemKind) any {
	id := k.ID()
	switch i := k.item.(type) {
	case *MenuItem:
		return []any{t.Add(i), id, itemKindMenuItem}
	case *Submenu:
		return []any{t.Add(i), id, itemKindSubmenu}
	case *PredefinedMenuItem:
		return []any{t.Add(i), id, itemKindPredefined}
	case *CheckMenuItem:
		return []any{t.Add(i), id, itemKindCheck}
	case *IconMenuItem:
		return []any{t.Add(i), id, itemKindIcon}
	}
	return nil
}

// commandCall reads the arguments of a command. After the first error the others are not read.
type commandCall struct {
	ipc.Invoke
	item ipc.CommandItem
	err  *ipc.InvokeError
}

func (c *commandCall) arg(key string, dst any) {
	if c.err == nil {
		c.item.Key = key
		c.err = ipc.CommandArgFromJSON(c.item, dst)
	}
}

func (c *commandCall) kind() (r itemRef) {
	c.arg("rid", &r.rid)
	c.arg("kind", &r.kind)
	return r
}

func (c *commandCall) rid() (rid resources.ResourceId) {
	c.arg("rid", &rid)
	return rid
}

// webview is the argument webview: Webview.
func (c *commandCall) webview() *Webview {
	w, ok := c.Message.Webview().(*Webview)
	if !ok && c.err == nil {
		err := ipc.InvokeErrorFromError(MissingSliceError{"webview/mod.rs"})
		c.err = &err
	}
	return w
}

// command reads its arguments and returns what does the work, which is not called if one is wrong.
type command struct {
	async bool
	run   func(c *commandCall) func() (any, error)
}

// commandHandler is generate_handler!.
func commandHandler(commands map[string]command) InvokeHandler {
	return func(i ipc.Invoke) bool {
		name := i.Message.Command()
		cmd, ok := commands[name]
		if !ok {
			return false
		}
		answer := func() (any, *ipc.InvokeError) {
			c := &commandCall{Invoke: i}
			c.item = ipc.CommandItem{Name: name, Message: &c.Message}
			work := cmd.run(c)
			if c.err != nil {
				return nil, c.err
			}
			value, err := work()
			if err != nil {
				e := ipc.InvokeErrorFromError(err)
				return nil, &e
			}
			return value, nil
		}
		if cmd.async {
			i.Resolver.RespondAsyncSerialized(func() (ipc.InvokeResponseBody, *ipc.InvokeError) {
				value, failed := answer()
				if failed != nil {
					return ipc.InvokeResponseBody{}, failed
				}
				body, err := ipc.MarshalIpcResponse(value)
				if err != nil {
					e := ipc.InvokeErrorFromError(err)
					return body, &e
				}
				return body, nil
			})
			return true
		}
		value, failed := answer()
		if failed != nil {
			_ = i.Resolver.InvokeError(*failed)
		} else {
			_ = i.Resolver.ResolveAny(value)
		}
		return true
	}
}

// windowOf returns the window with this label, that of the webview for nil, and nil if there is none.
func windowOf(w *Webview, label *string) *Window {
	if label == nil {
		return w.Window()
	}
	return w.GetWindow(*label)
}

// oneItem is a command for one item.
func oneItem(not []ItemKind, run func(c *commandCall) func(IsMenuItem) (any, error)) command {
	return command{run: func(c *commandCall) func() (any, error) {
		w, r := c.webview(), c.kind()
		work := run(c)
		return func() (any, error) {
			item, err := menuItemResource(w.ResourcesTable(), r, not...)
			if err != nil {
				return nil, err
			}
			return work(item)
		}
	}}
}

// eachItem is a command that adds items.
func eachItem(add func(m menuResource, item IsMenuItem, position int) error, hasPosition bool) command {
	return command{run: func(c *commandCall) func() (any, error) {
		if c.webview().usesCore13() {
			return addMenuItems[predefined13](c, add, hasPosition)
		}
		return addMenuItems[predefined](c, add, hasPosition)
	}}
}

func addMenuItems[P menuPreset](c *commandCall, add func(m menuResource, item IsMenuItem, position int) error, hasPosition bool) func() (any, error) {
	w, r := c.webview(), c.kind()
	var items []itemPayloadKind[P]
	c.arg("items", &items)
	var first usize
	if hasPosition {
		c.arg("position", &first)
	}
	return func() (any, error) {
		m, err := menuOf(w.ResourcesTable(), r)
		if err != nil {
			return nil, err
		}
		position := first.int()
		for _, item := range items {
			if err := item.with(w, func(i IsMenuItem) error { return add(m, i, position) }); err != nil {
				return nil, err
			}
			position++
		}
		return nil, nil
	}
}

// appSubmenu is a command that only does something on macOS.
func appSubmenu(set func(*Submenu) error) command {
	return command{run: func(c *commandCall) func() (any, error) {
		w, rid := c.webview(), c.rid()
		return func() (any, error) {
			if system, err := menuSystemOf(w.AppHandle()); err != nil || system.targetOS() != muda.TargetOSMacOS {
				return nil, nil
			}
			m, err := resources.Get[*Submenu](w.ResourcesTable(), rid)
			if err != nil {
				return nil, err
			}
			return nil, set(m)
		}
	}}
}

type nativeIconSetter interface {
	SetIcon(*image.Image) error
	SetNativeIcon(*NativeIcon) error
}

func prepareNewMenu[P menuPreset](c *commandCall) func() (any, error) {
	w := c.webview()
	var kind ItemKind
	c.arg("kind", &kind)
	var options *NewOptions[P]
	c.arg("options", &options)
	var handler ipc.Channel
	if c.err == nil {
		c.item.Key = "handler"
		handler, c.err = ipc.ChannelFromCommand(c.item)
	}
	return func() (any, error) { return newMenuCommand(w, kind, options, handler) }
}

var menuCommands = map[string]command{
	"new": {run: func(c *commandCall) func() (any, error) {
		if c.webview().usesCore13() {
			return prepareNewMenu[predefined13](c)
		}
		return prepareNewMenu[predefined](c)
	}},
	"append":  eachItem(func(m menuResource, i IsMenuItem, _ int) error { return m.Append(i) }, false),
	"prepend": eachItem(func(m menuResource, i IsMenuItem, _ int) error { return m.Prepend(i) }, false),
	"insert":  eachItem(menuResource.Insert, true),
	"remove": {run: func(c *commandCall) func() (any, error) {
		w, r := c.webview(), c.kind()
		var item itemRef
		c.arg("item", &item)
		return func() (any, error) {
			m, err := menuOf(w.ResourcesTable(), r)
			if err != nil {
				return nil, err
			}
			i, err := menuItemResource(w.ResourcesTable(), item)
			if err != nil {
				return nil, err
			}
			return nil, m.Remove(i)
		}
	}},
	"remove_at": {run: func(c *commandCall) func() (any, error) {
		w, r := c.webview(), c.kind()
		var position usize
		c.arg("position", &position)
		return func() (any, error) {
			m, err := menuOf(w.ResourcesTable(), r)
			if err != nil {
				return nil, err
			}
			item, ok, err := m.RemoveAt(position.int())
			if !ok {
				return nil, err
			}
			return addItem(w.ResourcesTable(), item), nil
		}
	}},
	"items": {run: func(c *commandCall) func() (any, error) {
		w, r := c.webview(), c.kind()
		return func() (any, error) {
			m, err := menuOf(w.ResourcesTable(), r)
			if err != nil {
				return nil, err
			}
			items, err := m.Items()
			if err != nil {
				return nil, err
			}
			out := make([]any, len(items))
			for i, item := range items {
				out[i] = addItem(w.ResourcesTable(), item)
			}
			return out, nil
		}
	}},
	"get": {run: func(c *commandCall) func() (any, error) {
		w, r := c.webview(), c.kind()
		var id string
		c.arg("id", &id)
		return func() (any, error) {
			m, err := menuOf(w.ResourcesTable(), r)
			if err != nil {
				return nil, err
			}
			item, ok := m.Get(id)
			if !ok {
				return nil, nil
			}
			return addItem(w.ResourcesTable(), item), nil
		}
	}},
	"popup": {async: true, run: func(c *commandCall) func() (any, error) {
		w, r := c.webview(), c.kind()
		var label *string
		c.arg("window", &label)
		var at *menuPosition
		c.arg("at", &at)
		return func() (any, error) {
			window := windowOf(w, label)
			if window == nil {
				return nil, nil
			}
			m, err := menuOf(w.ResourcesTable(), r)
			if err != nil {
				return nil, err
			}
			if at == nil {
				return nil, m.popupInner(window, nil)
			}
			return nil, m.popupInner(window, at.Position)
		}
	}},
	"create_default": {run: func(c *commandCall) func() (any, error) {
		w := c.webview()
		return func() (any, error) {
			m, err := DefaultMenu(w.AppHandle())
			return addMenu(w, m, err)
		}
	}},
	"set_as_app_menu": {async: true, run: func(c *commandCall) func() (any, error) {
		w, rid := c.webview(), c.rid()
		return func() (any, error) {
			m, err := resources.Get[*Menu](w.ResourcesTable(), rid)
			if err != nil {
				return nil, err
			}
			old, err := m.SetAsAppMenu()
			return addMenu(w, old, err)
		}
	}},
	"set_as_window_menu": {async: true, run: func(c *commandCall) func() (any, error) {
		w, rid := c.webview(), c.rid()
		var label *string
		c.arg("window", &label)
		return func() (any, error) {
			window := windowOf(w, label)
			if window == nil {
				return nil, nil
			}
			m, err := resources.Get[*Menu](w.ResourcesTable(), rid)
			if err != nil {
				return nil, err
			}
			old, err := m.SetAsWindowMenu(window)
			return addMenu(w, old, err)
		}
	}},
	"text": oneItem(nil, func(*commandCall) func(IsMenuItem) (any, error) {
		return func(i IsMenuItem) (any, error) { return i.(interface{ Text() (string, error) }).Text() }
	}),
	"set_text": oneItem(nil, func(c *commandCall) func(IsMenuItem) (any, error) {
		var text string
		c.arg("text", &text)
		return func(i IsMenuItem) (any, error) { return nil, i.(interface{ SetText(string) error }).SetText(text) }
	}),
	"is_enabled": oneItem([]ItemKind{itemKindPredefined}, func(*commandCall) func(IsMenuItem) (any, error) {
		return func(i IsMenuItem) (any, error) { return i.(interface{ IsEnabled() (bool, error) }).IsEnabled() }
	}),
	"set_enabled": oneItem([]ItemKind{itemKindPredefined}, func(c *commandCall) func(IsMenuItem) (any, error) {
		var enabled bool
		c.arg("enabled", &enabled)
		return func(i IsMenuItem) (any, error) {
			return nil, i.(interface{ SetEnabled(bool) error }).SetEnabled(enabled)
		}
	}),
	"set_accelerator": oneItem([]ItemKind{itemKindPredefined, itemKindSubmenu}, func(c *commandCall) func(IsMenuItem) (any, error) {
		var accelerator *string
		c.arg("accelerator", &accelerator)
		return func(i IsMenuItem) (any, error) {
			return nil, i.(interface{ SetAccelerator(*string) error }).SetAccelerator(accelerator)
		}
	}),
	"set_as_windows_menu_for_nsapp": appSubmenu((*Submenu).SetAsWindowsMenuForNSApp),
	"set_as_help_menu_for_nsapp":    appSubmenu((*Submenu).SetAsHelpMenuForNSApp),
	"is_checked": {run: func(c *commandCall) func() (any, error) {
		w, rid := c.webview(), c.rid()
		return func() (any, error) {
			i, err := resources.Get[*CheckMenuItem](w.ResourcesTable(), rid)
			if err != nil {
				return nil, err
			}
			return i.IsChecked()
		}
	}},
	"set_checked": {run: func(c *commandCall) func() (any, error) {
		w, rid := c.webview(), c.rid()
		var checked bool
		c.arg("checked", &checked)
		return func() (any, error) {
			i, err := resources.Get[*CheckMenuItem](w.ResourcesTable(), rid)
			if err != nil {
				return nil, err
			}
			return nil, i.SetChecked(checked)
		}
	}},
	"set_icon": oneItem([]ItemKind{itemKindPredefined, itemKindMenuItem, itemKindCheck}, func(c *commandCall) func(IsMenuItem) (any, error) {
		w := c.webview()
		var icon *iconPayload
		c.arg("icon", &icon)
		return func(item IsMenuItem) (any, error) {
			i := item.(nativeIconSetter)
			switch {
			case icon == nil:
				if err := i.SetIcon(nil); err != nil {
					return nil, err
				}
				return nil, i.SetNativeIcon(nil)
			case icon.native != nil:
				return nil, i.SetNativeIcon(icon.native)
			}
			img, err := icon.image.into(w)
			if err != nil {
				return nil, err
			}
			return nil, i.SetIcon(img)
		}
	}),
}

// addMenu puts a menu into the table and names it. A nil menu is None.
func addMenu(w *Webview, m *Menu, err error) (any, error) {
	if m == nil {
		return nil, err
	}
	if err != nil {
		m.Close()
		return nil, err
	}
	id := menuPageID(m.ID())
	return []any{w.ResourcesTable().Add(m), id}, nil
}

// newMenuCommand is the command new. It takes handler, also when it fails.
func newMenuCommand[P menuPreset](w *Webview, kind ItemKind, options *NewOptions[P], handler ipc.Channel) (any, error) {
	if options == nil {
		options = &NewOptions[P]{}
	}
	item, err := options.create(w, kind)
	if err != nil {
		handler.Close()
		return nil, err
	}
	id := item.ID()
	rid := w.ResourcesTable().Add(item)
	menuChannelsOf(w).insert(id, handler)
	return []any{rid, id}, nil
}

func orZero[T any](v *T) (out T) {
	if v != nil {
		out = *v
	}
	return out
}

type menuObject interface {
	resources.Resource
	ID() string
}

func asObject[T menuObject](item T, err error) (menuObject, error) {
	if err != nil {
		return nil, err
	}
	return item, nil
}

func (o *NewOptions[P]) create(w *Webview, kind ItemKind) (menuObject, error) {
	text := orZero(o.Text)
	switch kind {
	case itemKindMenu:
		b := NewMenuBuilder(w)
		b.id = o.ID
		defer b.Close()
		for _, item := range orZero(o.Items) {
			if err := item.with(w, func(i IsMenuItem) error { b.Item(i); return nil }); err != nil {
				return nil, err
			}
		}
		return asObject(b.Build())
	case itemKindSubmenu:
		return asObject(SubmenuPayload[P]{ID: o.ID, Text: text, Enabled: o.Enabled, Items: orZero(o.Items), Icon: o.Icon}.create(w))
	case itemKindMenuItem:
		return asObject(MenuItemPayload{ID: o.ID, Text: text, Enabled: o.Enabled, Accelerator: o.Accelerator}.create(w))
	case itemKindPredefined:
		if o.PredefinedItem == nil {
			return nil, &Error{Kind: ErrKindAnyhow, Cause: errors.New("the `item` option is required for a `Predefined` menu item")}
		}
		return asObject(PredefinedMenuItemPayload[P]{Item: *o.PredefinedItem, Text: o.Text}.create(w))
	case itemKindCheck:
		return asObject(CheckMenuItemPayload{ID: o.ID, Text: text, Checked: orZero(o.Checked), Enabled: o.Enabled, Accelerator: o.Accelerator}.create(w))
	default:
		icon := iconPayload{native: new(NativeIcon)}
		*icon.native = NativeIconUser
		if o.Icon != nil {
			icon = *o.Icon
		}
		return asObject(IconMenuItemPayload{ID: o.ID, Text: text, Icon: icon, Enabled: o.Enabled, Accelerator: o.Accelerator}.create(w))
	}
}

// menuChannels is MenuChannels: the channel of each menu id that wants the events.
type menuChannels struct {
	mu   sync.Mutex
	byID map[string]ipc.Channel
}

func menuChannelsOf(m Manager) *menuChannels { return *ManagedState[*menuChannels](m).Get() }

// insert takes channel. The one before is closed.
func (c *menuChannels) insert(id string, channel ipc.Channel) {
	c.mu.Lock()
	old := c.byID[id]
	c.byID[id] = channel
	c.mu.Unlock()
	old.Close()
}

func addHandler(w *Webview, id string, handler *ipc.JavaScriptChannelID) {
	if handler != nil {
		menuChannelsOf(w).insert(id, handler.ChannelOn(w))
	}
}

// removeMenuChannel is remove_menu_channel. Without the plugin there is nothing to remove, where upstream
// panics.
func removeMenuChannel(h *AppHandle, id string) {
	state, ok := TryState[*menuChannels](h)
	if !ok {
		return
	}
	c := *state.Get()
	c.mu.Lock()
	old := c.byID[id]
	delete(c.byID, id)
	c.mu.Unlock()
	old.Close()
}

func menuPlugin() (*Plugin, error) {
	return &Plugin{
		Name: "menu",
		Initialize: func(h *AppHandle, _ json.RawMessage) error {
			Manage(h, &menuChannels{byID: map[string]ipc.Channel{}})
			return nil
		},
		OnEvent: func(h *AppHandle, e RunEvent) {
			user, ok := e.Runtime.(rt.RunEventUserEvent)
			if !ok {
				return
			}
			if e, ok := user.Event.(MenuEvent); ok {
				c := menuChannelsOf(h)
				c.mu.Lock()
				channel := c.byID[e.ID].Clone()
				c.mu.Unlock()
				if !channel.IsZero() {
					_ = channel.SendValue(e.ID)
					channel.Close()
				}
			}
		},
		ExtendAPI: commandHandler(menuCommands),
	}, nil
}
