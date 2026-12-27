package tauricmd

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"

	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/pkg/ipc"
)

// A channel parsed by the command macro is dropped even when the command
// returns early or a later parameter fails to deserialize. Only channels
// explicitly taken by the Go handler can outlive that call.
type pendingChannels struct {
	mu  sync.Mutex
	ids []uint32
}

type channelsKey struct{}

// TrackChannels gives a single command ownership of each channel argument as
// it is decoded. Defer the returned cleanup before reading the first argument.
func (a *Args) TrackChannels(ctx context.Context) (context.Context, func()) {
	sender := ipc.ChannelSenderFromContext(ctx)
	if sender == nil || ipc.NativeWindowLabelFromContext(ctx) == "" {
		return ctx, func() {}
	}
	p := &pendingChannels{}
	a.channels = p
	return context.WithValue(ctx, channelsKey{}, p), func() {
		p.mu.Lock()
		ids := p.ids
		p.ids = nil
		p.mu.Unlock()
		for i := len(ids) - 1; i >= 0; i-- {
			_ = ipc.NewTauriChannel[any](ids[i], sender).Close()
		}
	}
}

// TakeChannelID transfers the channel to the handler, which closes it after
// sending its last message. This can happen after the invocation has returned.
func TakeChannelID(ctx context.Context, token string) (uint32, error) {
	id, err := ParseChannelID(token)
	if err != nil || ctx == nil {
		return id, err
	}
	if p, _ := ctx.Value(channelsKey{}).(*pendingChannels); p != nil {
		p.mu.Lock()
		if i := slices.Index(p.ids, id); i >= 0 {
			p.ids = slices.Delete(p.ids, i, i+1)
		}
		p.mu.Unlock()
	}
	return id, nil
}

// JavaScriptChannelID represents a callback embedded in a payload. Unlike
// a Channel argument, decoding an ID does not start or close a stream.
type JavaScriptChannelID uint32

func (id *JavaScriptChannelID) UnmarshalJSON(data []byte) error {
	var parsed port.JavaScriptChannelID
	if err := parsed.UnmarshalJSON(data); err != nil {
		return err
	}
	*id = JavaScriptChannelID(parsed.Callback)
	return nil
}

func (id JavaScriptChannelID) String() string {
	return port.IPCPayloadPrefix + strconv.FormatUint(uint64(id), 10)
}

func (id JavaScriptChannelID) MarshalJSON() ([]byte, error) {
	return json.Marshal(id.String())
}

// ChannelOn binds the callback to the document that invoked the command.
// The caller owns the returned stream and must close it when finished.
func (id JavaScriptChannelID) ChannelOn(ctx context.Context) (*ipc.Channel[any], error) {
	sender := ipc.ChannelSenderFromContext(ctx)
	if sender == nil || ipc.NativeWindowLabelFromContext(ctx) == "" {
		return nil, errors.New("missing channel caller")
	}
	return ipc.NewTauriChannel[any](uint32(id), sender), nil
}
