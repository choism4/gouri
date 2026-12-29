package tauricmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

func TestEncodeResponse(t *testing.T) {
	for _, input := range []any{[]byte{0, 255}, Bytes{0, 255}, ipc.NewRawBinary([]byte{0, 255}, "image/png")} {
		got, err := EncodeResponse(input, nil)
		raw, ok := got.(ipc.RawBinary)
		if err != nil || !ok || !bytes.Equal(raw.Data, []byte{0, 255}) {
			t.Errorf("response %T: %#v %v", input, got, err)
		}
	}
	for _, input := range []any{`{"hello":true}`, json.RawMessage(`{"hello":true}`)} {
		got, err := EncodeResponse(input, nil)
		data, ok := got.(json.RawMessage)
		if err != nil || !ok || string(data) != `{"hello":true}` {
			t.Errorf("response %T: %#v %v", input, got, err)
		}
	}
	if _, err := EncodeResponse("invalid", nil); err == nil {
		t.Error("accepted invalid JSON")
	}
	failure := errors.New("rejected")
	if v, err := EncodeResponse([]byte{1}, failure); v != nil || err != failure {
		t.Errorf("response %#v %v", v, err)
	}
}
