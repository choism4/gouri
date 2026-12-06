package core

import (
	"context"
	"encoding/json"
	"io/fs"
)

// InvokeHandler processes an IPC command invoked from the webview frontend.
type InvokeHandler func(ctx context.Context, payload json.RawMessage) (any, error)

// App is the top-level Gouri desktop application lifecycle and IPC surface.
type App interface {
	Configure(cfg Config) error
	Bind(command string, handler InvokeHandler)
	BindStruct(receiver any) error
	Emit(event string, payload any) error
	CreateWindow(opts WindowOptions) (Window, error)
	Run() error
	Quit()
}

// Window represents a native OS window hosting a webview instance.
type Window interface {
	ID() string
	SetTitle(title string)
	SetSize(width, height int)
	Eval(js string) error
	LoadURL(url string) error
	Close() error
}

// AssetProvider serves static frontend assets for the custom protocol handler.
type AssetProvider interface {
	ServeAsset(path string) (data []byte, mimeType string, err error)
}

// FSAssetProvider extends AssetProvider with access to the underlying fs.FS.
type FSAssetProvider interface {
	AssetProvider
	FS() fs.FS
}
