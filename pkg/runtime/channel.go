//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import "github.com/choism4/gouri/internal/port/tauri/ipc"

// InvokeResponseBody is the encoded channel payload before JavaScript delivery.
// JSON holds the serialized text. Raw holds an independent copy of binary data.
type InvokeResponseBody = ipc.InvokeResponseBody
type InvokeResponseBodyKind = ipc.InvokeResponseBodyKind

const (
	InvokeResponseBodyJSON = ipc.InvokeResponseBodyJSON
	InvokeResponseBodyRaw  = ipc.InvokeResponseBodyRaw
)

// ChannelInterceptor can consume one outgoing Tauri channel message. Returning
// true skips normal delivery. Its index is already assigned and still counts
// towards the end marker. A replacement transport must preserve ordering.
type ChannelInterceptor func(view Webview, callback uint32, index int, body InvokeResponseBody) bool

// WithChannelInterceptor replaces the previous channel interceptor. The hook
// runs on the sending goroutine for both inline and queued messages. Separate
// senders may call it concurrently. The channel's end marker bypasses the hook.
func WithChannelInterceptor(fn ChannelInterceptor) AppOption {
	return func(o *AppOptions) { o.ChannelInterceptor = fn }
}
