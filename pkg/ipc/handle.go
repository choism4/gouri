package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
)

// Handle registers a typed IPC command handler without using reflect.Method or reflect.Value.Method.
func Handle[Args any, Resp any](r *Router, command string, fn func(context.Context, Args) (Resp, error)) {
	if r == nil || command == "" || fn == nil {
		return
	}
	r.bindTyped(command, func(ctx context.Context, payload json.RawMessage) (any, error) {
		args, err := unmarshalTypedArg[Args](command, payload)
		if err != nil {
			return nil, err
		}
		return fn(ctx, args)
	}, handlerTypes{
		known:     true,
		hasArgs:   true,
		argsType:  reflect.TypeFor[Args](),
		hasResult: true,
		respType:  reflect.TypeFor[Resp](),
	})
}

// HandleValue registers a typed IPC command handler that cannot return an error.
func HandleValue[Args any, Resp any](r *Router, command string, fn func(context.Context, Args) Resp) {
	if r == nil || command == "" || fn == nil {
		return
	}
	r.bindTyped(command, func(ctx context.Context, payload json.RawMessage) (any, error) {
		args, err := unmarshalTypedArg[Args](command, payload)
		if err != nil {
			return nil, err
		}
		return fn(ctx, args), nil
	}, handlerTypes{
		known:     true,
		hasArgs:   true,
		argsType:  reflect.TypeFor[Args](),
		hasResult: true,
		respType:  reflect.TypeFor[Resp](),
	})
}

// HandleVoid registers a typed IPC command handler that returns only an error.
func HandleVoid[Args any](r *Router, command string, fn func(context.Context, Args) error) {
	if r == nil || command == "" || fn == nil {
		return
	}
	r.bindTyped(command, func(ctx context.Context, payload json.RawMessage) (any, error) {
		args, err := unmarshalTypedArg[Args](command, payload)
		if err != nil {
			return nil, err
		}
		return nil, fn(ctx, args)
	}, handlerTypes{
		known:     true,
		hasArgs:   true,
		argsType:  reflect.TypeFor[Args](),
		hasResult: false,
	})
}

// HandleNoArgs registers an IPC command handler that takes no arguments.
func HandleNoArgs[Resp any](r *Router, command string, fn func(context.Context) (Resp, error)) {
	if r == nil || command == "" || fn == nil {
		return
	}
	r.bindTyped(command, func(ctx context.Context, payload json.RawMessage) (any, error) {
		if err := validateNoArgs(command, payload); err != nil {
			return nil, err
		}
		return fn(ctx)
	}, handlerTypes{
		known:     true,
		hasArgs:   false,
		hasResult: true,
		respType:  reflect.TypeFor[Resp](),
	})
}

// HandleNoArgsValue registers an IPC command handler that takes no arguments and cannot return an error.
func HandleNoArgsValue[Resp any](r *Router, command string, fn func(context.Context) Resp) {
	if r == nil || command == "" || fn == nil {
		return
	}
	r.bindTyped(command, func(ctx context.Context, payload json.RawMessage) (any, error) {
		if err := validateNoArgs(command, payload); err != nil {
			return nil, err
		}
		return fn(ctx), nil
	}, handlerTypes{
		known:     true,
		hasArgs:   false,
		hasResult: true,
		respType:  reflect.TypeFor[Resp](),
	})
}

// HandleAction registers an IPC command handler that takes no arguments and returns only an error.
func HandleAction(r *Router, command string, fn func(context.Context) error) {
	if r == nil || command == "" || fn == nil {
		return
	}
	r.bindTyped(command, func(ctx context.Context, payload json.RawMessage) (any, error) {
		if err := validateNoArgs(command, payload); err != nil {
			return nil, err
		}
		return nil, fn(ctx)
	}, handlerTypes{
		known:     true,
		hasArgs:   false,
		hasResult: false,
	})
}

func validateNoArgs(command string, payload json.RawMessage) error {
	raw := bytes.TrimSpace(payload)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	if isEmptyJSONContainer(raw) {
		return nil
	}
	return fmt.Errorf("%s: command %s takes no arguments", ErrCodeInvalidArgs, command)
}

func unmarshalTypedArg[Args any](command string, payload json.RawMessage) (Args, error) {
	var zero Args
	raw := bytes.TrimSpace(payload)
	if len(raw) == 0 {
		return zero, fmt.Errorf("%s: command %s requires 1 argument", ErrCodeInvalidArgs, command)
	}

	if _, ok := any(zero).(json.RawMessage); ok && json.Valid(raw) {
		copied := make(json.RawMessage, len(raw))
		copy(copied, raw)
		return any(copied).(Args), nil
	}

	var args Args
	directErr := json.Unmarshal(raw, &args)
	if directErr == nil {
		return args, nil
	}

	// Fallback 1: single-element JSON array ["hello"] or [{"name":"Alice"}].
	if raw[0] == '[' {
		var elems []json.RawMessage
		if err := json.Unmarshal(raw, &elems); err == nil {
			if len(elems) != 1 {
				return zero, fmt.Errorf("%s: command %s invalid argument: expected 1 element in array, got %d", ErrCodeInvalidArgs, command, len(elems))
			}
			var elemVal Args
			if err := json.Unmarshal(elems[0], &elemVal); err != nil {
				return zero, fmt.Errorf("%s: command %s invalid argument: %w", ErrCodeInvalidArgs, command, err)
			}
			return elemVal, nil
		}
	}

	// Fallback 2: single-field JSON object {"msg": "hello"} -> extract sole value.
	if raw[0] == '{' {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err == nil {
			if len(obj) != 1 {
				return zero, fmt.Errorf("%s: command %s invalid argument: expected single-field JSON object, got %d fields", ErrCodeInvalidArgs, command, len(obj))
			}
			for _, fieldRaw := range obj {
				var fieldVal Args
				if err := json.Unmarshal(fieldRaw, &fieldVal); err != nil {
					return zero, fmt.Errorf("%s: command %s invalid argument: %w", ErrCodeInvalidArgs, command, err)
				}
				return fieldVal, nil
			}
		}
	}

	return zero, fmt.Errorf("%s: command %s invalid argument: %w", ErrCodeInvalidArgs, command, directErr)
}
