// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-shell 2.6.0, src/commands.rs.

package tauripluginshell

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// Buffer mirrors commands::Buffer.
type Buffer struct {
	IsRaw bool
	Text  string
	Raw   []byte
}

// MarshalJSON writes raw bytes as serde does a Vec<u8>: an array of numbers.
func (b Buffer) MarshalJSON() ([]byte, error) {
	if b.IsRaw {
		out := []byte{'['}
		for i, v := range b.Raw {
			if i > 0 {
				out = append(out, ',')
			}
			out = strconv.AppendUint(out, uint64(v), 10)
		}
		return append(out, ']'), nil
	}
	return json.Marshal(b.Text)
}

func (b *Buffer) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	if s, ok := v.(string); ok {
		*b = Buffer{Text: s}
		return nil
	}
	var raw []byte
	if ipc.DecodeValue(v, &raw) == nil {
		*b = Buffer{IsRaw: true, Raw: raw}
		return nil
	}
	return errors.New("data did not match any variant of untagged enum Buffer")
}

// JSCommandEvent mirrors commands::JSCommandEvent.
type JSCommandEvent struct {
	Event   string `json:"event"`
	Payload any    `json:"payload"`
}

type encodingWrapper struct {
	raw    bool
	decode func([]byte) (string, error)
}

func decodeEventBuffer(line []byte, enc encodingWrapper) (Buffer, error) {
	if enc.raw {
		return Buffer{IsRaw: true, Raw: line}, nil
	}
	if enc.decode != nil {
		s, err := enc.decode(line)
		return Buffer{Text: s}, err
	}
	if !utf8.Valid(line) {
		return Buffer{}, rustio.CheckUTF8(line)
	}
	return Buffer{IsRaw: false, Text: string(line)}, nil
}

// An explicit UTF-8 label strips a leading BOM and replaces each malformed
// subsequence. With no label, Rust expects a valid String and reports errors.
func decodeUTF8(data []byte) (string, error) {
	if len(data) >= 3 && string(data[:3]) == "\xef\xbb\xbf" {
		data = data[3:]
	}
	if utf8.Valid(data) {
		return string(data), nil
	}
	var b strings.Builder
	for len(data) > 0 {
		r, n := utf8.DecodeRune(data)
		if r == utf8.RuneError && n == 1 {
			// Consume only the longest prefix of one malformed sequence.
			for n < len(data) && !utf8.FullRune(data[:n+1]) {
				n++
			}
		}
		b.WriteRune(r)
		data = data[n:]
	}
	return b.String(), nil
}

func newJSCommandEvent(ev CommandEvent, enc encodingWrapper) JSCommandEvent {
	switch ev.Kind {
	case EventTerminated:
		return JSCommandEvent{Event: "Terminated", Payload: ev.Terminated}
	case EventError:
		return JSCommandEvent{Event: "Error", Payload: ev.Error}
	case EventStderr:
		buf, err := decodeEventBuffer(ev.Data, enc)
		if err != nil {
			return JSCommandEvent{Event: "Error", Payload: err.Error()}
		}
		return JSCommandEvent{Event: "Stderr", Payload: buf}
	case EventStdout:
		buf, err := decodeEventBuffer(ev.Data, enc)
		if err != nil {
			return JSCommandEvent{Event: "Error", Payload: err.Error()}
		}
		return JSCommandEvent{Event: "Stdout", Payload: buf}
	default:
		return JSCommandEvent{Event: "Error", Payload: "unknown command event"}
	}
}

// CommandOptions mirrors commands::CommandOptions.
type CommandOptions struct {
	Sidecar      bool              `json:"sidecar"`
	Cwd          *string           `json:"cwd"`
	Env          map[string]string `json:"env"`
	hasEnv       bool
	envIsNull    bool
	Encoding     *string `json:"encoding"`
	ProcessGroup bool    `json:"processGroup"`
}

// optionsBefore25 is the wire type before the processGroup field existed.
type optionsBefore25 CommandOptions

func (o *optionsBefore25) UnmarshalJSON(data []byte) error {
	return (*CommandOptions)(o).decode(data, 4)
}

func (o *CommandOptions) UnmarshalJSON(data []byte) error {
	return o.decode(data, 5)
}

