package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"unicode"

	"github.com/choism4/gouri/pkg/core"
)

var (
	contextType    = reflect.TypeOf((*context.Context)(nil)).Elem()
	errorType      = reflect.TypeOf((*error)(nil)).Elem()
	rawMessageType = reflect.TypeOf(json.RawMessage(nil))
)

type methodSpec struct {
	hasContext        bool
	argTypes          []reflect.Type
	numOut            int
	firstReturnIsErr  bool
}

type boundEntry struct {
	command string
	handler core.InvokeHandler
}

// BindStruct reflects exported methods on receiver and binds them to r.
func BindStruct(r *Router, receiver any) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", ErrCodeInvalidTarget)
	}
	return r.BindStruct(receiver)
}

// BindStruct reflects exported methods on receiver and binds them as lowerCamelCase commands.
func (r *Router) BindStruct(receiver any) error {
	return r.BindStructWithPrefix("", receiver)
}

// BindStructWithPrefix reflects exported methods on receiver and binds them under prefix + lowerCamelCaseName.
func (r *Router) BindStructWithPrefix(prefix string, receiver any) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", ErrCodeInvalidTarget)
	}
	rv, rt, err := validateStructReceiver(receiver)
	if err != nil {
		return err
	}

	numMethods := rt.NumMethod()
	entries := make([]boundEntry, 0, numMethods)
	for i := 0; i < numMethods; i++ {
		m := rt.Method(i)
		spec, err := inspectMethodSignature(m)
		if err != nil {
			return err
		}
		cmd := prefix + toLowerCamelCase(m.Name)
		entries = append(entries, boundEntry{
			command: cmd,
			handler: buildMethodHandler(rv, m, spec),
		})
	}

	for _, entry := range entries {
		r.Bind(entry.command, entry.handler)
	}
	return nil
}

func validateStructReceiver(receiver any) (reflect.Value, reflect.Type, error) {
	if receiver == nil {
		return reflect.Value{}, nil, fmt.Errorf("%s: receiver must not be nil", ErrCodeInvalidTarget)
	}
	rv := reflect.ValueOf(receiver)
	rt := rv.Type()
	switch rt.Kind() {
	case reflect.Struct:
		return rv, rt, nil
	case reflect.Ptr:
		if rv.IsNil() {
			return reflect.Value{}, nil, fmt.Errorf("%s: receiver pointer must not be nil", ErrCodeInvalidTarget)
		}
		if rt.Elem().Kind() != reflect.Struct {
			return reflect.Value{}, nil, fmt.Errorf("%s: receiver pointer must point to a struct, got %s", ErrCodeInvalidTarget, rt.Elem().Kind())
		}
		return rv, rt, nil
	default:
		return reflect.Value{}, nil, fmt.Errorf("%s: receiver must be a struct or pointer to struct, got %s", ErrCodeInvalidTarget, rt.Kind())
	}
}

func inspectMethodSignature(m reflect.Method) (methodSpec, error) {
	mt := m.Type
	var spec methodSpec

	// Index 0 in m.Type is the receiver itself.
	argStart := 1
	if mt.NumIn() > argStart && mt.In(argStart) == contextType {
		spec.hasContext = true
		argStart++
	}

	spec.argTypes = make([]reflect.Type, 0, mt.NumIn()-argStart)
	for i := argStart; i < mt.NumIn(); i++ {
		spec.argTypes = append(spec.argTypes, mt.In(i))
	}

	spec.numOut = mt.NumOut()
	switch spec.numOut {
	case 0:
	case 1:
		spec.firstReturnIsErr = mt.Out(0).Implements(errorType)
	case 2:
		if !mt.Out(1).Implements(errorType) {
			return methodSpec{}, fmt.Errorf("%s: method %s second return value must implement error, got %s", ErrCodeInvalidTarget, m.Name, mt.Out(1))
		}
	default:
		return methodSpec{}, fmt.Errorf("%s: method %s has unsupported return count %d (max 2)", ErrCodeInvalidTarget, m.Name, spec.numOut)
	}

	return spec, nil
}

func buildMethodHandler(receiverVal reflect.Value, m reflect.Method, spec methodSpec) core.InvokeHandler {
	mv := receiverVal.Method(m.Index)
	return func(ctx context.Context, payload json.RawMessage) (any, error) {
		decodedArgs, err := unmarshalMethodArgs(m.Name, spec.argTypes, payload)
		if err != nil {
			return nil, err
		}

		callArgs := make([]reflect.Value, 0, len(decodedArgs)+1)
		if spec.hasContext {
			callArgs = append(callArgs, reflect.ValueOf(ctx))
		}
		callArgs = append(callArgs, decodedArgs...)

		out := mv.Call(callArgs)
		switch spec.numOut {
		case 0:
			return nil, nil
		case 1:
			if spec.firstReturnIsErr {
				if !out[0].IsNil() {
					return nil, out[0].Interface().(error)
				}
				return nil, nil
			}
			return out[0].Interface(), nil
		case 2:
			if !out[1].IsNil() {
				return nil, out[1].Interface().(error)
			}
			return out[0].Interface(), nil
		default:
			return nil, fmt.Errorf("%s: unexpected return arity %d", ErrCodeInternal, spec.numOut)
		}
	}
}

