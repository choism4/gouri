// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-websocket 2.5.0, src/lib.rs.

// Package tauripluginwebsocket translates tauri-plugin-websocket 2.5.0.
package tauripluginwebsocket

import (
	"context"
	"crypto/tls"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"sync"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tungstenite"
)

//go:embed api-iife.js
var globalAPI string

// Builder is Builder. Without TLS the certificates of the system decide, see Departures in port/ARCHITECTURE.md.
type Builder struct{ TLS *tls.Config }

// connections is ConnectionManager.
type connections struct {
	tls  *tls.Config
	mu   sync.Mutex
	byID map[uint32]*tungstenite.Conn
}

// Build is build.
func (b Builder) Build() *tauri.Plugin {
	m := &connections{tls: b.TLS, byID: map[uint32]*tungstenite.Conn{}}
	return &tauri.Plugin{
		Name:      "websocket",
		GlobalAPI: globalAPI,
		ExtendAPI: plugincommand.Handler(map[string]plugincommand.Command{"connect": m.connect, "send": m.send}),
	}
}

// limit is Max. Serde takes null for the missing Option, so its None never comes from a page.
type limit uint

func (l *limit) UnmarshalJSON(data []byte) error {
	n, err := strconv.ParseUint(string(data), 10, strconv.IntSize)
	if err != nil {
		return errors.New("data did not match any variant of untagged enum Max")
	}
	*l = limit(n)
	return nil
}

// connectionConfig is ConnectionConfig. The older command has six fields,
// including two optional usize limits. Version 2.2.1 added readBufferSize
// and changed the two limits to the untagged Max enum.
type connectionConfig struct {
	readBufferSize, writeBufferSize, maxWriteBufferSize *uint
	maxMessageSize, maxFrameSize                        *uint
	acceptUnmaskedFrames                                bool // only a server looks at it
	headers                                             *[]plugincommand.StringPair
}

type originalConfig connectionConfig

func useOriginalConfig(version string) bool {
	v, err := semver.ParseVersion(version)
	return err == nil && v.Major == 2 && (v.Minor < 2 || v.Minor == 2 && v.Patch == 0)
}

func (c *originalConfig) UnmarshalJSON(data []byte) error {
	return (*connectionConfig)(c).decode(data, true)
}

func (c *connectionConfig) UnmarshalJSON(data []byte) error {
	return c.decode(data, false)
}

func (c *connectionConfig) decode(data []byte, original bool) error {
	var fields []plugincommand.Field
	if !original {
		fields = append(fields, plugincommand.Option("readBufferSize", &c.readBufferSize))
	}
	fields = append(fields, plugincommand.Option("writeBufferSize", &c.writeBufferSize),
		plugincommand.Option("maxWriteBufferSize", &c.maxWriteBufferSize))
	var message, frame *limit
	if original {
		fields = append(fields, plugincommand.Option("maxMessageSize", &c.maxMessageSize),
			plugincommand.Option("maxFrameSize", &c.maxFrameSize))
	} else {
		fields = append(fields, plugincommand.Option("maxMessageSize", &message),
			plugincommand.Option("maxFrameSize", &frame))
	}
	fields = append(fields, plugincommand.Default("acceptUnmaskedFrames", &c.acceptUnmaskedFrames),
		plugincommand.Option("headers", &c.headers))
	if err := plugincommand.DecodeStruct(data, "ConnectionConfig", fields...); err != nil {
		return err
	}
	if !original {
		c.maxMessageSize, c.maxFrameSize = (*uint)(message), (*uint)(frame)
	}
	return nil
}

// into is From<ConnectionConfig>. Keep the transport's finite defaults
// when a legacy configuration omits a frame or message limit.
func (c *connectionConfig) into() tungstenite.Config {
	config := tungstenite.DefaultConfig()
	if c == nil {
		return config
	}
	set := func(dst *uint64, src *uint) {
		if src != nil {
			*dst = uint64(*src)
		}
	}
	set(&config.ReadBufferSize, c.readBufferSize)
	set(&config.WriteBufferSize, c.writeBufferSize)
	set(&config.MaxWriteBufferSize, c.maxWriteBufferSize)
	set(&config.MaxMessageSize, c.maxMessageSize)
	set(&config.MaxFrameSize, c.maxFrameSize)
	return config
}

// CloseFrame has a capital, because an error for the page says its name.
type CloseFrame struct {
	Code   uint16 `json:"code"`
	Reason string `json:"reason"`
}

var kinds = map[string]tungstenite.Kind{"Text": tungstenite.Text, "Binary": tungstenite.Binary, "Ping": tungstenite.Ping, "Pong": tungstenite.Pong, "Close": tungstenite.Close}

// message is WebSocketMessage.
type message tungstenite.Message

