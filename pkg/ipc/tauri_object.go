package ipc

import (
	"bytes"
	"fmt"

	"github.com/choism4/gouri/internal/port/serdejson"
)

// TauriObject writes a Serde record in declaration order, including the
// position of flattened records. JavaScript exposes this order through
// Object.keys and JSON.stringify. The zero value is an empty object.
type TauriObject struct {
	members []byte
	err     error
}

func (o *TauriObject) separator() {
	if len(o.members) > 0 {
		o.members = append(o.members, ',')
	}
}

// Field appends a named value. MarshalJSON reports the first encoding error.
func (o *TauriObject) Field(name string, value any) {
	if o.err != nil {
		return
	}
	raw, err := MarshalTauriJSON(value)
	if err != nil {
		o.err = err
		return
	}
	o.separator()
	o.members = append(o.members, serdejson.QuoteBytes(name)...)
	o.members = append(o.members, ':')
	o.members = append(o.members, raw...)
}

// Flatten inserts an object at the current position. An absent Option
// contributes no members. If names repeat, the page reads the last value.
func (o *TauriObject) Flatten(value any) {
	if o.err != nil {
		return
	}
	raw, err := MarshalTauriJSON(value)
	if err != nil {
		o.err = err
		return
	}
	if bytes.Equal(raw, []byte("null")) {
		return
	}
	if len(raw) < 2 || raw[0] != '{' || raw[len(raw)-1] != '}' {
		o.err = fmt.Errorf("cannot flatten %T into an object", value)
		return
	}
	if members := bytes.TrimSpace(raw[1 : len(raw)-1]); len(members) > 0 {
		o.separator()
		o.members = append(o.members, members...)
	}
}

// MarshalJSON returns the completed object or the first field error.
func (o TauriObject) MarshalJSON() ([]byte, error) {
	if o.err != nil {
		return nil, o.err
	}
	out := make([]byte, 1, len(o.members)+2)
	out[0] = '{'
	out = append(out, o.members...)
	return append(out, '}'), nil
}
