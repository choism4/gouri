package ipc

import (
	"context"
	"encoding/json"
	"testing"
)

func FuzzRouterHandleRaw(f *testing.F) {
	f.Add([]byte(`{"id":"1","cmd":"ping","args":{"msg":"hello"}}`))
	f.Add([]byte(`{"id":"2","cmd":"plugin:fs|read_file","args":{"path":"/etc/passwd"}}`))
	f.Add([]byte(`{`))
	f.Add([]byte(`null`))
	f.Add([]byte(`[]`))
	f.Add([]byte(`{"id":"","cmd":"","args":null}`))

	r := NewRouter()
	HandleValue(r, "ping", func(_ context.Context, a struct {
		Msg string `json:"msg"`
	}) string {
		return "pong:" + a.Msg
	})

	f.Fuzz(func(t *testing.T, raw []byte) {
		resp := r.HandleRaw(context.Background(), raw)
		// Formatting must never panic for any router response.
		_, _ = FormatResolveJS(resp)
		// Response must be JSON-encodable.
		if _, err := json.Marshal(resp); err != nil {
			t.Fatalf("HandleRaw produced non-JSON-marshalable response: %v", err)
		}
	})
}

func FuzzParseDirectIPCRequest(f *testing.F) {
	f.Add("gouri://localhost/__ipc__/ping", "gouri://localhost", []byte(`{"msg":"hi"}`))
	f.Add("gouri://localhost/__ipc__/ping", "https://evil.example", []byte{})
	f.Add("gouri://localhost/__ipc__/../secret", "", []byte(`invalid`))

	f.Fuzz(func(t *testing.T, rawURL, origin string, body []byte) {
		headers := map[string]string{}
		if origin != "" {
			headers["Origin"] = origin
		}
		_, _, _ = ParseDirectIPCRequest(rawURL, headers, body)
	})
}