func (m *message) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	var name, content any
	has := false
	switch v := v.(type) {
	case *serdejson.Object:
		found := false
		var rest *serdejson.Object
		if name, rest, found, err = serdejson.TakeTag(v, "type"); err != nil {
			return err
		} else if !found {
			return errors.New("missing field `type`")
		}
		if content, _, has, err = serdejson.TakeTag(rest, "data"); err != nil {
			return err
		}
	case []any:
		if len(v) != 2 {
			expected := "adjacently tagged enum WebSocketMessage"
			if len(v) > 2 {
				expected = "fewer elements in array"
			}
			return fmt.Errorf("invalid length %d, expected %s", len(v), expected)
		}
		name, content, has = v[0], v[1], true
	default:
		return ipc.InvalidType(v, "adjacently tagged enum WebSocketMessage")
	}
	text, ok := name.(string)
	if !ok {
		return ipc.InvalidType(name, "string or map")
	}
	if m.Kind, ok = kinds[text]; !ok {
		return plugincommand.UnknownVariant(text, []string{"Text", "Binary", "Ping", "Pong", "Close"})
	}
	if m.Kind == tungstenite.Close {
		var why *CloseFrame
		if err := ipc.DecodeValue(content, &why); err != nil {
			return err
		}
		m.Close = (*tungstenite.CloseFrame)(why)
		return nil
	}
	if !has {
		return errors.New("missing field `data`")
	}
	if m.Kind == tungstenite.Text {
		err = ipc.DecodeValue(content, &text)
		m.Data = []byte(text)
		return err
	}
	return ipc.DecodeValue(content, &m.Data)
}

func (m message) MarshalJSON() ([]byte, error) {
	var name string
	for k, kind := range kinds {
		if kind == m.Kind {
			name = k
		}
	}
	var data any
	switch m.Kind {
	case tungstenite.Text:
		data = string(m.Data)
	case tungstenite.Close:
		data = (*CloseFrame)(m.Close)
	default:
		data = json.RawMessage(numbers(m.Data))
	}
	return json.Marshal(struct {
		Type string `json:"type"`
		Data any    `json:"data"`
	}{name, data})
}

// numbers writes bytes as serde does a Vec<u8>.
func numbers(data []byte) []byte {
	out := append(make([]byte, 0, 2+4*len(data)), '[')
	for i, b := range data {
		if i > 0 {
			out = append(out, ',')
		}
		out = strconv.AppendUint(out, uint64(b), 10)
	}
	return append(out, ']')
}

func (m *connections) connect(c *plugincommand.Call) (any, error) {
	var address string
	var onMessage ipc.Channel
	var config *connectionConfig
	var old *originalConfig
	var target any = &config
	if c.App != nil && useOriginalConfig(c.App.PluginVersion("websocket")) {
		target = &old
	}
	if err := c.Args("url", &address, "onMessage", &onMessage, "config", target); err != nil {
		return nil, err
	}
	if old != nil {
		config = (*connectionConfig)(old)
	}
	reading := false
	defer func() {
		if !reading {
			onMessage.Close()
		}
	}()
	request, err := tungstenite.NewRequest(address)
	if err != nil {
		return nil, err
	}
	if config != nil && config.headers != nil {
		var parser http.TextHeaderParser
		if c.App != nil {
			parser = http.TextHeadersForVersion(c.App.PluginDependencyVersion("websocket", "http"))
		}
		for _, h := range *config.headers {
			name, err := http.ParseHeaderName(h[0])
			if err != nil {
				return nil, err
			}
			value, err := parser.Parse(h[1])
			if err != nil {
				return nil, err
			}
			request.Header.Insert(name, value)
		}
	}
	conn, err := tungstenite.Connect(context.Background(), request, config.into(), m.tls)
	if err != nil {
		return nil, err
	}
	id := rand.Uint32() //nolint:gosec // It is a name and no secret.
	m.mu.Lock()
	m.byID[id] = conn
	m.mu.Unlock()
	reading = true
	go func() {
		defer onMessage.Close()
		m.read(id, conn, func(v any) { _ = onMessage.SendValue(v) })
	}()
	return id, nil
}

// read gives the page all messages, and an error as a text. A connection that ends without a close stays in the list: what
// the page sends to it is an error of its own.
func (m *connections) read(id uint32, conn *tungstenite.Conn, send func(any)) {
	for {
		msg, err := conn.Read()
		if err == tungstenite.ErrConnectionClosed || err == tungstenite.ErrAlreadyClosed {
			return
		}
		if err != nil {
			send(err.Error())
			return
		}
		if msg.Kind == tungstenite.Close {
			m.mu.Lock()
			delete(m.byID, id)
			m.mu.Unlock()
		}
		send(message(msg))
	}
}

func (m *connections) send(c *plugincommand.Call) (any, error) {
	var id uint32
	var msg message
	if err := c.Args("id", &id, "message", &msg); err != nil {
		return nil, err
	}
	m.mu.Lock()
	conn := m.byID[id]
	m.mu.Unlock()
	if conn == nil {
		return nil, fmt.Errorf("connection not found for the given id: %d", id)
	}
	return nil, conn.Send(tungstenite.Message(msg))
}
