package tauricmd

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	"github.com/choism4/gouri/pkg/ipc"
)

type imageDocument struct {
	ipc.ChannelSender
	table   *resources.ResourceTable
	decoder image.Decoder
}

func (d *imageDocument) ResolveCommandImage(input image.JsImage) (*image.Image, error) {
	return d.decoder.IntoImg(input, d.table)
}

func TestJSImageResolve(t *testing.T) {
	table := resources.NewTable()
	doc := &imageDocument{table: table, decoder: image.NoFormats}
	ctx := ipc.WithChannelSender(t.Context(), doc)
	raw := []byte{1, 24, 93, 4}
	img := image.NewOwned(raw, 1, 1)
	id := table.Add(&img)
	arg := JSImage{Kind: JSImageResource, Resource: id}
	value, err := arg.Resolve(ctx)
	if err != nil || value.Width != 1 || value.Height != 1 || !bytes.Equal(value.RGBA, raw) {
		t.Fatalf("resource: %+v %v", value, err)
	}
	value.RGBA[0] = 99
	if img.RGBA()[0] != 1 {
		t.Fatal("mutated the page's image")
	}
	other := ipc.WithChannelSender(t.Context(), &imageDocument{table: resources.NewTable()})
	for _, outside := range []context.Context{other, t.Context()} {
		if _, err := arg.Resolve(outside); err == nil {
			t.Fatal("read a resource outside the invoking webview")
		}
	}
	if err := table.Close(id); err != nil {
		t.Fatal(err)
	}
	if _, err := arg.Resolve(ctx); err == nil || err.Error() != (&resources.BadResourceIdError{ID: id}).Error() {
		t.Fatalf("closed: %v", err)
	}
	if value.RGBA[0] != 99 {
		t.Fatal("close changed a snapshot")
	}
	for _, input := range []JSImage{{Kind: JSImagePath, Path: "example.png"}, {Kind: JSImageBytes, Bytes: raw}} {
		if _, err := input.Resolve(ctx); err == nil {
			t.Fatalf("loaded %v with decoders disabled", input.Kind)
		}
	}
	pixels := JSImage{Kind: JSImageRGBA, RGBA: raw, Width: 1, Height: 1}
	direct, err := pixels.Resolve(t.Context())
	if err != nil || !bytes.Equal(direct.RGBA, raw) {
		t.Fatalf("pixels: %+v %v", direct, err)
	}
	direct.RGBA[0] = 18
	if raw[0] != 1 {
		t.Fatal("resolution shared the argument's raw bytes")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := pixels.Resolve(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
}
