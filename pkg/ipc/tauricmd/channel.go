package tauricmd

import (
	"context"
	"slices"
	"sync"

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
