// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauripluginwebsocket

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/plugincommand/plugintest"
)

// echo sends each message back. What comes after a ! is a frame itself.
func echo(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/echo" {
		http.NotFound(w, r)
		return
	}
	conn, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", base64.StdEncoding.EncodeToString(sum[:]))
	if hello := r.Header.Get("X-Hello"); hello != "" {
		_, _ = conn.Write(append([]byte{0x81, byte(len(hello))}, hello...))
	}
	for {
		opcode, payload, err := readFrame(rw.Reader)
		if err != nil {
			return
		}
		if raw, ok := strings.CutPrefix(string(payload), "!"); ok {
			_, _ = io.WriteString(conn, raw)
		} else {
			_, _ = conn.Write(append([]byte{opcode, byte(len(payload))}, payload...))
		}
		if opcode&0xf == 8 {
			return
		}
	}
}

// readFrame reads a short frame with a mask.
func readFrame(r *bufio.Reader) (byte, []byte, error) {
	head := make([]byte, 6)
	if _, err := io.ReadFull(r, head); err != nil {
		return 0, nil, err
	}
	payload := make([]byte, head[1]&0x7f)
	_, err := io.ReadFull(r, payload)
	for i := range payload {
		payload[i] ^= head[2+i%4]
	}
	return head[0], payload, err
}

