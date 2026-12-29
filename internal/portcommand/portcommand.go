// Package portcommand takes a command that the runtime carries out itself through the handler and the routers of the
// application, so that they decide about it and see its result like that of any other command.
package portcommand

import (
	"bytes"
	"context"
	"encoding/json"
	"sync"

	"github.com/choism4/gouri/pkg/core"
)

// Run carries out the command with these arguments and waits for the result, at most as long as ctx lasts. known is false
// if the runtime does not have the command. It can be called more than once, from any goroutine, also after the handler
// has returned.
type Run func(ctx context.Context, args json.RawMessage) (data any, known bool, err error)

// Command goes with the context of one request.
type Command struct {
	name  string
	first bool
	run   Run

	mu     sync.Mutex
	answer string // of the routers that have no handler
	args   json.RawMessage
	over   bool // a router has carried it out or refused it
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
	if ctx == nil {
		return nil
	}
	if c, _ := ctx.Value(key{}).(*Command); c != nil && c.name == name {
		return c
	}
	return nil
}

// Answered is what a router does with every request. unhandled says that it would let the command run and has no handler
// for it. Its answer says so, as for any command, and the application may ask the next router.
func Answered(ctx context.Context, name string, args json.RawMessage, answer string, unhandled bool) {
	c := from(ctx, name)
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case unhandled && c.answer == "":
		c.answer, c.args = answer, bytes.Clone(args)
	case unhandled && bytes.Equal(c.args, args):
	case !unhandled && answer != "" && answer == c.answer: // the answer of a router behind this one
	default:
		// Also if two were asked about different arguments: nobody can say which of them count.
		c.over = true
	}
}

// Finish runs the command if all routers that were asked had no handler, and the last word of the application is that
// answer. Any other means that it has refused the command or carried it out.
func (c *Command) Finish(ctx context.Context, answer string) (data any, known bool, err error) {
	c.mu.Lock()
	args, passed := c.args, !c.over && c.answer != "" && c.answer == answer
	c.mu.Unlock()
	if !passed {
		return nil, false, nil
	}
	return c.run(ctx, args)
}

// ErrorResponse keeps a Tauri rejection's JSON value alongside the message
// seen by Go middleware, whether the router or its fallback ran the command.
func ErrorResponse(id string, err error) core.InvokeResponse {
	resp := core.NewInvokeErrorResponse(id, err)
	if rejection, ok := err.(Rejection); ok {
		resp.Data = rejection
	}
	return resp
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
			if data, known, err := c.run(ctx, args); known {
				return data, err
			}
		}
		return h(ctx, args)
	})
}
