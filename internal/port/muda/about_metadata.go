// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/about_metadata.rs.
// The Cargo-specific from_cargo_metadata! macro is not applicable in Go.

package muda

import "fmt"

// AboutMetadata holds application metadata for the predefined About dialog.
type AboutMetadata struct {
	Name         *string
	Version      *string
	ShortVersion *string
	Authors      []string
	Comments     *string
	Copyright    *string
	License      *string
	Website      *string
	WebsiteLabel *string
	Credits      *string
	Icon         *Icon
}

// FullVersion matches AboutMetadata::full_version (src/about_metadata.rs:64).
func (m AboutMetadata) FullVersion() (string, bool) {
	if m.Version == nil {
		return "", false
	}
	if m.ShortVersion != nil {
		return fmt.Sprintf("%s (%s)", *m.Version, *m.ShortVersion), true
	}
	return *m.Version, true
}

// Clone returns a copy of m with string pointers and Authors slice copied,
// and Icon retained via Clone() when present.
func (m AboutMetadata) Clone() AboutMetadata {
	out := AboutMetadata{
		Name:         cloneStrPtr(m.Name),
		Version:      cloneStrPtr(m.Version),
		ShortVersion: cloneStrPtr(m.ShortVersion),
		Comments:     cloneStrPtr(m.Comments),
		Copyright:    cloneStrPtr(m.Copyright),
		License:      cloneStrPtr(m.License),
		Website:      cloneStrPtr(m.Website),
		WebsiteLabel: cloneStrPtr(m.WebsiteLabel),
		Credits:      cloneStrPtr(m.Credits),
	}
	if m.Authors != nil {
		out.Authors = append([]string(nil), m.Authors...)
	}
	if m.Icon != nil {
		ic := m.Icon.Clone()
		out.Icon = &ic
	}
	return out
}

func cloneStrPtr(s *string) *string {
	if s == nil {
		return nil
	}
	cp := *s
	return &cp
}

// AboutMetadataBuilder builds an AboutMetadata value.
type AboutMetadataBuilder struct {
	meta AboutMetadata
}

// NewAboutMetadataBuilder creates a new AboutMetadataBuilder.
func NewAboutMetadataBuilder() AboutMetadataBuilder {
	return AboutMetadataBuilder{}
}

func (b AboutMetadataBuilder) Name(name *string) AboutMetadataBuilder {
	b.meta.Name = cloneStrPtr(name)
	return b
}
func (b AboutMetadataBuilder) Version(version *string) AboutMetadataBuilder {
	b.meta.Version = cloneStrPtr(version)
	return b
}
func (b AboutMetadataBuilder) ShortVersion(shortVersion *string) AboutMetadataBuilder {
	b.meta.ShortVersion = cloneStrPtr(shortVersion)
	return b
}
func (b AboutMetadataBuilder) Authors(authors []string) AboutMetadataBuilder {
	if authors == nil {
		b.meta.Authors = nil
	} else {
		b.meta.Authors = append([]string(nil), authors...)
	}
	return b
}
func (b AboutMetadataBuilder) Comments(comments *string) AboutMetadataBuilder {
	b.meta.Comments = cloneStrPtr(comments)
	return b
}
func (b AboutMetadataBuilder) Copyright(copyright *string) AboutMetadataBuilder {
	b.meta.Copyright = cloneStrPtr(copyright)
	return b
}
func (b AboutMetadataBuilder) License(license *string) AboutMetadataBuilder {
	b.meta.License = cloneStrPtr(license)
	return b
}
func (b AboutMetadataBuilder) Website(website *string) AboutMetadataBuilder {
	b.meta.Website = cloneStrPtr(website)
	return b
}
func (b AboutMetadataBuilder) WebsiteLabel(websiteLabel *string) AboutMetadataBuilder {
	b.meta.WebsiteLabel = cloneStrPtr(websiteLabel)
	return b
}
func (b AboutMetadataBuilder) Credits(credits *string) AboutMetadataBuilder {
	b.meta.Credits = cloneStrPtr(credits)
	return b
}
func (b AboutMetadataBuilder) Icon(icon *Icon) AboutMetadataBuilder {
	if icon == nil {
		b.meta.Icon = nil
	} else {
		ic := icon.Clone()
		b.meta.Icon = &ic
	}
	return b
}

// Build returns the constructed AboutMetadata, transferring ownership of any
// Icon retained by the builder's Icon() setter (matching upstream `self.0`).
func (b AboutMetadataBuilder) Build() AboutMetadata {
	return b.meta
}
