package ipc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestHeadersAndRawBinaryIPC(t *testing.T) {
	r := NewRouter()
	r.Bind("echo_raw", func(ctx context.Context, args json.RawMessage) (any, error) {
		hdr, ok := HeaderFromContext(ctx, "X-Custom-Header")
		if !ok || hdr != "hello" {
			t.Fatalf("expected header hello, got %q (ok=%v)", hdr, ok)
		}
		raw, ok := DecodeRawBody(args)
		if !ok {
			t.Fatalf("expected raw body, got %s", string(args))
		}
		return BinaryResponse(append([]byte("ok:"), raw...)), nil
	})

	payload, _ := json.Marshal(map[string]any{
		"id":          "req_bin_1",
		"cmd":         "echo_raw",
		"windowLabel": "main",
		"headers":     map[string]string{"x-custom-header": "hello"},
		"args":        map[string]string{RawBodyKey: base64.StdEncoding.EncodeToString([]byte{1, 2, 3, 4})},
	})

	resp := r.HandleRaw(context.Background(), payload)
	if !resp.OK {
		t.Fatalf("HandleRaw failed: %s", resp.Error)
	}
	m, ok := resp.Data.(map[string]string)
	if !ok {
		t.Fatalf("expected map[string]string, got %T", resp.Data)
	}
	decoded, err := base64.StdEncoding.DecodeString(m[BinaryResponseKey])
	if err != nil {
		t.Fatalf("decode binary response: %v", err)
	}
	if !bytes.Equal(decoded, []byte{'o', 'k', ':', 1, 2, 3, 4}) {
		t.Fatalf("unexpected decoded bytes: %v", decoded)
	}

	js, err := FormatChannelBinaryCallJS(7, []byte("chunk"))
	if err != nil {
		t.Fatalf("FormatChannelBinaryCallJS: %v", err)
	}
	if !strings.Contains(js, "runCallback(7,") || !strings.Contains(js, "decodeBinary") {
		t.Fatalf("unexpected channel binary JS: %s", js)
	}
}
