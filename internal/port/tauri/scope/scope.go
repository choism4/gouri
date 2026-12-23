// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/scope/mod.rs.

package scope

// ScopeEventID is the unique id of a scope event, matching tauri::scope::ScopeEventId.
type ScopeEventID = uint32

// Scopes holds managed state for core scopes in a Tauri application.
// Matches tauri::scope::Scopes.
type Scopes struct {
	AssetProtocol *Scope
}

// AllowDirectory allows a directory on the managed scopes.
func (s *Scopes) AllowDirectory(path string, recursive bool) error {
	if s != nil && s.AssetProtocol != nil {
		return s.AssetProtocol.AllowDirectory(path, recursive)
	}
	return nil
}

// AllowFile allows a file on the managed scopes.
func (s *Scopes) AllowFile(path string) error {
	if s != nil && s.AssetProtocol != nil {
		return s.AssetProtocol.AllowFile(path)
	}
	return nil
}

// ForbidFile forbids a file on the managed scopes.
func (s *Scopes) ForbidFile(path string) error {
	if s != nil && s.AssetProtocol != nil {
		return s.AssetProtocol.ForbidFile(path)
	}
	return nil
}
