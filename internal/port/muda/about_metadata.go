// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/about_metadata.rs.
// The Cargo-specific from_cargo_metadata! macro is not applicable in Go.

package muda

import (
	"fmt"
	"slices"
)

// AboutMetadata holds application metadata for the predefined About dialog. A nil field is None;
// Authors tells nil from empty. It owns its Icon, so it needs a Close if it has one.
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
	out.Authors = slices.Clone(m.Authors)
	out.Icon = cloneIcon(m.Icon)
	return out
}

// Close gives up the icon.
func (m AboutMetadata) Close() {
	if m.Icon != nil {
		m.Icon.Close()
	}
}

// cloneIcon returns another owner of icon, or nil if there is none.
func cloneIcon(icon *Icon) *Icon {
	if icon == nil {
		return nil
	}
	cp := icon.Clone()
	if cp.ref == nil {
		return nil
	}
	return &cp
}

func cloneStrPtr(s *string) *string {
	if s == nil {
		return nil
	}
	cp := *s
	return &cp
}

// AboutMetadataBuilder builds an AboutMetadata value. Like every builder of this package it owns the
// icon it was given: Build hands it over, and a builder that is not built needs a Close. Both leave
// the builder as new, since upstream consumes it. Clone it to build more than once.
type AboutMetadataBuilder struct {
	meta AboutMetadata
}

// NewAboutMetadataBuilder creates a new AboutMetadataBuilder.
func NewAboutMetadataBuilder() *AboutMetadataBuilder {
	return &AboutMetadataBuilder{}
}

func (b *AboutMetadataBuilder) Name(name *string) *AboutMetadataBuilder {
	b.meta.Name = cloneStrPtr(name)
	return b
}
func (b *AboutMetadataBuilder) Version(version *string) *AboutMetadataBuilder {
	b.meta.Version = cloneStrPtr(version)
	return b
}
func (b *AboutMetadataBuilder) ShortVersion(shortVersion *string) *AboutMetadataBuilder {
	b.meta.ShortVersion = cloneStrPtr(shortVersion)
	return b
}
func (b *AboutMetadataBuilder) Authors(authors []string) *AboutMetadataBuilder {
	b.meta.Authors = slices.Clone(authors)
	return b
}
func (b *AboutMetadataBuilder) Comments(comments *string) *AboutMetadataBuilder {
	b.meta.Comments = cloneStrPtr(comments)
	return b
}
func (b *AboutMetadataBuilder) Copyright(copyright *string) *AboutMetadataBuilder {
	b.meta.Copyright = cloneStrPtr(copyright)
	return b
}
func (b *AboutMetadataBuilder) License(license *string) *AboutMetadataBuilder {
	b.meta.License = cloneStrPtr(license)
	return b
}
func (b *AboutMetadataBuilder) Website(website *string) *AboutMetadataBuilder {
	b.meta.Website = cloneStrPtr(website)
	return b
}
func (b *AboutMetadataBuilder) WebsiteLabel(websiteLabel *string) *AboutMetadataBuilder {
	b.meta.WebsiteLabel = cloneStrPtr(websiteLabel)
	return b
}
func (b *AboutMetadataBuilder) Credits(credits *string) *AboutMetadataBuilder {
	b.meta.Credits = cloneStrPtr(credits)
	return b
}

// Icon sets the icon, of which the builder becomes another owner.
func (b *AboutMetadataBuilder) Icon(icon *Icon) *AboutMetadataBuilder {
	icon = cloneIcon(icon)
	b.meta.Close()
	b.meta.Icon = icon
	return b
}

// Clone returns an independent builder with the same values.
func (b *AboutMetadataBuilder) Clone() *AboutMetadataBuilder {
	return &AboutMetadataBuilder{meta: b.meta.Clone()}
}

// Close gives up a builder that will not be built.
func (b *AboutMetadataBuilder) Close() {
	b.meta.Close()
	*b = AboutMetadataBuilder{}
}

// Build returns the metadata, which owns the icon now.
func (b *AboutMetadataBuilder) Build() AboutMetadata {
	meta := b.meta
	*b = AboutMetadataBuilder{}
	return meta
}
