package tauricmd

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/pkg/ipc"
)

// JSImage is the input of a tauri::image::JsImage argument. Decoding
// identifies the variant. It neither opens files nor resolves resources.
type JSImage image.JsImage
type JSImageKind = image.JsImageKind

const (
	JSImagePath     = image.JsImagePath
	JSImageBytes    = image.JsImageBytes
	JSImageResource = image.JsImageResource
	JSImageRGBA     = image.JsImageRGBA
)

func (i *JSImage) UnmarshalJSON(data []byte) error { return Unmarshal(data, i) }
func (i *JSImage) UnmarshalTauriValue(input Value) error {
	v, err := (Enum{Name: "JsImage"}).UntaggedValue(input)
	if err != nil {
		return err
	}
	var out JSImage
	switch {
	case v.Newtype(Field{Dest: &out.Path, Integer: "PathBuf"}) == nil:
		out.Kind = JSImagePath
	case v.Newtype(Field{Dest: &out.Bytes}) == nil:
		out.Kind = JSImageBytes
	case v.Newtype(Field{Dest: &out.Resource}) == nil:
		out.Kind = JSImageResource
	case v.Struct("Rgba", Field{Name: "rgba", Dest: &out.RGBA}, Field{Name: "width", Dest: &out.Width}, Field{Name: "height", Dest: &out.Height}) == nil:
		out.Kind = JSImageRGBA
	default:
		return errors.New("data did not match any variant of untagged enum JsImage")
	}
	*i = out
	return nil
}

// MarshalJSON reconstructs the frontend input shape, including numeric
// byte arrays in both the encoded image and raw pixel variants.
func (i JSImage) MarshalJSON() ([]byte, error) {
	switch i.Kind {
	case JSImagePath:
		return ipc.MarshalTauriJSON(i.Path)
	case JSImageBytes:
		return Bytes(i.Bytes).MarshalJSON()
	case JSImageResource:
		return ipc.MarshalTauriJSON(i.Resource)
	case JSImageRGBA:
		return ipc.MarshalTauriJSON(struct {
			RGBA   Bytes  `json:"rgba"`
			Width  uint32 `json:"width"`
			Height uint32 `json:"height"`
		}{i.RGBA, i.Width, i.Height})
	default:
		return nil, fmt.Errorf("unknown JsImage variant %d", i.Kind)
	}
}

// Image contains a snapshot of the decoded, row-major RGBA pixels.
// A command can edit or retain the bytes without modifying an image
// that the page or another command still owns.
type Image struct {
	RGBA   Bytes  `json:"rgba"`
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}

// Resolve mirrors JsImage::into_img for the invoking webview. A path
// reads a local file when a decoder is enabled. Check paths against the
// application's own policy before calling Resolve on JSImagePath.
func (i JSImage) Resolve(ctx context.Context) (Image, error) {
	if err := ctx.Err(); err != nil {
		return Image{}, err
	}
	var img *image.Image
	var err error
	if doc, ok := ipc.ChannelSenderFromContext(ctx).(interface {
		ResolveCommandImage(image.JsImage) (*image.Image, error)
	}); ok {
		img, err = doc.ResolveCommandImage(image.JsImage(i))
	} else {
		// An independent router has neither enabled Cargo decoders
		// nor a webview resource table. Raw pixels need neither.
		img, err = image.NoFormats.IntoImg(image.JsImage(i), nil)
	}
	if err != nil {
		return Image{}, err
	}
	pixels := img.RGBA()
	// A decoder allocates a new buffer. Only resource IDs and raw
	// pixels refer to bytes still owned by a caller.
	if i.Kind == JSImageResource || i.Kind == JSImageRGBA {
		pixels = slices.Clone(pixels)
	}
	return Image{RGBA: pixels, Width: img.Width(), Height: img.Height()}, nil
}
