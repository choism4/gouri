// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/helpers/mod.rs.

package handlebars

import "io"

// HelperFunc is a helper function matching handlebars::HelperDef::call.
type HelperFunc func(h *Helper, r *Registry, ctx *Context, rc *RenderContext, out io.Writer) error

// Helper mirrors handlebars::Helper.
type Helper struct {
	name       string
	params     []PathAndValue
	hash       map[string]PathAndValue
	blockParam *BlockParam
	template   *Template
	inverse    *Template
	isBlock    bool
}

// Name returns the helper name.
func (h *Helper) Name() string {
	return h.name
}

// Param returns the positional parameter at idx, or nil if out of range.
func (h *Helper) Param(idx int) *PathAndValue {
	if idx < 0 || idx >= len(h.params) {
		return nil
	}
	return &h.params[idx]
}

// HashGet returns the named hash argument, or nil if absent.
func (h *Helper) HashGet(name string) *PathAndValue {
	v, ok := h.hash[name]
	if !ok {
		return nil
	}
	return &v
}

// Template returns the inner block template, or nil.
func (h *Helper) Template() *Template {
	return h.template
}

// Inverse returns the else block template, or nil.
func (h *Helper) Inverse() *Template {
	return h.inverse
}

// IsBlock reports whether this is a block helper invocation.
func (h *Helper) IsBlock() bool {
	return h.isBlock
}

// BlockParamSingle returns the single `as |v|` block param name if present.
func (h *Helper) BlockParamSingle() (string, bool) {
	if h.blockParam != nil && !h.blockParam.IsPair {
		return h.blockParam.First, true
	}
	return "", false
}

// BlockParamPair returns the pair `as |v k|` block param names if present.
func (h *Helper) BlockParamPair() (string, string, bool) {
	if h.blockParam != nil && h.blockParam.IsPair {
		return h.blockParam.First, h.blockParam.Second, true
	}
	return "", "", false
}
