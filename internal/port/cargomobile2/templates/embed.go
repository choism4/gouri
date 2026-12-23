// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Embedded templates from cargo-mobile2 0.22.5, templates/{apps,platforms}.

package templates

import "embed"

// Templates embeds all 79 cargo-mobile2 app and platform templates (including dotfiles).
//
//go:embed all:apps all:platforms
var Templates embed.FS