func TestPlugin(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(echo))
	defer s.Close()
	address := "ws" + strings.TrimPrefix(s.URL, "http")
	events := make(chan string, 10)
	p := &plugintest.Page{Plugin: Builder{}.Build(), Event: func(data string) { events <- data }}
	connect := func(path string, config any) string {
		t.Helper()
		return p.Call(t, "connect", map[string]any{"url": address + path, "onMessage": plugintest.Channel, "config": config})
	}
	next := func(want string) {
		t.Helper()
		select {
		case got := <-events:
			if got != want {
				t.Errorf("the page gets %s, want %s", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the page gets nothing, want", want)
		}
	}
	id, err := strconv.ParseUint(connect("/echo", map[string]any{"headers": [][]string{{"x-hello", "a"}, {"X-Hello", "b"}}}), 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	next(`{"type":"Text","data":"b"}`) // The second header takes the place of the first.
	send := func(message any) string {
		t.Helper()
		return p.Call(t, "send", map[string]any{"id": id, "message": message})
	}
	type m = map[string]any
	for _, c := range []struct {
		message any
		want    string
	}{
		{m{"type": "Text", "data": "한"}, `{"type":"Text","data":"한"}`},
		{m{"type": "Binary", "data": []int{0, 255}}, `{"type":"Binary","data":[0,255]}`},
		{m{"type": "Binary", "data": []int{}}, `{"type":"Binary","data":[]}`},
		{m{"type": "Ping", "data": []int{1}}, `{"type":"Ping","data":[1]}`}, // The answer to it comes back too.
		{nil, `{"type":"Pong","data":[1]}`},
		{m{"type": "Pong", "data": []int{2}}, `{"type":"Pong","data":[2]}`},
		{[]any{"Text", "x"}, `{"type":"Text","data":"x"}`},
	} {
		if c.message != nil {
			if got := send(c.message); got != "null" {
				t.Errorf("%v: %s", c.message, got)
			}
		}
		next(c.want)
	}
	for message, want := range map[any]string{
		`x`:                                      "invalid type: string \"x\", expected adjacently tagged enum WebSocketMessage",
		&m{"data": "x"}:                          "missing field `type`",
		&m{"type": "Text"}:                       "missing field `data`",
		&m{"type": 1, "data": 1}:                 "invalid type: integer `1`, expected string or map",
		&m{"type": "text"}:                       "unknown variant `text`, expected one of `Text`, `Binary`, `Ping`, `Pong`, `Close`",
		&m{"type": "Text", "data": 1}:            "invalid type: integer `1`, expected a string",
		&m{"type": "Binary", "data": []int{256}}: "invalid value: integer `256`, expected u8",
		&m{"type": "Close", "data": m{"code": 1000}}: "missing field `reason`",
		&m{"type": "Close", "data": "x"}:             "invalid type: string \"x\", expected struct CloseFrame",
		&[]any{"Text"}:                               "invalid length 1, expected adjacently tagged enum WebSocketMessage",
		&[]any{"Text", "a", "b"}:                     "invalid length 3, expected fewer elements in array",
	} {
		if got := send(message); got != "error invalid args `message` for command `send`: "+want {
			t.Errorf("%v: %s, want %s", message, got, want)
		}
	}
	if got := send(m{"type": "Close", "data": m{"code": 1000, "reason": "bye"}}); got != "null" {
		t.Error(got)
	}
	next(`{"type":"Close","data":{"code":1000,"reason":"bye"}}`)
	missing := fmt.Sprintf("error connection not found for the given id: %d", id)
	if got := send(m{"type": "Text", "data": "x"}); got != missing {
		t.Errorf("%s, want %s", got, missing)
	}

	for _, c := range []struct {
		path   string
		config any
		want   string
	}{
		{"/", nil, "error HTTP error: 404 Not Found"},
		{" ", nil, "error HTTP format error: invalid uri character"},
		{"/echo", m{"headers": [][]string{{"a b", "c"}}}, "error invalid HTTP header name"},
		{"/echo", m{"headers": [][]string{{"a", "\n"}}}, "error failed to parse header value"},
		{"/echo", m{"headers": [][]string{{"a", "é"}}}, "error failed to parse header value"},
		{"/echo", m{"maxFrameSize": -1}, "error invalid args `config` for command `connect`: data did not match any variant of untagged enum Max"},
		{"/echo", m{"headers": [][]string{{"name"}}}, "error invalid args `config` for command `connect`: invalid length 1, expected a tuple of size 2"},
		{"/echo", m{"headers": []any{5}}, "error invalid args `config` for command `connect`: invalid type: integer `5`, expected a tuple of size 2"},
		{"/echo", m{"writeBufferSize": 1.5}, "error invalid args `config` for command `connect`: invalid type: floating point `1.5`, expected usize"},
		{"/echo", m{"readBufferSize": -1}, "error invalid args `config` for command `connect`: invalid value: integer `-1`, expected usize"},
		{"/echo", m{"maxWriteBufferSize": 5}, "error WebSocketConfig::max_write_buffer_size must be greater than write_buffer_size, see WebSocketConfig docs`"},
	} {
		if got := connect(c.path, c.config); got != c.want {
			t.Errorf("%s %v: %s, want %s", c.path, c.config, got, c.want)
		}
	}

	// An error of the connection is a text for the page, which can still send then.
	id, err = strconv.ParseUint(connect("/echo", m{"maxMessageSize": 3, "maxFrameSize": nil, "readBufferSize": 0, "writeBufferSize": 0, "acceptUnmaskedFrames": true}), 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	if got := send(m{"type": "Text", "data": "four"}); got != "null" {
		t.Error(got)
	}
	next(`"Space limit exceeded: Message too long: 4 > 3"`)
	if got := send(m{"type": "Close"}); got != "null" {
		t.Error(got)
	}
	if got := send(m{"type": "Close"}); got != "error WebSocket protocol error: Sending after closing is not allowed" {
		t.Error(got)
	}
	if id, err = strconv.ParseUint(connect("/echo", nil), 10, 32); err != nil {
		t.Fatal(err)
	}
	if got := send(m{"type": "Binary", "data": []int{'!', 0xc1, 0}}); got != "null" {
		t.Error(got)
	}
	next(`"WebSocket protocol error: Reserved bits are non-zero"`)
}

func TestConnectionConfig(t *testing.T) {
	var c connectionConfig
	if err := json.Unmarshal([]byte(`{"readBufferSize":1024,"writeBufferSize":2048,"maxWriteBufferSize":3072,"maxMessageSize":40,"maxFrameSize":20,"headers":[["x-label","value"]]}`), &c); err != nil {
		t.Fatal(err)
	}
	got := c.into()
	if got.ReadBufferSize != 1024 || got.WriteBufferSize != 2048 || got.MaxWriteBufferSize != 3072 || got.MaxMessageSize != 40 || got.MaxFrameSize != 20 || c.headers == nil || (*c.headers)[0][1] != "value" {
		t.Fatalf("config: %+v, headers %v", got, c.headers)
	}
}

func TestOriginalConnectionConfig(t *testing.T) {
	for v, want := range map[string]bool{"": false, "invalid": false, "1.0.0": false, "2.0.1": true, "2.2.0": true, "2.2.1": false, "2.5.1": false} {
		if useOriginalConfig(v) != want {
			t.Errorf("version %q, want original=%t", v, want)
		}
	}
	for _, tc := range []struct{ input, want string }{
		{`{"maxMessageSize":"none"}`, `invalid type: string "none", expected usize`},
		{`{"maxFrameSize":-1}`, "invalid value: integer `-1`, expected usize"},
		{`{"maxWriteBufferSize":true}`, "invalid type: boolean `true`, expected usize"},
		{`[]`, "invalid length 0, expected struct ConnectionConfig with 6 elements"},
	} {
		var cfg originalConfig
		if err := json.Unmarshal([]byte(tc.input), &cfg); err == nil || err.Error() != tc.want {
			t.Errorf("%s: got %v, want %s", tc.input, err, tc.want)
		}
	}
	for _, input := range []string{`{"readBufferSize":-4,"writeBufferSize":512,"maxMessageSize":29,"maxFrameSize":20}`, `[512,null,29,20,false,null]`} {
		var cfg originalConfig
		if err := json.Unmarshal([]byte(input), &cfg); err != nil {
			t.Fatal(err)
		}
		got := (*connectionConfig)(&cfg).into()
		if cfg.readBufferSize != nil || got.WriteBufferSize != 512 || got.MaxMessageSize != 29 || got.MaxFrameSize != 20 {
			t.Errorf("config %s: %+v", input, got)
		}
	}
	// Missing limits keep the same transport bounds as a connection with no options.
	if (&connectionConfig{}).into() != (*connectionConfig)(nil).into() {
		t.Fatal("empty config changed defaults")
	}
}
