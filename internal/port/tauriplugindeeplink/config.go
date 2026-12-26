//go:build (darwin && !ios) || windows || (linux && !android)

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-deep-link 2.6.3, src/config.rs, and DeepLinkProtocol of tauri-utils 2.10.4.

package tauriplugindeeplink

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
)

// config is Config. What it has for phones is only checked.
type config struct{ schemes []string }

func (c *config) UnmarshalJSON(data []byte) error {
	fields, err := serdejson.DecodeStruct(data, optional("mobile", "desktop")...)
	if err != nil {
		return err
	}
	if v, ok := fields["mobile"]; ok {
		if _, err := listOf(v, associatedDomain); err != nil {
			return err
		}
	}
	if v, ok := fields["desktop"]; ok {
		if c.schemes, err = serdejson.Untagged(v, protocol, func(v any) ([]string, error) {
			protocols, err := listOf(v, protocol)
			return slices.Concat(protocols...), err
		}); err != nil {
			return errors.New("data did not match any variant of untagged enum DesktopProtocol")
		}
	}
	return nil
}

func optional(names ...string) (fields []serdejson.Field) {
	for _, name := range names {
		fields = append(fields, serdejson.Field{Name: name, Default: true})
	}
	return fields
}

func listOf[T any](v any, read func(any) (T, error)) ([]T, error) {
	items, ok := v.([]any)
	if !ok {
		return nil, unexpected(v, "a sequence")
	}
	list := make([]T, len(items))
	for i, item := range items {
		var err error
		if list[i], err = read(item); err != nil {
			return nil, err
		}
	}
	return list, nil
}

func unexpected(v any, want string) error {
	got := "map"
	switch t := v.(type) {
	case nil:
		got = "null"
	case bool:
		got = fmt.Sprintf("boolean `%t`", t)
	case string:
		got = "string " + serdejson.Quote(t)
	case []any:
		got = "sequence"
	case json.Number, float64, int64, uint64:
		got = fmt.Sprintf("integer `%v`", t)
	}
	return fmt.Errorf("invalid type: %s, expected %s", got, want)
}

// associatedDomain checks an AssociatedDomain.
func associatedDomain(v any) (none struct{}, err error) {
	lists := []string{"scheme", "path", "pathPattern", "pathPrefix", "pathSuffix"}
	fields := optional("scheme", "host", "path", "pathPattern", "pathPrefix", "pathSuffix", "appLink")
	for i := range fields {
		if alias := map[string]string{"pathPattern": "path-pattern", "pathPrefix": "path-prefix", "pathSuffix": "path-suffix", "appLink": "app-link"}[fields[i].Name]; alias != "" {
			fields[i].Aliases = []string{alias}
		}
	}
	domain, err := serdejson.Struct(v, fields...)
	if err != nil {
		return none, err
	}
	for _, name := range lists {
		if v, ok := domain[name]; ok {
			if _, err := listOf(v, serdejson.String); err != nil {
				return none, err
			}
		}
	}
	if v := domain["host"]; v != nil {
		host, err := serdejson.String(v)
		if err != nil {
			return none, err
		}
		if scheme, _, ok := strings.Cut(host, "://"); ok {
			return none, fmt.Errorf("host `%s` cannot start with a scheme, please remove the `%s://` prefix", host, scheme)
		}
	}
	if v := domain["appLink"]; v != nil {
		if _, ok := v.(bool); !ok {
			return none, unexpected(v, "a boolean")
		}
	}
	return none, nil
}

// protocol returns the schemes of a DeepLinkProtocol. Its errors are never seen.
func protocol(v any) (schemes []string, err error) {
	if o, ok := v.(*serdejson.Object); ok {
		for _, pair := range o.Pairs {
			if !slices.Contains([]string{"schemes", "domains", "name", "role"}, pair.Key) {
				return nil, errors.New("unknown field")
			}
		}
	}
	p, err := serdejson.Struct(v, serdejson.Field{Name: "schemes", Default: true}, serdejson.Field{Name: "domains", Default: true},
		serdejson.Field{Name: "name", Optional: true}, serdejson.Field{Name: "role", Default: true})
	if err != nil {
		return nil, err
	}
	if v, ok := p["schemes"]; ok {
		if schemes, err = listOf(v, serdejson.String); err != nil {
			return nil, err
		}
	}
	if v, ok := p["domains"]; ok {
		if _, err := listOf(v, serdejson.String); err != nil {
			return nil, err
		}
	}
	if v := p["name"]; v != nil {
		if _, err := serdejson.String(v); err != nil {
			return nil, err
		}
	}
	if v, ok := p["role"]; ok {
		if role, _ := v.(string); !slices.Contains([]string{"Editor", "Viewer", "Shell", "QLGenerator", "None"}, role) {
			return nil, errors.New("unknown variant")
		}
	}
	return schemes, nil
}
