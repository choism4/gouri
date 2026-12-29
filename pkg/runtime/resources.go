//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"
	"reflect"

	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/resources"
)

// ResourceID is the unsigned identifier passed to the JavaScript
// Resource constructor. Each owner has an independent ID space.
type ResourceID = resources.ResourceId
type ResourceEntry = resources.ResourceEntry
type BadResourceIDError = resources.BadResourceIdError

// Resource implements Tauri's explicit close hook. Close is called after
// the entry has been removed. To customize the name shown by Names, also
// implement ResourceName() string. Synchronize access to mutable values.
type Resource interface{ Close() }

// ResourceTable is a handle to an existing native resource table. Copies
// share the same table with the frontend and the native plugins.
type ResourceTable struct{ table *resources.ResourceTable }

// ResourcesFor returns the table belonging to a running application,
// Window, Webview or WebviewWindow. A WebviewWindow shares the table of
// its webview. An invalid handle never falls back to another owner.
func ResourcesFor(source any) (*ResourceTable, error) {
	m := desktopManager(source)
	if m == nil || m.ResourcesTable() == nil {
		return nil, errors.New("resources: missing desktop owner")
	}
	return &ResourceTable{table: m.ResourcesTable()}, nil
}

// A registration is distinct even when the same value is added twice.
// Holding it across a comparison keeps the identity stable for Take.
type resourceRegistration struct {
	Resource
	name string
}

func (r *resourceRegistration) ResourceName() string { return r.name }

// Dropping a table in Tauri does not synthesize Resource::close. Give
// applications a separate hook to release native handles on owner teardown.
func (r *resourceRegistration) DropResource() {
	if d, ok := r.Resource.(interface{ DropResource() }); ok {
		d.DropResource()
	}
}

func registerResource(r Resource) resources.Resource {
	// The native image plugin downcasts the table entry to *image.Image.
	// Give each registration its own identity while sharing immutable pixels.
	if img, ok := r.(*Image); ok && img != nil {
		v := img.native
		return &v
	}
	if held, native := cloneMenuResource(r); native {
		if held == nil {
			panic("resources: closed menu handle")
		}
		return held
	}
	if r == nil {
		panic("resources: nil resource")
	}
	var name string
	if named, ok := r.(interface{ ResourceName() string }); ok {
		name = named.ResourceName()
	}
	if name == "" {
		name = reflect.TypeOf(r).String()
	}
	return &resourceRegistration{r, name}
}

// Add returns a fresh ID. Return it from a command to construct a
// JavaScript Resource that closes this registration. Menu handles keep
// an independent owner in the table. Close the original handle as usual.
func (t *ResourceTable) Add(value Resource) ResourceID { return t.table.Add(registerResource(value)) }
func (t *ResourceTable) Has(id ResourceID) bool        { return t.table.Has(id) }
func (t *ResourceTable) Names() []ResourceEntry        { return t.table.Names() }

// Replace preserves the ID without invoking a Go resource's close hook.
// Release only the table's reference to any displaced native menu.
func (t *ResourceTable) Replace(id ResourceID, value Resource) error {
	next := registerResource(value)
	old, err := t.table.Exchange(id, next)
	if err != nil {
		if isMenuResource(next) {
			next.Close()
		}
		return err
	}
	if isMenuResource(old) {
		old.Close()
	}
	return nil
}

// Close removes the ID and invokes the close hook exactly once.
func (t *ResourceTable) Close(id ResourceID) error { return t.table.Close(id) }

// GetResource reads a Go registration, image or native menu resource
// without removing it. Close the returned menu or item when done.
// An unknown ID and a wrong type have the same error, as in Tauri.
func GetResource[T Resource](t *ResourceTable, id ResourceID) (T, error) {
	value, entry, err := lookupResource[T](t, id)
	if copy, menu := cloneMenuResource(entry); menu {
		if copy == nil {
			var zero T
			return zero, &BadResourceIDError{ID: id}
		}
		return copy.(T), nil
	}
	return value, err
}

// TakeResource transfers a Go registration to the caller without closing
// it. A type mismatch leaves the entry in the table.
func TakeResource[T Resource](t *ResourceTable, id ResourceID) (T, error) {
	for {
		value, entry, err := lookupResource[T](t, id)
		if err != nil || resources.SwapIf(t.table, id, entry, nil) {
			return value, err
		}
		// The ID was replaced or closed after the lookup. Check its type again.
	}
}

func lookupResource[T Resource](t *ResourceTable, id ResourceID) (T, resources.Resource, error) {
	var zero T
	if t == nil || t.table == nil {
		return zero, nil, &BadResourceIDError{ID: id}
	}
	entry, err := t.table.GetAny(id)
	if err != nil {
		return zero, nil, err
	}
	var resource Resource
	switch item := entry.(type) {
	case *resourceRegistration:
		resource = item.Resource
	case *image.Image:
		resource = &Image{*item}
	default:
		if isMenuResource(entry) {
			resource = entry
		}
	}
	value, ok := resource.(T)
	if !ok {
		return zero, nil, &BadResourceIDError{ID: id}
	}
	return value, entry, nil
}
