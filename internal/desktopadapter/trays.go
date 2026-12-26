// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import (
	"bytes"
	"errors"
	"fmt"
	stdimage "image"
	"image/draw"
	_ "image/gif"  // formats that the current backends take
	_ "image/jpeg" // and the port does not
	_ "image/png"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/pkg/plugin/menu"
	"github.com/choism4/gouri/pkg/plugin/tray"
)

// Trays is the backend of pkg/plugin/tray on the tray icons of the port. Put it into Options.Trays; it needs
// Options.Menus. A page can also make tray icons of its own with @tauri-apps/api, which the port answers. It
// finds the public ones by their id, as those that a Tauri application makes. All fields belong to the owner thread.
type Trays struct {
	menus *Menus
	icons map[uintptr]*nativeTray
}

type nativeTray struct {
	id        string // on the port
	send      func(tauri.TrayIconEvent)
	installed func(*menu.Menu)
	port      *tauri.TrayIcon
	menu      *nativeMenu // its own, so the tray icon keeps it when the public menu is destroyed
}

func (t *Trays) init(m *Menus) { t.menus, t.icons = m, map[uintptr]*nativeTray{} }

func (t *Trays) do(fn func() error) error {
	if t.menus == nil {
		return ErrNoApplication
	}
	return t.menus.do(fn)
}

// Create makes the tray icon. Both callbacks run on the owner thread, in order.
// installed publishes each successful menu change before the caller wakes.
func (t *Trays) Create(icon *tray.TrayIcon, events func(tray.Event), installed func(*menu.Menu)) (handle uintptr, err error) {
	if icon == nil {
		return 0, errors.New("tray icon must not be nil")
	}
	err = t.do(func() error {
		img, err := trayImage(icon.Icon())
		if err != nil {
			return err
		}
		id := icon.ID()
		if other := t.menus.handle.TrayByID(id); other != nil { // Tauri has one icon for an id
			other.Close()
			id = t.menus.id()
		}
		n := &nativeTray{id: id, installed: installed, send: func(e tauri.TrayIconEvent) { events(trayEvent(icon.ID(), e)) }}
		if n.menu, err = t.menu(icon.Menu()); err != nil {
			return fmt.Errorf("attach tray menu: %w", err)
		}
		b := tauri.NewTrayIconBuilderWithID(id).
			IconAsTemplate(icon.IsIconAsTemplate()).ShowMenuOnLeftClick(icon.ShowMenuOnLeftClick())
		if img != nil {
			b.Icon(*img)
		}
		if title := icon.Title(); title != "" {
			b.Title(title)
		}
		if tooltip := icon.Tooltip(); tooltip != "" {
			b.Tooltip(tooltip)
		}
		if n.menu != nil {
			b.Menu(n.menu.port)
		}
		if n.port, err = b.Build(t.menus.handle); err != nil {
			t.free(n.menu)
			return err
		}
		if !icon.IsVisible() {
			if err := n.port.SetVisible(false); err != nil {
				t.close(n)
				return err
			}
		}
		t.menus.last++
		handle = uintptr(t.menus.last)
		t.icons[handle] = n
		return nil
	})
	return handle, err
}

// event gets the events of every tray icon. One that is still on its way when its icon goes is lost.
func (t *Trays) event(e tauri.TrayIconEvent) {
	for _, n := range t.icons {
		if n.id == e.ID {
			n.send(e)
			return
		}
	}
	// A page made it, and its channel has the event. This is for one that listens as pkg/plugin/tray says.
	t.menus.tell(tray.EventTrayEvent, trayEvent(e.ID, e))
}

func trayEvent(id string, e tauri.TrayIconEvent) tray.Event {
	place, _ := e.Rect.Position.(dpi.PhysicalPosition)
	size, _ := e.Rect.Size.(dpi.PhysicalSize)
	event := tray.Event{
		ID: id, Type: tray.EventType(e.Type),
		Position: &tray.Position{X: e.Position.X, Y: e.Position.Y},
		Rect:     &tray.Rect{Position: tray.Position{X: float64(place.X), Y: float64(place.Y)}, Size: tray.Size{Width: float64(size.Width), Height: float64(size.Height)}},
	}
	if e.Type == tauri.TrayIconEventClick || e.Type == tauri.TrayIconEventDoubleClick {
		event.Button = e.Button.String()
	}
	if e.Type == tauri.TrayIconEventClick {
		event.ButtonState = e.ButtonState.String()
	}
	return event
}

