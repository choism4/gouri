// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriutils

import (
	"errors"
	"slices"

	"github.com/choism4/gouri/internal/port/serdejson"
)

// DecodeDeepLinkProtocols accepts the desktop value from plugins.deep-link.
// Both tauri-cli and the runtime plugin accept a DeepLinkProtocol or a list.
// Keep the groups and their metadata until the target platform is known.
func DecodeDeepLinkProtocols(v any) ([]DeepLinkProtocol, error) {
	single := func(v any) ([]DeepLinkProtocol, error) {
		p, err := decodeDeepLinkProtocol(v)
		return []DeepLinkProtocol{p}, err
	}
	list := func(v any) ([]DeepLinkProtocol, error) {
		items, err := serdeExpectArray(v)
		if err != nil {
			return nil, err
		}
		protocols := make([]DeepLinkProtocol, len(items))
		for i, item := range items {
			if protocols[i], err = decodeDeepLinkProtocol(item); err != nil {
				return nil, err
			}
		}
		return protocols, nil
	}
	return serdejson.Untagged(v, single, list)
}

func decodeDeepLinkProtocol(v any) (DeepLinkProtocol, error) {
	if o, ok := v.(*serdejson.Object); ok {
		for _, pair := range o.Pairs {
			if !slices.Contains([]string{"schemes", "domains", "name", "role"}, pair.Key) {
				return DeepLinkProtocol{}, errors.New("unknown field")
			}
		}
	}
	p, err := serdejson.Struct(v, serdejson.Field{Name: "schemes", Default: true}, serdejson.Field{Name: "domains", Default: true},
		serdejson.Field{Name: "name", Optional: true}, serdejson.Field{Name: "role", Default: true})
	if err != nil {
		return DeepLinkProtocol{}, err
	}
	out := DeepLinkProtocol{Role: BundleTypeRoleEditor}
	if v, ok := p["schemes"]; ok {
		if out.Schemes, err = serdeExpectStringSlice(v); err != nil {
			return DeepLinkProtocol{}, err
		}
	}
	if v, ok := p["domains"]; ok {
		if out.Domains, err = serdeExpectStringSlice(v); err != nil {
			return DeepLinkProtocol{}, err
		}
	}
	if out.Name, err = serdeExpectOptString(p["name"]); err != nil {
		return DeepLinkProtocol{}, err
	}
	if v, ok := p["role"]; ok {
		if out.Role, err = decodeBundleTypeRole(v); err != nil {
			return DeepLinkProtocol{}, err
		}
	}
	return out, nil
}