func unmarshalMethodArgs(methodName string, argTypes []reflect.Type, payload json.RawMessage) ([]reflect.Value, error) {
	raw := bytes.TrimSpace(payload)

	switch len(argTypes) {
	case 0:
		if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
			return nil, nil
		}
		if isEmptyJSONContainer(raw) {
			return nil, nil
		}
		return nil, fmt.Errorf("%s: method %s takes no arguments", ErrCodeInvalidArgs, methodName)

	case 1:
		if len(raw) == 0 {
			return nil, fmt.Errorf("%s: method %s requires 1 argument", ErrCodeInvalidArgs, methodName)
		}
		val, err := unmarshalSingleArg(argTypes[0], raw)
		if err != nil {
			return nil, fmt.Errorf("%s: method %s invalid argument: %w", ErrCodeInvalidArgs, methodName, err)
		}
		return []reflect.Value{val}, nil

	default:
		if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
			return nil, fmt.Errorf("%s: method %s requires %d arguments as a JSON array", ErrCodeInvalidArgs, methodName, len(argTypes))
		}
		var elems []json.RawMessage
		if err := json.Unmarshal(raw, &elems); err != nil {
			return nil, fmt.Errorf("%s: method %s expects JSON array of %d arguments: %w", ErrCodeInvalidArgs, methodName, len(argTypes), err)
		}
		if len(elems) != len(argTypes) {
			return nil, fmt.Errorf("%s: method %s expects %d arguments, got %d", ErrCodeInvalidArgs, methodName, len(argTypes), len(elems))
		}
		vals := make([]reflect.Value, len(argTypes))
		for i, targetType := range argTypes {
			ptr := reflect.New(targetType)
			if err := json.Unmarshal(elems[i], ptr.Interface()); err != nil {
				return nil, fmt.Errorf("%s: method %s argument %d: %w", ErrCodeInvalidArgs, methodName, i, err)
			}
			vals[i] = ptr.Elem()
		}
		return vals, nil
	}
}

func isEmptyJSONContainer(raw []byte) bool {
	if raw[0] == '{' {
		var obj map[string]json.RawMessage
		return json.Unmarshal(raw, &obj) == nil && len(obj) == 0
	}
	if raw[0] == '[' {
		var arr []json.RawMessage
		return json.Unmarshal(raw, &arr) == nil && len(arr) == 0
	}
	return false
}

func unmarshalSingleArg(targetType reflect.Type, raw []byte) (reflect.Value, error) {
	if targetType == rawMessageType && json.Valid(raw) {
		copied := make(json.RawMessage, len(raw))
		copy(copied, raw)
		return reflect.ValueOf(copied), nil
	}
	ptr := reflect.New(targetType)
	directErr := json.Unmarshal(raw, ptr.Interface())
	if directErr == nil {
		return ptr.Elem(), nil
	}

	// Fallback 1: single-element JSON array ["hello"] or [{"name":"Alice"}].
	if raw[0] == '[' {
		var elems []json.RawMessage
		if err := json.Unmarshal(raw, &elems); err == nil {
			if len(elems) != 1 {
				return reflect.Value{}, fmt.Errorf("expected 1 element in array, got %d", len(elems))
			}
			elemPtr := reflect.New(targetType)
			if err := json.Unmarshal(elems[0], elemPtr.Interface()); err != nil {
				return reflect.Value{}, err
			}
			return elemPtr.Elem(), nil
		}
	}

	// Fallback 2: single-field JSON object {"msg": "hello"} -> extract sole value.
	if raw[0] == '{' {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err == nil {
			if len(obj) != 1 {
				return reflect.Value{}, fmt.Errorf("expected single-field JSON object, got %d fields", len(obj))
			}
			for _, fieldRaw := range obj {
				fieldPtr := reflect.New(targetType)
				if err := json.Unmarshal(fieldRaw, fieldPtr.Interface()); err != nil {
					return reflect.Value{}, err
				}
				return fieldPtr.Elem(), nil
			}
		}
	}

	return reflect.Value{}, directErr
}

// toLowerCamelCase converts exported Go identifiers to lowerCamelCase while
// preserving acronyms sensibly (e.g., Greet -> greet, ReadTextFile -> readTextFile, HTTPGet -> httpGet).
func toLowerCamelCase(name string) string {
	if name == "" {
		return ""
	}
	runes := []rune(name)
	if !unicode.IsUpper(runes[0]) {
		return name
	}

	out := make([]rune, len(runes))
	copy(out, runes)

	for i := 0; i < len(out); i++ {
		if !unicode.IsUpper(out[i]) {
			break
		}
		if i > 0 && i+1 < len(out) && unicode.IsLower(out[i+1]) {
			break
		}
		out[i] = unicode.ToLower(out[i])
	}
	return string(out)
}