// Serde accepts an object or the positional representation of the struct.
// The default for env is an empty map. An explicit null clears the environment.
func (o *CommandOptions) decode(data []byte, count int) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	var next CommandOptions
	field := func(key string, value any) error {
		switch key {
		case "sidecar":
			return ipc.DecodeValue(value, &next.Sidecar)
		case "cwd":
			if value != nil {
				path, ok := value.(string)
				if !ok {
					return ipc.InvalidType(value, "path string")
				}
				next.Cwd = &path
			}
		case "env":
			next.hasEnv = true
			next.envIsNull = value == nil
			if value != nil {
				return ipc.DecodeValue(value, &next.Env)
			}
		case "encoding":
			return ipc.DecodeValue(value, &next.Encoding)
		case "processGroup":
			if count == 5 {
				return ipc.DecodeValue(value, &next.ProcessGroup)
			}
		}
		return nil
	}
	switch x := v.(type) {
	case *serdejson.Object:
		for _, p := range x.Pairs {
			if err := field(p.Key, p.Val); err != nil {
				return err
			}
		}
	case []any:
		keys := []string{"sidecar", "cwd", "env", "encoding", "processGroup"}
		for i, key := range keys[:count] {
			if i < len(x) {
				if err := field(key, x[i]); err != nil {
					return err
				}
			} else if key == "cwd" || key == "encoding" {
				return fmt.Errorf("invalid length %d, expected struct CommandOptions with %d elements", i, count)
			}
		}
		if len(x) > count {
			return fmt.Errorf("invalid length %d, expected fewer elements in array", len(x))
		}
	default:
		return ipc.InvalidType(v, "struct CommandOptions")
	}
	*o = next
	return nil
}

// ChildProcessReturn mirrors commands::ChildProcessReturn.
type ChildProcessReturn struct {
	Code   *int32 `json:"code"`
	Signal *int32 `json:"signal"`
	Stdout any    `json:"stdout"`
	Stderr any    `json:"stderr"`
}

func resolveShellScope(app *tauri.AppHandle, i ipc.Invoke) (ShellScope, error) {
	if app == nil || app.Authority() == nil {
		return ShellScope{}, nil
	}
	pluginName := "shell"
	decode := DecodeScopeAllowedCommand(app)
	cmdScope, err := ipc.ResolveCommandScope(app.Authority(), i.ACL, decode)
	if err != nil {
		return ShellScope{}, err
	}
	globScope, err := ipc.ResolveGlobalScope(app.Authority(), &pluginName, decode)
	if err != nil {
		return ShellScope{}, err
	}
	scopes := make([]ScopeAllowedCommand, 0, len(cmdScope.Allows())+len(globScope.Allows()))
	for _, s := range cmdScope.Allows() {
		if s != nil {
			scopes = append(scopes, *s)
		}
	}
	for _, s := range globScope.Allows() {
		if s != nil {
			scopes = append(scopes, *s)
		}
	}
	return ShellScope{Scopes: scopes}, nil
}

func prepareCmd(
	app *tauri.AppHandle,
	program string,
	args ExecuteArgs,
	options CommandOptions,
	scope ShellScope,
	lookup EncodingLookup,
) (*Command, encodingWrapper, error) {
	var command *Command
	if options.Sidecar {
		progNoExt := program
		if strings.EqualFold(filepath.Ext(program), ".exe") {
			progNoExt = strings.TrimSuffix(program, filepath.Ext(program))
		}
		var configuredSidecar *string
		if app != nil && app.Config().Bundle.ExternalBin != nil {
			for _, b := range *app.Config().Bundle.ExternalBin {
				if b == program || b == progNoExt {
					s := b
					configuredSidecar = &s
					break
				}
			}
		}
		if configuredSidecar == nil {
			return nil, encodingWrapper{}, errSidecarNotAllowed(program)
		}
		var err error
		command, err = scope.PrepareSidecar(program, *configuredSidecar, args)
		if err != nil {
			return nil, encodingWrapper{}, err
		}
	} else {
		var err error
		command, err = scope.Prepare(program, args)
		if err != nil {
			return nil, encodingWrapper{}, errProgramNotAllowed(program)
		}
	}
	if options.Cwd != nil {
		command = command.CurrentDir(*options.Cwd)
	}
	if options.hasEnv && options.envIsNull {
		command = command.EnvClear()
	} else if len(options.Env) > 0 {
		command = command.Envs(options.Env)
	}
	if options.ProcessGroup {
		command = command.SetProcessGroup(true)
	}
	enc := encodingWrapper{}
	if options.Encoding != nil {
		label := *options.Encoding
		if label == "raw" {
			command = command.SetRawOut(true)
			enc.raw = true
		} else {
			if lookup != nil {
				enc.decode = lookup(label)
			} else {
				switch strings.ToLower(strings.Trim(label, " \t\n\r\f")) {
				case "utf-8", "utf8", "unicode-1-1-utf-8", "unicode11utf8", "unicode20utf8", "x-unicode20utf8":
					enc.decode = decodeUTF8
				}
			}
			if enc.decode == nil {
				return nil, encodingWrapper{}, errUnknownEncoding(label)
			}
		}
	}
	return command, enc, nil
}

func (s *Shell) extendAPI() tauri.InvokeHandler {
	return func(i ipc.Invoke) bool {
		cmd := i.Message.Command()
		switch {
		case cmd == "execute" || cmd == "kill" && !s.before25 || cmd == "open" && !s.syncOpen:
			i.Resolver.RespondAsyncSerialized(func() (ipc.InvokeResponseBody, *ipc.InvokeError) {
				return s.dispatch(cmd, i)
			})
			return true
		case cmd == "spawn" || cmd == "stdin_write" || cmd == "kill" || cmd == "open":
			body, err := s.dispatch(cmd, i)
			if err != nil {
				_ = i.Resolver.InvokeError(*err)
			} else {
				_ = i.Resolver.Resolve(body)
			}
			return true
		default:
			return false
		}
	}
}

