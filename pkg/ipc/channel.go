package ipc

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// ChannelPrefix is the Tauri v2 / Gouri wire prefix for IPC streaming channel tokens.
const ChannelPrefix = "__CHANNEL__:"

// ChannelSender evaluates JavaScript inside the target webview window.
// Any core.Window satisfies ChannelSender directly.
type ChannelSender interface {
	Eval(js string) error
}

// ChannelSenderFunc adapts a plain function into a ChannelSender.
type ChannelSenderFunc func(js string) error

// Eval implements ChannelSender.
func (f ChannelSenderFunc) Eval(js string) error {
	if f == nil {
		return fmt.Errorf("%s: channel sender is nil", ErrCodeInvalidTarget)
	}
	return f(js)
}

// ParseChannelID extracts the numeric callback ID from a "__CHANNEL__:<id>" wire token.
func ParseChannelID(token string) (uint64, error) {
	trimmed := strings.TrimSpace(token)
	if !strings.HasPrefix(trimmed, ChannelPrefix) {
		return 0, fmt.Errorf("%s: channel token %q must start with %q", ErrCodeInvalidArgs, token, ChannelPrefix)
	}
	rawID := strings.TrimPrefix(trimmed, ChannelPrefix)
	if rawID == "" {
		return 0, fmt.Errorf("%s: channel token %q has empty ID", ErrCodeInvalidArgs, token)
	}
	id, err := strconv.ParseUint(rawID, 10, 64)
	if err != nil || id == 0 {
		return 0, fmt.Errorf("%s: channel token %q has invalid positive integer ID", ErrCodeInvalidArgs, token)
	}
	return id, nil
}

// FormatChannelCallJS formats a safe JavaScript snippet that invokes
// window["__gouri_cb_<id>"](<payload>) if the callback is registered.
func FormatChannelCallJS(id uint64, payload any) (string, error) {
	if id == 0 {
		return "", fmt.Errorf("%s: channel ID must be positive", ErrCodeInvalidArgs)
	}
	if payload != nil {
		payload = NormalizeNilSlices(payload)
	}
	encoded, err := marshalSafeJSJSON(payload)
	if err != nil {
		return "", fmt.Errorf("%s: marshal channel payload: %w", ErrCodeInternal, err)
	}
	return fmt.Sprintf(`(function(){var cb=window["__gouri_cb_%d"];if(typeof cb==="function"){cb(%s);}})();`, id, encoded), nil
}

// FormatChannelBinaryCallJS formats a safe JavaScript snippet that decodes raw bytes
// into an ArrayBuffer and invokes window["__gouri_cb_<id>"](buffer) if registered.
func FormatChannelBinaryCallJS(id uint64, data []byte) (string, error) {
	if id == 0 {
		return "", fmt.Errorf("%s: channel ID must be positive", ErrCodeInvalidArgs)
	}
	b64JSON, err := marshalSafeJSJSON(base64.StdEncoding.EncodeToString(data))
	if err != nil {
		return "", fmt.Errorf("%s: marshal binary channel payload: %w", ErrCodeInternal, err)
	}
	return fmt.Sprintf(`(function(){var cb=window["__gouri_cb_%d"];if(typeof cb==="function"){var dec=window.__GOURI_INTERNALS__&&window.__GOURI_INTERNALS__.decodeBinary;cb(typeof dec==="function"?dec(%s):%s);}})();`, id, b64JSON, b64JSON), nil
}

// Channel pushes typed streaming chunks to a frontend "__CHANNEL__:<id>" callback
// registered on window["__gouri_cb_<id>"].
type Channel[T any] struct {
	id     uint64
	sender ChannelSender
}

// NewChannel constructs a typed Channel for callback ID id backed by sender.
func NewChannel[T any](id uint64, sender ChannelSender) *Channel[T] {
	return &Channel[T]{
		id:     id,
		sender: sender,
	}
}

// ParseChannel parses a "__CHANNEL__:<id>" wire token and binds it to sender.
func ParseChannel[T any](token string, sender ChannelSender) (*Channel[T], error) {
	id, err := ParseChannelID(token)
	if err != nil {
		return nil, err
	}
	return NewChannel[T](id, sender), nil
}

// ID returns the numeric frontend callback identifier.
func (c *Channel[T]) ID() uint64 {
	if c == nil {
		return 0
	}
	return c.id
}

// Token returns the wire token representation ("__CHANNEL__:<id>").
func (c *Channel[T]) Token() string {
	if c == nil || c.id == 0 {
		return ""
	}
	return ChannelPrefix + strconv.FormatUint(c.id, 10)
}

// Bind attaches or replaces the ChannelSender used by Send.
func (c *Channel[T]) Bind(sender ChannelSender) {
	if c == nil {
		return
	}
	c.sender = sender
}

// FormatJS formats a single typed chunk as an executable JavaScript callback invocation.
func (c *Channel[T]) FormatJS(chunk T) (string, error) {
	if c == nil || c.id == 0 {
		return "", fmt.Errorf("%s: channel is uninitialized", ErrCodeInvalidArgs)
	}
	return FormatChannelCallJS(c.id, chunk)
}

// Send marshals chunk and pushes it to window["__gouri_cb_<id>"] via the bound ChannelSender.
func (c *Channel[T]) Send(chunk T) error {
	if c == nil || c.id == 0 {
		return fmt.Errorf("%s: channel is uninitialized", ErrCodeInvalidArgs)
	}
	if c.sender == nil {
		return fmt.Errorf("%s: channel %d has no bound sender", ErrCodeInvalidTarget, c.id)
	}
	js, err := c.FormatJS(chunk)
	if err != nil {
		return err
	}
	return c.sender.Eval(js)
}

// UnmarshalJSON decodes a Tauri/Gouri "__CHANNEL__:<id>" string token or positive numeric ID.
func (c *Channel[T]) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fmt.Errorf("%s: channel value must not be null", ErrCodeInvalidArgs)
	}
	if trimmed[0] == '"' {
		var token string
		if err := json.Unmarshal(trimmed, &token); err != nil {
			return fmt.Errorf("%s: decode channel string: %w", ErrCodeInvalidArgs, err)
		}
		id, err := ParseChannelID(token)
		if err != nil {
			return err
		}
		c.id = id
		return nil
	}
	var id uint64
	if err := json.Unmarshal(trimmed, &id); err != nil || id == 0 {
		return fmt.Errorf("%s: channel must be \"__CHANNEL__:<id>\" or positive integer ID", ErrCodeInvalidArgs)
	}
	c.id = id
	return nil
}

// MarshalJSON encodes the channel in the Tauri v2 "__CHANNEL__:<id>" wire format.
func (c Channel[T]) MarshalJSON() ([]byte, error) {
	if c.id == 0 {
		return []byte("null"), nil
	}
	return json.Marshal(c.Token())
}
