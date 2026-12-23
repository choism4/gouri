//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT
package gtk

import (
	"errors"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/sys/gobject"
	"runtime"
	"sync"
	"unsafe"
)

// Load does not initialize GTK. Call after gtk_init_check on the locked owner thread.
var Load = sync.OnceValues(func() (*Backend, error) {
	g, err := gobject.Load()
	if err != nil {
		return nil, err
	}
	b := &Backend{idle: g.Idle, sink: g.RefSink, unref: g.Unref, connect: g.Connect, disconnect: g.Disconnect, send: muda.SendMenuEvent}
	var is func(uintptr, uintptr) int32
	var boxType func() uintptr
	var stackType func() uintptr
	var fixedType func() uintptr
	var labelType func() uintptr
	var normal func(string) uintptr
	var toggle func(string) uintptr
	var separator func() uintptr
	var blank func() uintptr
	var box func(int32, int32) uintptr
	var pack func(uintptr, uintptr, int32, int32, uint32)
	var reorder func(uintptr, uintptr, int32)
	var add func(uintptr, uintptr)
	var remove func(uintptr, uintptr)
	var child func(uintptr) uintptr
	var label func(string) uintptr
	var labelKey func(uintptr, uint32, uint32)
	var underline func(uintptr, int32)
	var align func(uintptr, float32)
	var labelText func(uintptr, string)
	var itemText func(uintptr, string)
	var all func(uintptr)
	var image func() uintptr
	var setPix func(uintptr, uintptr)
	var setName func(uintptr, string, int32)
	var style func(uintptr) uintptr
	var css func() uintptr
	var loadCSS func(uintptr, string, int, uintptr) int32
	var provider func(uintptr, uintptr, uint32)
	var pix func(int32, int32, int32, int32, int32) uintptr
	var data func(uintptr) *byte
	var stride func(uintptr) int32
	var scale func(uintptr, int32, int32, int32) uintptr
	var win func(uintptr) uintptr
	var screen func(uintptr) uintptr
	var root func(uintptr) uintptr
	var factor func(uintptr) int32
	var display func(uintptr) uintptr
	var seat func(uintptr) uintptr
	var pointer func(uintptr) uintptr
	var position func(uintptr, uintptr, *int32, *int32)
	var event func(int32) unsafe.Pointer
	var free func(unsafe.Pointer)
	var device func(unsafe.Pointer, uintptr)
	var now func() int64
	var popup func(uintptr, uintptr, *[4]int32, int32, int32, unsafe.Pointer)
	var iteration func() int32
	var dialog func() uintptr
	var modal func(uintptr, int32)
	var resizable func(uintptr, int32)
	var run func(uintptr) int32
	var authors func(uintptr, **byte)
	var logo func(uintptr, uintptr)
	var program_name func(uintptr, string)
	var version func(uintptr, string)
	var comments func(uintptr, string)
	var copyright func(uintptr, string)
	var license func(uintptr, string)
	var website func(uintptr, string)
	var website_label func(uintptr, string)
	err = gobject.Bind("libgtk-3.so.0", map[string]any{
		"gtk_menu_new":                          &b.menu,
		"gtk_menu_bar_new":                      &b.bar,
		"gtk_accel_group_new":                   &b.group,
		"gtk_widget_destroy":                    &b.destroy,
		"gtk_widget_show":                       &b.show,
		"gtk_widget_hide":                       &b.hide,
		"gtk_widget_get_visible":                &b.visible,
		"gtk_widget_get_sensitive":              &b.enabled,
		"gtk_widget_set_sensitive":              &b.enable,
		"gtk_check_menu_item_get_active":        &b.checked,
		"gtk_check_menu_item_set_active":        &b.check,
		"gtk_menu_item_get_label":               &b.getLabel,
		"gtk_window_add_accel_group":            &b.addGroup,
		"gtk_window_remove_accel_group":         &b.removeGroup,
		"gtk_menu_item_set_submenu":             &b.submenu,
		"gtk_menu_shell_insert":                 &b.insert,
		"gtk_widget_add_accelerator":            &b.addKey,
		"gtk_widget_remove_accelerator":         &b.removeKey,
		"gdk_keyval_from_name":                  &b.keyName,
		"gdk_unicode_to_keyval":                 &b.unicodeKey,
		"g_type_check_instance_is_a":            &is,
		"gtk_box_get_type":                      &boxType,
		"gtk_stack_get_type":                    &stackType,
		"gtk_fixed_get_type":                    &fixedType,
		"gtk_label_get_type":                    &labelType,
		"gtk_menu_item_new_with_mnemonic":       &normal,
		"gtk_check_menu_item_new_with_mnemonic": &toggle,
		"gtk_separator_menu_item_new":           &separator,
		"gtk_menu_item_new":                     &blank,
		"gtk_box_new":                           &box,
		"gtk_box_pack_start":                    &pack,
		"gtk_box_reorder_child":                 &reorder,
		"gtk_container_add":                     &add,
		"gtk_container_remove":                  &remove,
		"gtk_bin_get_child":                     &child,
		"gtk_accel_label_new":                   &label,
		"gtk_accel_label_set_accel":             &labelKey,
		"gtk_label_set_use_underline":           &underline,
		"gtk_label_set_xalign":                  &align,
		"gtk_label_set_label":                   &labelText,
		"gtk_menu_item_set_label":               &itemText,
		"gtk_widget_show_all":                   &all,
		"gtk_image_new":                         &image,
		"gtk_image_set_from_pixbuf":             &setPix,
		"gtk_image_set_from_icon_name":          &setName,
		"gtk_widget_get_style_context":          &style,
		"gtk_css_provider_new":                  &css,
		"gtk_css_provider_load_from_data":       &loadCSS,
		"gtk_style_context_add_provider":        &provider,
		"gdk_pixbuf_new":                        &pix,
		"gdk_pixbuf_get_pixels":                 &data,
		"gdk_pixbuf_get_rowstride":              &stride,
		"gdk_pixbuf_scale_simple":               &scale,
		"gtk_widget_get_window":                 &win,
		"gtk_widget_get_screen":                 &screen,
		"gdk_screen_get_root_window":            &root,
		"gdk_window_get_scale_factor":           &factor,
		"gdk_window_get_display":                &display,
		"gdk_display_get_default_seat":          &seat,
		"gdk_seat_get_pointer":                  &pointer,
		"gdk_device_get_position":               &position,
		"gdk_event_new":                         &event,
		"gdk_event_free":                        &free,
		"gdk_event_set_device":                  &device,
		"g_get_monotonic_time":                  &now,
		"gtk_menu_popup_at_rect":                &popup,
		"gtk_main_iteration":                    &iteration,
		"gtk_about_dialog_new":                  &dialog,
		"gtk_window_set_modal":                  &modal,
		"gtk_window_set_resizable":              &resizable,
		"gtk_dialog_run":                        &run,
		"gtk_about_dialog_set_authors":          &authors,
		"gtk_about_dialog_set_logo":             &logo,
		"gtk_about_dialog_set_program_name":     &program_name,
		"gtk_about_dialog_set_version":          &version,
		"gtk_about_dialog_set_comments":         &comments,
		"gtk_about_dialog_set_copyright":        &copyright,
		"gtk_about_dialog_set_license":          &license,
		"gtk_about_dialog_set_website":          &website,
		"gtk_about_dialog_set_website_label":    &website_label,
	})
	if err != nil {
		return nil, err
	}
	b.showAll = all
	b.mount = func(w, parent, bar uintptr) error {
		switch {
		case parent == 0:
			add(w, bar)
		case is(parent, boxType()) != 0:
			pack(parent, bar, 0, 0, 0)
			reorder(parent, bar, 0)
		case is(parent, stackType()) != 0 || is(parent, fixedType()) != 0:
			add(parent, bar)
		default:
			return muda.ErrUnsupportedGtkContainer
		}
		return nil
	}
	b.label = func(p uintptr, s string) {
		if is(p, labelType()) != 0 {
			labelText(p, s)
		} else {
			itemText(p, s)
		}
	}
	b.labelKey = func(p uintptr, k, m uint32) { labelKey(child(p), k, m) }
	b.create = func(r *instance, text string, check, sep, custom bool) uintptr {
		if sep {
			return separator()
		}
		if check {
			return toggle(text)
		}
		if !custom {
			return normal(text)
		}
		p := blank()
		r.box = box(0, 6)
		r.label = label(text)
		underline(r.label, 1)
		align(r.label, 0)
		if r.parent.window == 0 {
			c := css()
			loadCSS(c, "box { margin-left: -22px; }", -1, 0)
			provider(style(r.box), c, 600)
			g.Unref(c)
			r.image = image()
			pack(r.box, r.image, 0, 0, 0)
		}
		pack(r.box, r.label, 1, 1, 0)
		all(r.box)
		add(p, r.box)
		return p
	}
	b.image = func(r *instance, i *muda.IconType, pix uintptr) {
		if i == nil {
			if r.ptr != 0 && r.image != 0 && r.parent.ptr != 0 && sawItem(r) {
				remove(r.box, r.image)
				r.image = 0
			}
			return
		}
		if r.image == 0 {
			r.image = image()
			pack(r.box, r.image, 0, 0, 0)
			reorder(r.box, r.image, 0)
			b.show(r.image)
		}
		if pix != 0 {
			setPix(r.image, pix)
		} else if i.Native != nil {
			setName(r.image, i.Native.FreedesktopName(false), 1)
		}
	}
	b.pixbuf = func(r muda.RgbaIcon, resize bool) (uintptr, error) {
		if r.Width == 0 || r.Height == 0 || r.Width > 1<<29-1 || r.Height > 1<<31-1 || uint64(len(r.RGBA)) != 4*uint64(r.Width)*uint64(r.Height) {
			return 0, errors.New("invalid GTK icon dimensions")
		}
		p := pix(0, 1, 8, int32(r.Width), int32(r.Height))
		if p == 0 {
			return 0, errors.New("GdkPixbuf allocation failed")
		}
		dst := unsafe.Pointer(data(p))
		row := int(stride(p))
		width := int(r.Width) * 4
		if dst == nil || row < width {
			g.Unref(p)
			return 0, errors.New("invalid GdkPixbuf storage")
		}
		for y := 0; y < int(r.Height); y++ {
			copy(unsafe.Slice((*byte)(unsafe.Add(dst, y*row)), width), r.RGBA[y*width:(y+1)*width])
		}
		if resize {
			q := scale(p, 16, 16, 2)
			g.Unref(p)
			if q == 0 {
				return 0, errors.New("GdkPixbuf scale failed")
			}
			p = q
		}
		return p, nil
	}
	b.popup = func(menu, w uintptr, pos dpi.Position) bool {
		var window uintptr
		if pos == nil {
			if sc := screen(w); sc != 0 {
				window = root(sc)
			}
		} else {
			window = win(w)
		}
		if window == 0 {
			return false
		}
		var dev uintptr
		if s := seat(display(window)); s != 0 {
			dev = pointer(s)
		}
		var rect [4]int32
		if pos == nil {
			if dev != 0 {
				position(dev, 0, &rect[0], &rect[1])
			}
		} else {
			xy, err := pos.ToLogicalI32(float64(factor(window)))
			if err != nil {
				return false
			}
			rect[0], rect[1] = xy.X, xy.Y
		}
		ev := event(4)
		if ev == nil {
			return false
		}
		defer free(ev)
		device(ev, dev)
		type button struct {
			kind      int32
			window    uintptr
			synthetic int8
			time      uint32
		}
		(*button)(ev).time = uint32(now() / 1000)
		done := false
		selected := false
		cancel := g.Connect(menu, "cancel", func(uintptr) {
			if !done {
				done = true
			}
		})
		finish := g.Connect(menu, "selection-done", func(uintptr) {
			if !done {
				done = true
				selected = true
			}
		})
		defer g.Disconnect(menu, cancel)
		defer g.Disconnect(menu, finish)
		popup(menu, window, &rect, 1, 1, ev)
		for !done {
			iteration()
		}
		return selected
	}
	b.predefined = func(p muda.PredefinedMenuItemType) {
		if keys := edit[p.Kind]; keys != "" {
			sendKeys(keys)
			return
		}
		m := p.About
		if m == nil {
			return
		}
		w := g.RefSink(dialog())
		defer g.Unref(w)
		defer b.destroy(w)
		modal(w, 1)
		resizable(w, 0)
		if m.Name != nil {
			program_name(w, *m.Name)
		}
		if v, ok := m.FullVersion(); ok {
			version(w, v)
		}
		if m.Comments != nil {
			comments(w, *m.Comments)
		}
		if m.Copyright != nil {
			copyright(w, *m.Copyright)
		}
		if m.License != nil {
			license(w, *m.License)
		}
		if m.Website != nil {
			website(w, *m.Website)
		}
		if m.WebsiteLabel != nil {
			website_label(w, *m.WebsiteLabel)
		}
		if m.Authors != nil {
			list := make([]*byte, len(m.Authors)+1)
			for i, v := range m.Authors {
				buf := append([]byte(v), 0)
				list[i] = &buf[0]
			}
			authors(w, &list[0])
			runtime.KeepAlive(list)
		}
		if m.Icon != nil {
			if rgba, ok := m.Icon.RGBA(); ok {
				if p, e := b.pixbuf(rgba, false); e == nil {
					logo(w, p)
					g.Unref(p)
				}
			}
		}
		run(w)
	}
	return b, nil
})

func sawItem(r *instance) bool {
	for _, i := range r.item.instances {
		if i == r {
			return true
		}
	}
	return false
}

var xdo = sync.OnceValue(func() func(string) {
	var open func(uintptr) uintptr
	var close func(uintptr)
	var send func(uintptr, uintptr, string, uint32) int32
	if gobject.Bind("libxdo.so.3", map[string]any{"xdo_new": &open, "xdo_free": &close, "xdo_send_keysequence_window": &send}) != nil {
		return func(string) {}
	}
	return func(s string) {
		if p := open(0); p != 0 {
			defer close(p)
			send(p, 0, s, 0)
		}
	}
})

func sendKeys(keys string) { xdo()(keys) }
