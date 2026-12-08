package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// ImagePluginName is the identifier of the built-in image plugin.
	ImagePluginName = "image"
	// CmdImageNew is plugin:image|new {rgba, width, height} → rid.
	CmdImageNew = "plugin:image|new"
	// CmdImageFromBytes is plugin:image|from_bytes {bytes} → rid.
	CmdImageFromBytes = "plugin:image|from_bytes"
	// CmdImageFromPath is plugin:image|from_path {path} → rid.
	CmdImageFromPath = "plugin:image|from_path"
	// CmdImageRGBA is plugin:image|rgba {rid} → the RGBA bytes.
	CmdImageRGBA = "plugin:image|rgba"
	// CmdImageSize is plugin:image|size {rid} → {width, height}.
	CmdImageSize = "plugin:image|size"
)

// Image is Tauri's tauri::image::Image: 8-bit RGBA pixels, row-major and not
// premultiplied, with their size.
type Image struct {
	RGBA   []byte
	Width  uint32
	Height uint32
}

// ImageSize is the result of plugin:image|size.
type ImageSize struct {
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}

// ImagePlugin serves the @tauri-apps/api/image commands. Images live in the
// calling webview's ResourceTable.
type ImagePlugin struct {
	table *ResourceTable
}

// NewImagePlugin returns the image plugin over table.
func NewImagePlugin(table *ResourceTable) *ImagePlugin {
	if table == nil {
		table = NewResourceTable()
	}
	return &ImagePlugin{table: table}
}

// Name returns "image".
func (p *ImagePlugin) Name() string { return ImagePluginName }

// Register binds the plugin:image commands onto app.
func (p *ImagePlugin) Register(app core.App) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	if wc, ok := app.(interface{ WindowExists(string) bool }); ok {
		p.table.setWindowExists(wc.WindowExists)
	}
	return p.registerOn(app)
}

// RegisterOnRouter binds the plugin:image commands onto r.
func (p *ImagePlugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	return p.registerOn(r)
}

func (p *ImagePlugin) registerOn(b CommandBinder) error {
	b.Bind(CmdImageNew, p.handleNew)
	b.Bind(CmdImageFromBytes, p.handleFromBytes)
	b.Bind(CmdImageFromPath, p.handleFromPath)
	b.Bind(CmdImageRGBA, p.handleRGBA)
	b.Bind(CmdImageSize, p.handleSize)
	return nil
}

func (p *ImagePlugin) handleNew(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RGBA   *byteSeq `json:"rgba"`
		Width  *uint32  `json:"width"`
		Height *uint32  `json:"height"`
	}
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "image new: %v", err)
	}
	if args.RGBA == nil || args.Width == nil || args.Height == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "image new requires \"rgba\", \"width\" and \"height\"")
	}
	// Like Image::new_owned, the buffer is taken as given, but a size whose
	// RGBA pixels would exceed MaxImageAlloc is refused: code that later
	// allocates width*height*4 (tray and menu icons) must not be steered
	// into a huge allocation.
	if err := CheckRGBASize(*args.Width, *args.Height); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "failed to process image: %v", err)
	}
	img := &Image{RGBA: []byte(*args.RGBA), Width: *args.Width, Height: *args.Height}
	return p.table.Add(callerWebviewLabel(ctx), img), nil
}

func (p *ImagePlugin) handleFromBytes(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Bytes *byteSeq `json:"bytes"`
	}
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "image from_bytes: %v", err)
	}
	if args.Bytes == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "image from_bytes requires \"bytes\"")
	}
	img, err := DecodeImage(*args.Bytes)
	if err != nil {
		return nil, codedErr(ErrCodeInvalidArgs, err.Error())
	}
	return p.table.Add(callerWebviewLabel(ctx), img), nil
}

func (p *ImagePlugin) handleFromPath(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Path *string `json:"path"`
	}
	if err := json.Unmarshal(payload, &args); err != nil || args.Path == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "image from_path requires a string \"path\"")
	}
	img, err := ImageFromPath(*args.Path)
	if err != nil {
		return nil, err
	}
	return p.table.Add(callerWebviewLabel(ctx), img), nil
}

func (p *ImagePlugin) image(ctx context.Context, payload json.RawMessage) (*Image, error) {
	var args struct {
		RID *ResourceID `json:"rid"`
	}
	if err := json.Unmarshal(payload, &args); err != nil || args.RID == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "image command requires a numeric \"rid\"")
	}
	return p.table.Image(callerWebviewLabel(ctx), *args.RID)
}