// forward is the task of commands::spawn: it sends the events of the child pid to the
// page, again and again until the page takes them, and lets go of the child at its end.
func (s *Shell) forward(rx <-chan CommandEvent, pid uint32, send func(CommandEvent) error) {
	for ev := range rx {
		if ev.Kind == EventTerminated {
			s.mu.Lock()
			child := s.children[pid]
			delete(s.children, pid)
			s.mu.Unlock()
			if child != nil {
				child.Drop()
			}
		}
		for send(ev) != nil {
			time.Sleep(15 * time.Millisecond)
		}
	}
}

func (s *Shell) dispatch(cmd string, i ipc.Invoke) (ipc.InvokeResponseBody, *ipc.InvokeError) {
	var app *tauri.AppHandle
	if w, ok := i.Message.Webview().(*tauri.Webview); ok && w != nil {
		app = w.AppHandle()
	}
	item := ipc.CommandItem{Name: cmd, Message: &i.Message}
	arg := func(key string, dst any) *ipc.InvokeError {
		item.Key = key
		return ipc.CommandArgFromJSON(item, dst)
	}
	fail := func(err error) (ipc.InvokeResponseBody, *ipc.InvokeError) {
		e := ipc.InvokeErrorFromString(rustio.Error(err).Error())
		return ipc.InvokeResponseBody{}, &e
	}
	okBody := func(v any) (ipc.InvokeResponseBody, *ipc.InvokeError) {
		b, err := ipc.MarshalIpcResponse(v)
		if err != nil {
			return fail(err)
		}
		return b, nil
	}

	optionsArg := func(dst *CommandOptions) *ipc.InvokeError {
		if s.before25 {
			return arg("options", (*optionsBefore25)(dst))
		}
		return arg("options", dst)
	}

	switch cmd {
	case "execute":
		var program string
		if err := arg("program", &program); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		var args ExecuteArgs
		if err := arg("args", &args); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		var options CommandOptions
		if err := optionsArg(&options); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		scope, err := resolveShellScope(app, i)
		if err != nil {
			return fail(err)
		}
		command, enc, err := prepareCmd(app, program, args, options, scope, s.lookup)
		if err != nil {
			return fail(err)
		}
		stdoutBytes, stderrBytes, code, signal, err := command.execute()
		if err != nil {
			return fail(err)
		}
		stdout, err := decodeEventBuffer(stdoutBytes, enc)
		if err != nil {
			return fail(err)
		}
		stderr, err := decodeEventBuffer(stderrBytes, enc)
		if err != nil {
			return fail(err)
		}
		return okBody(ChildProcessReturn{Code: code, Signal: signal, Stdout: stdout, Stderr: stderr})

	case "spawn":
		var program string
		if err := arg("program", &program); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		var args ExecuteArgs
		if err := arg("args", &args); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		item.Key = "onEvent"
		onEvent, cerr := ipc.ChannelFromCommand(item)
		if cerr != nil {
			return ipc.InvokeResponseBody{}, cerr
		}
		var options CommandOptions
		if err := optionsArg(&options); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		scope, err := resolveShellScope(app, i)
		if err != nil {
			return fail(err)
		}
		command, enc, err := prepareCmd(app, program, args, options, scope, s.lookup)
		if err != nil {
			return fail(err)
		}
		rx, child, err := command.Spawn()
		if err != nil {
			return fail(err)
		}
		pid := child.PID()
		s.mu.Lock()
		s.children[pid] = child
		s.mu.Unlock()
		go s.forward(rx, pid, func(ev CommandEvent) error { return onEvent.SendValue(newJSCommandEvent(ev, enc)) })
		return okBody(pid)

	case "stdin_write":
		var pid uint32
		if err := arg("pid", &pid); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		var buf Buffer
		if err := arg("buffer", &buf); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		s.mu.Lock()
		child := s.children[pid]
		s.mu.Unlock()
		if child != nil {
			data := buf.Raw
			if !buf.IsRaw {
				data = []byte(buf.Text)
			}
			if err := child.Write(data); err != nil {
				return fail(err)
			}
		}
		return okBody(nil)

	case "kill":
		var pid uint32
		if err := arg("pid", &pid); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		s.mu.Lock()
		child := s.children[pid]
		delete(s.children, pid)
		s.mu.Unlock()
		if child != nil {
			if err := child.Kill(); err != nil {
				return fail(err)
			}
		}
		return okBody(nil)

	case "open":
		var pathStr string
		if err := arg("path", &pathStr); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		item.Key = "with"
		var withStr *string
		if err := ipc.CommandArgFromJSON(item, &withStr); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		var withProg *Program
		if withStr != nil {
			p, err := ParseProgram(*withStr)
			if err != nil {
				return fail(err)
			}
			withProg = &p
		}
		if err := Open(s.openScope, pathStr, withProg); err != nil {
			return fail(err)
		}
		return okBody(nil)
	}
	return ipc.InvokeResponseBody{}, nil
}
