package tauricmd

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

func TestAuthorizedScopes(t *testing.T) {
	var r acl.Resolved
	if err := json.Unmarshal([]byte(`{"command_scope":{"4":{"allow":[{"id":4}],"deny":[{"id":6}]},"7":{"allow":[{"id":6}]}},"global_scope":{"__app-acl__":{"allow":[{"id":8}]},"reader":{"allow":[{"id":9}]}}}`), &r); err != nil {
		t.Fatal(err)
	}
	a, err := port.NewRuntimeAuthority(nil, &r, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	x, y := uint64(4), uint64(7)
	ctx := port.WithResolvedScopes(context.Background(), []acl.ResolvedCommand{{ScopeID: &x}, {}, {ScopeID: &y}})
	x = 91
	raw, err := a.CommandScopeValues(ctx)
	if err != nil {
		t.Fatal(err)
	}
	type entry struct {
		ID uint32 `json:"id"`
	}
	scope, err := decodeScope[entry](raw)
	if err != nil || !slices.Equal(scope.Allow, []entry{{4}, {6}}) || !slices.Equal(scope.Deny, []entry{{6}}) {
		t.Fatalf("%+v %v", scope, err)
	}
	for id, want := range map[uint32]bool{4: true, 6: false, 8: false} {
		if scope.Matches(func(e entry) bool { return e.ID == id }) != want {
			t.Fatal(id)
		}
	}
	if _, err = decodeScope[string](raw); err == nil {
		t.Fatal("invalid scope object accepted")
	}
	raw.Allow[0] = acl.Value{}
	again, err := a.CommandScopeValues(ctx)
	if err != nil || again.Allow[0].Kind == raw.Allow[0].Kind {
		t.Fatal("mutation of earlier argument affected later commands")
	}
	for plugin, id := range map[string]uint32{"": 8, "reader": 9} {
		objects, err := decodeScope[entry](a.GlobalScopeValues(plugin))
		if err != nil || !slices.Equal(objects.Allow, []entry{{id}}) || objects.Deny == nil {
			t.Fatalf("owner %q got %+v %v", plugin, objects, err)
		}
	}
	empty, err := decodeScope[entry](a.GlobalScopeValues("missing"))
	if err != nil || empty.Allow == nil || !empty.Matches(func(entry) bool { return false }) {
		t.Fatal("empty scope", empty, err)
	}
	stale := port.WithResolvedScopes(context.Background(), []acl.ResolvedCommand{{ScopeID: &x}})
	if _, err = a.CommandScopeValues(stale); err == nil {
		t.Fatal("unrecognized scope ID accepted")
	}
	if _, err = CommandScopeFromContext[entry](context.Background()); err == nil {
		t.Fatal("unbound command")
	}
	expired, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = GlobalScopeFromContext[entry](expired, ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