func (p *ImagePlugin) handleRGBA(ctx context.Context, payload json.RawMessage) (any, error) {
	img, err := p.image(ctx, payload)
	if err != nil {
		return nil, err
	}
	return ipc.BinaryResponse(img.RGBA), nil
}

func (p *ImagePlugin) handleSize(ctx context.Context, payload json.RawMessage) (any, error) {
	img, err := p.image(ctx, payload)
	if err != nil {
		return nil, err
	}
	return ImageSize{Width: img.Width, Height: img.Height}, nil
}

// Image returns the Image stored as rid in label's table. A resource of
// another type is reported as an invalid id, as in Tauri.
func (t *ResourceTable) Image(label string, rid ResourceID) (*Image, error) {
	res, err := t.Get(label, rid)
	if err != nil {
		return nil, err
	}
	img, ok := res.(*Image)
	if !ok {
		return nil, badResourceID(rid)
	}
	return img, nil
}

// ImageFromJS resolves a Tauri JsImage argument (what transformImage sends)
// for the webview label: a number is a resource id in label's table, a string
// is a file path, an array is encoded image bytes, and {rgba, width, height}
// is raw RGBA. It is how commands that take an image (tray and menu icons,
// clipboard writeImage) read it.
func (t *ResourceTable) ImageFromJS(label string, raw json.RawMessage) (*Image, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, codedErr(ErrCodeInvalidArgs, "missing image")
	}
	switch trimmed[0] {
	case '"':
		var path string
		if err := json.Unmarshal(trimmed, &path); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "image path: %v", err)
		}
		return ImageFromPath(path)
	case '[':
		var data byteSeq
		if err := json.Unmarshal(trimmed, &data); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "image bytes: %v", err)
		}
		img, err := DecodeImage(data)
		if err != nil {
			return nil, codedErr(ErrCodeInvalidArgs, err.Error())
		}
		return img, nil
	case '{':
		var rgba struct {
			RGBA   *byteSeq `json:"rgba"`
			Width  *uint32  `json:"width"`
			Height *uint32  `json:"height"`
		}
		if err := json.Unmarshal(trimmed, &rgba); err != nil || rgba.RGBA == nil || rgba.Width == nil || rgba.Height == nil {
			return nil, codedErr(ErrCodeInvalidArgs, "image object must have \"rgba\", \"width\" and \"height\"")
		}
		if err := CheckRGBASize(*rgba.Width, *rgba.Height); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "failed to process image: %v", err)
		}
		return &Image{RGBA: []byte(*rgba.RGBA), Width: *rgba.Width, Height: *rgba.Height}, nil
	default:
		var rid ResourceID
		if err := json.Unmarshal(trimmed, &rid); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "image must be a resource id, path, byte array or {rgba, width, height}: %v", err)
		}
		return t.Image(label, rid)
	}
}

// ImageFromPath reads and decodes the image file at path, like
// Image::from_path.
func ImageFromPath(path string) (*Image, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "%v", err)
	}
	img, err := DecodeImage(data)
	if err != nil {
		return nil, codedErr(ErrCodeInvalidArgs, err.Error())
	}
	return img, nil
}

// byteSeq is a Vec<u8> argument: a JSON array of integers 0..255 (what the
// IPC bridge sends for a Uint8Array, ArrayBuffer or number[]).
type byteSeq []byte

func (b *byteSeq) UnmarshalJSON(data []byte) error {
	// A hand parser: image buffers are large and a []float64 detour would
	// cost eight bytes per pixel channel.
	i, n := 0, len(data)
	skip := func() {
		for i < n && (data[i] == ' ' || data[i] == '\t' || data[i] == '\n' || data[i] == '\r') {
			i++
		}
	}
	skip()
	if i >= n || data[i] != '[' {
		return errors.New("expected an array of bytes")
	}
	i++
	out := make([]byte, 0, n/2)
	skip()
	if i < n && data[i] == ']' {
		i++
	} else {
		for {
			skip()
			start, v := i, 0
			for i < n && data[i] >= '0' && data[i] <= '9' && i-start < 4 {
				v = v*10 + int(data[i]-'0')
				i++
			}
			if i == start || v > 255 || (i < n && data[i] >= '0' && data[i] <= '9') {
				return fmt.Errorf("byte %d is not an integer in 0..255", len(out))
			}
			out = append(out, byte(v))
			skip()
			if i < n && data[i] == ',' {
				i++
				continue
			}
			if i < n && data[i] == ']' {
				i++
				break
			}
			return fmt.Errorf("byte %d is not an integer in 0..255", len(out))
		}
	}
	skip()
	if i != n {
		return errors.New("expected an array of bytes")
	}
	*b = out
	return nil
}
