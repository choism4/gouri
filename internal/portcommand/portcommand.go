// Package portcommand takes a command that the runtime carries out itself through the handler and the routers of the
// application, so that they decide about it and see its result like that of any other command.
package portcommand

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/choism4/gouri/pkg/core"
)

// Run carries out the command with these arguments and waits for the result. known is false if the runtime does not
// have the command. It can be called more than once, from any goroutine, also after the handler has returned.
type Run func(args json.RawMessage) (data any, known bool, err error)

// Command goes with the context of one request.
type Command struct {
	name  string
	first bool
	run   Run

	mu     sync.Mutex
	answer string
	args   json.RawMessage
}

type key struct{}

// With adds the command to the context for the handler of the application. first says that the page speaks the language
// of @tauri-apps/api, which the runtime understands and the plugins of pkg/plugin do not in every case.
func With(ctx context.Context, name string, first bool, run Run) (context.Context, *Command) {
	c := &Command{name: name, first: first, run: run}
	return context.WithValue(ctx, key{}, c), c
}

// from returns nil if the command of the context is another one, for example because a handler asks for one of its own.
func from(ctx context.Context, name string) *Command {
	if c, _ := ctx.Value(key{}).(*Command); c != nil && c.name == name {
		return c
	}
	return nil
}

// Unknown is for a router that would let the command run but has no handler for it. The answer says so, as for any
// command, and the handler of the application may ask the next router.
func Unknown(ctx context.Context, name, answer string, args json.RawMessage) {
	if c := from(ctx, name); c != nil {
		c.mu.Lock()
		c.answer, c.args = answer, args
		c.mu.Unlock()
	}
}

// Finish runs the command if the last word of the application is that answer of a router. Any other means that it has
// refused the command or carried it out.
func (c *Command) Finish(answer string) (data any, known bool, err error) {
	c.mu.Lock()
	args, passed := c.args, c.answer != "" && c.answer == answer
	c.mu.Unlock()
	if !passed {
		return nil, false, nil
	}
	return c.run(args)
}

// Plugin binds the commands of a plugin that the runtime has as well. A handler that the application binds itself is
// not replaced.
type Plugin struct {
	To interface {
		Bind(command string, handler core.InvokeHandler)
	}
}

// Bind binds a handler that lets the runtime go first where that is right.
func (p Plugin) Bind(name string, h core.InvokeHandler) {
	p.To.Bind(name, func(ctx context.Context, args json.RawMessage) (any, error) {
		if c := from(ctx, name); c != nil && c.first {
			if data, known, err := c.run(args); known {
				return data, err
			}
		}
		return h(ctx, args)
	})
}