// menu makes the native menu of a tray icon, nil for none.
func (t *Trays) menu(p *menu.Menu) (*nativeMenu, error) {
	if p == nil {
		return nil, nil
	}
	// From here on the public menu tells its backend about each change.
	if _, err := p.NativeHandle(); err != nil {
		return nil, err
	}
	n, err := t.menus.make(p)
	if err != nil {
		return nil, err
	}
	t.menus.kept[n] = true
	return n, nil
}

func (t *Trays) free(n *nativeMenu) {
	if n != nil {
		delete(t.menus.kept, n)
		t.menus.close(n)
	}
}

func (t *Trays) close(n *nativeTray) {
	// The port has an owner of its own in its table.
	if other := t.menus.handle.RemoveTrayByID(n.id); other != nil {
		other.Close()
	}
	n.port.Close()
	t.free(n.menu)
	n.menu = nil
}

// end releases what is left, before the menus go.
func (t *Trays) end() {
	for _, n := range t.icons {
		t.close(n)
	}
	t.icons = nil
}

func (t *Trays) with(handle uintptr, fn func(*nativeTray) error) error {
	return t.do(func() error {
		n := t.icons[handle]
		if n == nil {
			return fmt.Errorf("tray icon handle %d is not registered", handle)
		}
		return fn(n)
	})
}

func (t *Trays) SetTitle(handle uintptr, title string) error {
	return t.with(handle, func(n *nativeTray) error { return n.port.SetTitle(&title) })
}

func (t *Trays) SetTooltip(handle uintptr, tooltip string) error {
	return t.with(handle, func(n *nativeTray) error { return n.port.SetTooltip(&tooltip) })
}

func (t *Trays) SetIcon(handle uintptr, data []byte, template bool) error {
	return t.with(handle, func(n *nativeTray) error {
		img, err := trayImage(data)
		if err != nil {
			return err
		}
		return n.port.SetIconWithAsTemplate(img, template)
	})
}

func (t *Trays) SetIconAsTemplate(handle uintptr, template bool) error {
	return t.with(handle, func(n *nativeTray) error { return n.port.SetIconAsTemplate(template) })
}

// SetShowMenuOnLeftClick is for the port, which decides about the menu itself.
func (t *Trays) SetShowMenuOnLeftClick(handle uintptr, enable bool) error {
	return t.with(handle, func(n *nativeTray) error { return n.port.SetShowMenuOnLeftClick(enable) })
}

func (t *Trays) SetMenu(handle uintptr, p *menu.Menu) error {
	return t.with(handle, func(n *nativeTray) error {
		next, err := t.menu(p)
		if err != nil {
			return err
		}
		if next != nil {
			err = n.port.SetMenu(next.port)
		} else {
			err = n.port.SetMenu(nil)
			if err == nil && n.menu != nil && t.menus.app.effectiveGOOS() == "linux" {
				// The indicator keeps the menu that it has.
				err = t.menus.fill(n.menu, n.menu.port, &n.menu.nodes, nil)
			}
		}
		if err != nil {
			t.free(next)
			return err
		}
		t.free(n.menu)
		n.menu = next
		if n.installed != nil {
			n.installed(p)
		}
		return nil
	})
}

func (t *Trays) SetVisible(handle uintptr, visible bool) error {
	return t.with(handle, func(n *nativeTray) error { return n.port.SetVisible(visible) })
}

// Remove takes the tray icon away, also from inside its own events. The end of the application has done it
// already.
func (t *Trays) Remove(handle uintptr) error {
	err := t.do(func() error {
		if n := t.icons[handle]; n != nil {
			delete(t.icons, handle)
			t.close(n)
		}
		return nil
	})
	if errors.Is(err, ErrStopped) || errors.Is(err, ErrNoApplication) {
		return nil
	}
	return err
}

// trayImage reads an image. Without one it is what the system had so far for a tray icon without an image.
func trayImage(data []byte) (*image.Image, error) {
	if len(data) == 0 {
		return stockTrayImage()
	}
	img, _, err := stdimage.Decode(bytes.NewReader(data))
	if err != nil {
		png, ok := nativePNG(data)
		if ok {
			img, _, err = stdimage.Decode(bytes.NewReader(png))
		}
		if err != nil {
			return nil, fmt.Errorf("tray icon: decode image: %w", err)
		}
	}
	size := img.Bounds()
	rgba := stdimage.NewNRGBA(stdimage.Rect(0, 0, size.Dx(), size.Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, size.Min, draw.Src)
	out := image.NewOwned(rgba.Pix, uint32(size.Dx()), uint32(size.Dy()))
	return &out, nil
}
