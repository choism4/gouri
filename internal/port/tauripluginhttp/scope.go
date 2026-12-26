// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-http 2.9.0, src/scope.rs.

package tauripluginhttp

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/urlpattern"
)

// entry is Entry.
type entry = *urlpattern.URLPattern

func parseURLPattern(s string) (entry, error) {
	init, err := urlpattern.ParseConstructorString(s, nil)
	if err != nil {
		return nil, err
	}
	all := "*"
	for _, part := range []**string{&init.Search, &init.Hash, &init.Pathname} {
		if *part == nil || **part == "" || part == &init.Pathname && **part == "/" {
			*part = &all
		}
	}
	return urlpattern.Parse(init, urlpattern.Options{})
}

func decodeEntry(raw acl.Value) (entry, error) {
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var text *string
	var object struct {
		URL *string `json:"url"`
	}
	if json.Unmarshal(data, &text) != nil || text == nil {
		if json.Unmarshal(data, &object) != nil || object.URL == nil {
			return nil, errors.New("data did not match any variant of untagged enum EntryRaw")
		}
		text = object.URL
	}
	pattern, err := parseURLPattern(*text)
	if err != nil {
		return nil, fmt.Errorf("`%s` is not a valid URL pattern: %w", *text, err)
	}
	return pattern, nil
}

// scope is Scope.
type scope struct{ allowed, denied []*entry }

func scopeOf(c *plugincommand.Call) (scope, error) {
	if c.App == nil || c.App.Authority() == nil {
		return scope{}, nil
	}
	command, err := ipc.ResolveCommandScope(c.App.Authority(), c.Invoke.ACL, decodeEntry)
	if err != nil {
		return scope{}, err
	}
	name := "http"
	global, err := ipc.ResolveGlobalScope(c.App.Authority(), &name, decodeEntry)
	if err != nil {
		return scope{}, err
	}
	return scope{append(command.Allows(), global.Allows()...), append(command.Denies(), global.Denies()...)}, nil
}

func (s scope) isAllowed(u *url.URL) bool {
	matches := func(e *entry) bool { return (*e).TestURL(u) }
	return !slices.ContainsFunc(s.denied, matches) && slices.ContainsFunc(s.allowed, matches)
}

// urlNotAllowed is Error::UrlNotAllowed.
type urlNotAllowed struct{ url *url.URL }

func (e urlNotAllowed) Error() string {
	return "url not allowed on the configured scope: " + e.url.String()
}
