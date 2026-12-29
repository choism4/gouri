package ipc

import (
	"encoding"
	"encoding/json"
	"reflect"
)

var (
	jsonMarshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
	textMarshalerType = reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem()
)

type sanitizeVisitKey struct {
	ptr uintptr
	typ reflect.Type
	ln  int
}

// NormalizeNilSlices recursively walks v (structs, pointers, slices, arrays,
// interfaces, and maps) and replaces any nil Go slice — except []byte-like byte
// slices and custom json.Marshaler / encoding.TextMarshaler types such as
// time.Time and json.RawMessage — with an initialized empty slice (`make([]T, 0)`).
// This guarantees encoding/json emits `[]` instead of `null`, matching Rust Vec<T>.
func NormalizeNilSlices(v any) any { return normalizeCollections(v, false) }

// NormalizeTauriCollections also serializes empty Rust maps as {}.
// A nil pointer to a map still represents Option::None and remains null.
func NormalizeTauriCollections(v any) any { return normalizeCollections(v, true) }

func normalizeCollections(v any, maps bool) any {
	switch v.(type) {
	case nil, json.RawMessage, *json.RawMessage, RawBinary, *RawBinary, []byte, string, bool,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64, uintptr,
		float32, float64:
		return v
	}
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return nil
	}
	var visited map[sanitizeVisitKey]reflect.Value
	out := normalizeValue(rv, &visited, maps)
	if !out.IsValid() {
		return nil
	}
	return out.Interface()
}

func normalizeValue(rv reflect.Value, visited *map[sanitizeVisitKey]reflect.Value, maps bool) reflect.Value {
	if !rv.IsValid() {
		return rv
	}

	switch rv.Kind() {
	case reflect.Interface:
		if rv.IsNil() {
			return rv
		}
		normElem := normalizeValue(rv.Elem(), visited, maps)
		box := reflect.New(rv.Type()).Elem()
		if normElem.IsValid() && normElem.Type().AssignableTo(rv.Type()) {
			box.Set(normElem)
		}
		return box

	case reflect.Ptr:
		if rv.IsNil() {
			return rv
		}
		if hasCustomMarshaler(rv) {
			return rv
		}
		key := sanitizeVisitKey{ptr: rv.Pointer(), typ: rv.Type()}
		if *visited != nil {
			if cached, ok := (*visited)[key]; ok {
				return cached
			}
		} else {
			*visited = make(map[sanitizeVisitKey]reflect.Value, 4)
		}
		dst := reflect.New(rv.Type().Elem())
		(*visited)[key] = dst
		normElem := normalizeValue(rv.Elem(), visited, maps)
		if normElem.IsValid() && normElem.Type().AssignableTo(dst.Elem().Type()) {
			dst.Elem().Set(normElem)
		}
		return dst

	case reflect.Struct:
		if hasCustomMarshaler(rv) {
			return rv
		}
		dst := reflect.New(rv.Type()).Elem()
		n := rv.NumField()
		for i := 0; i < n; i++ {
			dstField := dst.Field(i)
			if !dstField.CanSet() {
				continue
			}
			normField := normalizeValue(rv.Field(i), visited, maps)
			if normField.IsValid() && normField.Type().AssignableTo(dstField.Type()) {
				dstField.Set(normField)
			}
		}
		return dst

	case reflect.Slice:
		if hasCustomMarshaler(rv) || isByteSliceType(rv.Type()) {
			return rv
		}
		if rv.IsNil() {
			return reflect.MakeSlice(rv.Type(), 0, 0)
		}
		ln := rv.Len()
		if ln == 0 {
			return rv
		}
		key := sanitizeVisitKey{ptr: rv.Pointer(), typ: rv.Type(), ln: ln}
		if *visited != nil {
			if cached, ok := (*visited)[key]; ok {
				return cached
			}
		} else {
			*visited = make(map[sanitizeVisitKey]reflect.Value, 4)
		}
		dst := reflect.MakeSlice(rv.Type(), ln, ln)
		(*visited)[key] = dst
		for i := 0; i < ln; i++ {
			normElem := normalizeValue(rv.Index(i), visited, maps)
			if normElem.IsValid() && normElem.Type().AssignableTo(dst.Index(i).Type()) {
				dst.Index(i).Set(normElem)
			}
		}
		return dst

	case reflect.Array:
		if hasCustomMarshaler(rv) {
			return rv
		}
		ln := rv.Len()
		if ln == 0 {
			return rv
		}
		dst := reflect.New(rv.Type()).Elem()
		for i := 0; i < ln; i++ {
			normElem := normalizeValue(rv.Index(i), visited, maps)
			if normElem.IsValid() && normElem.Type().AssignableTo(dst.Index(i).Type()) {
				dst.Index(i).Set(normElem)
			}
		}
		return dst

	case reflect.Map:
		if hasCustomMarshaler(rv) {
			return rv
		}
		if maps && rv.IsNil() {
			return reflect.MakeMap(rv.Type())
		}
		if rv.IsNil() || rv.Len() == 0 {
			return rv
		}
		key := sanitizeVisitKey{ptr: rv.Pointer(), typ: rv.Type()}
		if *visited != nil {
			if cached, ok := (*visited)[key]; ok {
				return cached
			}
		} else {
			*visited = make(map[sanitizeVisitKey]reflect.Value, 4)
		}
		dst := reflect.MakeMapWithSize(rv.Type(), rv.Len())
		(*visited)[key] = dst
		iter := rv.MapRange()
		for iter.Next() {
			normVal := normalizeValue(iter.Value(), visited, maps)
			if normVal.IsValid() && normVal.Type().AssignableTo(rv.Type().Elem()) {
				dst.SetMapIndex(iter.Key(), normVal)
			} else {
				dst.SetMapIndex(iter.Key(), reflect.Zero(rv.Type().Elem()))
			}
		}
		return dst

	default:
		return rv
	}
}

func hasCustomMarshaler(rv reflect.Value) bool {
	t := rv.Type()
	if t.Implements(jsonMarshalerType) || t.Implements(textMarshalerType) {
		return true
	}
	if rv.Kind() != reflect.Ptr {
		pt := reflect.PointerTo(t)
		if pt.Implements(jsonMarshalerType) || pt.Implements(textMarshalerType) {
			return true
		}
	}
	return false
}

func isByteSliceType(t reflect.Type) bool {
	if t.Kind() != reflect.Slice {
		return false
	}
	elem := t.Elem()
	return elem.Kind() == reflect.Uint8 &&
		!elem.Implements(jsonMarshalerType) &&
		!elem.Implements(textMarshalerType)
}
