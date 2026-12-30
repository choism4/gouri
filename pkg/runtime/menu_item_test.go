//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"
	"testing"
)

func TestMenuItemBuilderOwner(t *testing.T) {
	if item, err := NewMenuItemBuilder("Open").Enabled(false).ID("open").Build(nil); item != nil || !errors.Is(err, errMenuOwner) {
		t.Fatal(item, err)
	}
	if item, err := NewCheckMenuItemBuilder("Active").Enabled(true).Checked(false).Build(struct{}{}); item != nil || !errors.Is(err, errMenuOwner) {
		t.Fatal(item, err)
	}
	initial := NewIconMenuItemBuilder("Add").Enabled(false).NativeIcon("Add")
	for _, invalid := range []IconMenuItemBuilder{initial.NativeIcon("Unsupported"), initial.Icon(nil)} {
		if item, err := invalid.Build(nil); item != nil || err == nil || errors.Is(err, errMenuOwner) {
			t.Fatal(item, err)
		}
		if item, err := invalid.NativeIcon("Add").Build(nil); item != nil || !errors.Is(err, errMenuOwner) {
			t.Fatal(item, err)
		}
	}
	if item, err := initial.Build(nil); item != nil || !errors.Is(err, errMenuOwner) {
		t.Fatal(item, err)
	}
}
