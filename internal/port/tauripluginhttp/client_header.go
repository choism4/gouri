// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-http 2.9.0, src/commands.rs.

package tauripluginhttp

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/url"
)

// Since 2.9, read_client_config deserializes the header directly from bytes.
// Field order, ignored values and error positions are visible to the caller.
// Older versions pass a buffered command argument to jsonConfig.decode.
func (c *clientConfig) headerSelection() *serdejson.Selection {
	p := new(proxy)
	d := new(dangerousSettings)
	return headerStruct("ClientConfig", nil,
		headerField{"method", false, scalar(&c.method)},
		headerField{"url", false, &serdejson.Selection{Visit: c.url.visit}},
		headerField{"headers", false, c.headerList()},
		headerField{"connectTimeout", true, scalar(&c.connectTimeout)},
		headerField{"maxRedirections", true, scalar(&c.maxRedirections)},
		headerField{"proxy", true, headerStruct("Proxy", func() { c.proxy = p },
			headerField{"all", true, proxyValue(&p.all)},
			headerField{"http", true, proxyValue(&p.http)},
			headerField{"https", true, proxyValue(&p.https)})},
		headerField{"danger", true, headerStruct("DangerousSettings", func() { c.danger = d },
			headerField{"acceptInvalidCerts", false, scalar(&d.acceptInvalidCerts)},
			headerField{"acceptInvalidHostnames", false, scalar(&d.acceptInvalidHostnames)})})
}

type headerField struct {
	name     string
	optional bool
	value    *serdejson.Selection
}

// A positional representation must supply a slot even for an Option.
func headerStruct(name string, present func(), fields ...headerField) *serdejson.Selection {
	def := make([]serdejson.Field, len(fields))
	for i, f := range fields {
		def[i] = serdejson.Field{Name: f.name, Optional: f.optional}
	}
	return &serdejson.Selection{
		Fields: def, MaxElements: len(fields),
		Member: func(key string) *serdejson.Selection {
			for _, f := range fields {
				if key == f.name {
					return f.value
				}
			}
			return nil
		},
		Element: func(i int) *serdejson.Selection { return fields[i].value },
		Visit: func(v any) error {
			if v == nil && present != nil {
				return nil
			}
			switch v.(type) {
			case *serdejson.Object, []any:
				if _, err := serdejson.NamedStruct(v, name, def...); err != nil {
					return err
				}
				if present != nil {
					present()
				}
				return nil
			default:
				return ipc.InvalidType(v, "struct "+name)
			}
		},
	}
}

func scalar(dst any) *serdejson.Selection {
	return &serdejson.Selection{Visit: func(v any) error { return ipc.DecodeValue(v, dst) }}
}

func proxyValue(dst **urlOrConfig) *serdejson.Selection {
	s := scalar(dst)
	s.Untagged = true
	return s
}

func (a *address) visit(v any) error {
	text, ok := v.(string)
	if !ok {
		return ipc.InvalidType(v, "a string representing an URL")
	}
	var err error
	if a.URL, err = url.Parse(text); err != nil {
		return fmt.Errorf("%w: %s", err, ipc.DebugString(text))
	}
	return nil
}

// headers is a Vec<(String, String)>.
func (c *clientConfig) headerList() *serdejson.Selection {
	var pair [2]string
	values := [2]*serdejson.Selection{scalar(&pair[0]), scalar(&pair[1])}
	item := &serdejson.Selection{
		MaxElements: 2,
		Element:     func(i int) *serdejson.Selection { return values[i] },
		Visit: func(v any) error {
			const expected = "a tuple of size 2"
			items, ok := v.([]any)
			if !ok {
				return ipc.InvalidType(v, expected)
			}
			if len(items) != 2 {
				return fmt.Errorf("invalid length %d, expected %s", len(items), expected)
			}
			c.headers = append(c.headers, pair)
			return nil
		},
	}
	return &serdejson.Selection{
		Element: func(int) *serdejson.Selection { return item },
		Visit: func(v any) error {
			if _, ok := v.([]any); !ok {
				return ipc.InvalidType(v, "a sequence")
			}
			return nil
		},
	}
}
