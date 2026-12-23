package menu

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func dispatchMenuParity(r *ipc.Router, cmd, payload string) (any, error) {
	resp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "menu-parity",
		Cmd:  cmd,
		Args: json.RawMessage(payload),
	})
	if !resp.OK {
		return nil, errors.New(resp.Error)
	}
	return resp.Data, nil
}

func TestMenuIconKindAndRemoveAt(t *testing.T) {
	p := NewPlugin(WithBackend(&mockBackend{}))
	r := ipc.NewRouter()
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}

	iconRes, err := dispatchMenuParity(r, CmdNew, `{"kind":"Icon","options":{"id":"ic1","text":"Icon Item"}}`)
	if err != nil {
		t.Fatalf("new Icon item: %v", err)
	}
	iconTup := iconRes.([]any)
	menuRes, err := dispatchMenuParity(r, CmdNew, `{"kind":"Menu","options":{"items":[[`+jsonUint(iconTup[0])+`,"Icon"],{"id":"inline-ic","text":"Inline","icon":"Add"}]}}`)
	if err != nil {
		t.Fatalf("new Menu: %v", err)
	}
	menuRID := menuRes.([]any)[0].(uint64)

	itemsRes, err := dispatchMenuParity(r, CmdItems, `{"rid":`+jsonUint(menuRID)+`,"kind":"Menu"}`)
	if err != nil {
		t.Fatalf("items: %v", err)
	}
	items := itemsRes.([][]any)
	if len(items) != 2 || items[0][2] != "Icon" || items[1][2] != "Icon" {
		t.Fatalf("items = %#v, want two Icon items", items)
	}

	removed, err := dispatchMenuParity(r, CmdRemoveAt, `{"rid":`+jsonUint(menuRID)+`,"kind":"Menu","position":0}`)
	if err != nil {
		t.Fatalf("remove_at(0): %v", err)
	}
	remTup := removed.([]any)
	if remTup[1] != "ic1" || remTup[2] != "Icon" {
		t.Fatalf("remove_at(0) = %#v, want id=ic1 kind=Icon", remTup)
	}

	oob, err := dispatchMenuParity(r, CmdRemoveAt, `{"rid":`+jsonUint(menuRID)+`,"kind":"Menu","position":99}`)
	if err != nil {
		t.Fatalf("remove_at(99): %v", err)
	}
	if oob != nil {
		t.Fatalf("remove_at(99) = %#v, want nil", oob)
	}
}

func jsonUint(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
