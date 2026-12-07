package linux

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode"

	"github.com/choism4/gouri/pkg/core"
)

var (
	contextType    = reflect.TypeFor[context.Context]()
	errorType      = reflect.TypeFor[error]()
	rawMessageType = reflect.TypeFor[json.RawMessage]()
)

func bindStructMethods(receiver any, bind func(command string, handler core.InvokeHandler)) error {
	if receiver == nil {
		return errors.New("bindStruct: receiver must not be nil")
	}

	rv := reflect.ValueOf(receiver)
	rt := rv.Type()
	switch rt.Kind() {
	case reflect.Ptr:
		if rv.IsNil() {
			return errors.New("bindStruct: receiver pointer must not be nil")
		}
		if rt.Elem().Kind() != reflect.Struct {
			return fmt.Errorf("bindStruct: receiver must be a struct or pointer to struct, got %s", rt)
		}
	case reflect.Struct:
	default:
		return fmt.Errorf("bindStruct: receiver must be a struct or pointer to struct, got %s", rt)
	}

	for i := 0; i < rt.NumMethod(); i++ {
		m := rt.Method(i)
		if !m.IsExported() {
			continue
		}
		handler, err := makeMethodHandler(m.Name, rv.Method(i))
		if err != nil {
			return err
		}
		bind(lowerCamel(m.Name), handler)
	}
	return nil
}

func makeMethodHandler(name string, mv reflect.Value) (core.InvokeHandler, error) {
	mt := mv.Type()
	numIn := mt.NumIn()
	numOut := mt.NumOut()

	hasCtx := false
	argIdx := 0
	if numIn > 0 && mt.In(0).Implements(contextType) && contextType.Implements(mt.In(0)) {
		hasCtx = true
		argIdx = 1
	}

	var argType reflect.Type
	switch numIn - argIdx {
	case 0:
	case 1:
		argType = mt.In(argIdx)
	default:
		return nil, fmt.Errorf("bindStruct: method %s has unsupported parameter count %d", name, numIn)
	}

	hasErr := false
	hasResult := false
	switch numOut {
	case 0:
	case 1:
		if mt.Out(0).Implements(errorType) {
			hasErr = true
		} else {
			hasResult = true
		}
	case 2:
		if !mt.Out(1).Implements(errorType) {
			return nil, fmt.Errorf("bindStruct: method %s second return value must be error, got %s", name, mt.Out(1))
		}
		hasResult = true
		hasErr = true
	default:
		return nil, fmt.Errorf("bindStruct: method %s has unsupported return count %d", name, numOut)
	}

	return func(ctx context.Context, payload json.RawMessage) (any, error) {
		args := make([]reflect.Value, 0, numIn)
		if hasCtx {
			args = append(args, reflect.ValueOf(ctx))
		}
		if argType != nil {
			argVal := reflect.New(argType)
			trimmed := bytes.TrimSpace(payload)
			if argType == rawMessageType {
				rawCopy := append(json.RawMessage(nil), payload...)
				argVal.Elem().Set(reflect.ValueOf(rawCopy))
			} else if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
				if err := json.Unmarshal(trimmed, argVal.Interface()); err != nil {
					return nil, fmt.Errorf("decode args for %s: %w", name, err)
				}
			}
			args = append(args, argVal.Elem())
		}

		out := mv.Call(args)
		var res any
		var err error
		if hasResult {
			res = out[0].Interface()
		}
		if hasErr {
			errIdx := 0
			if hasResult {
				errIdx = 1
			}
			if !out[errIdx].IsNil() {
				err = out[errIdx].Interface().(error)
			}
		}
		return res, err
	}, nil
}

func lowerCamel(s string) string {
	if s == "" {
		return ""
	}
	runes := []rune(s)
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

func invokeWithRecover(ctx context.Context, handler core.InvokeHandler, args json.RawMessage) (res any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("handler panic: %v", r)
		}
	}()
	return handler(ctx, args)
}

func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// parseSmokeTestConfig inspects CLI args and environment variables to determine
// whether smoke-test mode is enabled and what watchdog timeout applies.
func parseSmokeTestConfig(args []string, envSmoke, envTimeout string) (enabled bool, timeout time.Duration) {
	for _, arg := range args {
		if arg == "--smoke-test" {
			enabled = true
			break
		}
		if strings.HasPrefix(arg, "--smoke-test=") {
			val := strings.TrimPrefix(arg, "--smoke-test=")
			if isTruthy(val) {
				enabled = true
				break
			}
		}
	}
	if !enabled && isTruthy(envSmoke) {
		enabled = true
	}
	if !enabled {
		return false, 0
	}

	timeout = 10 * time.Second
	if raw := strings.TrimSpace(envTimeout); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			timeout = d
		}
	}
	return true, timeout
}
