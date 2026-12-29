package tauricmd

import (
	"context"
	"slices"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

func TestChannelArgumentLifetime(t *testing.T) {
	var scripts []string
	sender := ipc.ChannelSenderFunc(func(js string) error {
		scripts = append(scripts, js)
		return nil
	})
	guard := ipc.RuntimeGuard{Origins: []string{"tauri://localhost"}}
	native := guard.Context(context.Background(), ipc.PageCall{Window: "main", Origin: "tauri://localhost"})
	args := NewArgs("watch", []byte(`{"a":"__CHANNEL__:1","b":"__CHANNEL__:2","c":"__CHANNEL__:3","d":"__CHANNEL__:1"}`))
	ctx, finish := args.TrackChannels(ipc.WithChannelSender(native, sender))
	var token string
	for _, key := range []string{"a", "b", "c", "d"} {
		if err := args.DecodeChannel(key, &token); err != nil {
			t.Fatal(err)
		}
	}
	// Taking one of two identical IDs leaves the other pending.
	id, err := TakeChannelID(ctx, token)
	if err != nil || id != 1 {
		t.Fatal(id, err)
	}
	stream := ipc.NewTauriChannel[string](id, sender)
	finish()
	finish()
	if err := stream.Send("late"); err != nil {
		t.Fatal(err)
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	one, _ := ipc.FormatChannelEndJS(1, 0)
	two, _ := ipc.FormatChannelEndJS(2, 0)
	three, _ := ipc.FormatChannelEndJS(3, 0)
	message, _ := ipc.FormatChannelMessageJS(1, 0, "late")
	last, _ := ipc.FormatChannelEndJS(1, 1)
	if !slices.Equal(scripts, []string{one, three, two, message, last}) {
		t.Fatal(scripts)
	}
}

func TestChannelArgumentWithoutNativeCaller(t *testing.T) {
	page := ipc.WithWindowLabel(context.Background(), "main")
	sender := ipc.ChannelSenderFunc(func(js string) error {
		t.Fatalf("unexpected callback %s", js)
		return nil
	})
	args := NewArgs("watch", []byte(`{"a":"__CHANNEL__:2"}`))
	_, finish := args.TrackChannels(ipc.WithChannelSender(page, sender))
	defer finish()
	var token string
	if err := args.DecodeChannel("a", &token); err != nil {
		t.Fatal(err)
	}
}

func TestJavaScriptChannelID(t *testing.T) {
	id := JavaScriptChannelID(2)
	for _, tc := range []struct{ json, want string }{
		{`null`, "invalid type: null, expected a string"},
		{`{}`, "invalid type: map, expected a string"},
		{`"__CHANNEL__:4294967296"`, "invalid channel value `__CHANNEL__:4294967296`, expected a string in the `__CHANNEL__:ID` format"},
	} {
		if err := id.UnmarshalJSON([]byte(tc.json)); err == nil || err.Error() != tc.want || id != 2 {
			t.Errorf("decode %s: %v, id %v", tc.json, err, id)
		}
	}
	if err := id.UnmarshalJSON([]byte(`"__CHANNEL__:+0042"`)); err != nil || id != 42 {
		t.Fatal(id, err)
	}
	if data, err := id.MarshalJSON(); err != nil || string(data) != `"__CHANNEL__:42"` {
		t.Fatal(string(data), err)
	}
	if _, err := id.ChannelOn(context.Background()); err == nil {
		t.Fatal("opened a callback without a native caller")
	}
}
