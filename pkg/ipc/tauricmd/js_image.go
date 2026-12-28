package tauricmd

import (
	"errors"
	"fmt"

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
