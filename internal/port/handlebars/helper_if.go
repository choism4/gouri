// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/helpers/helper_if.rs.

package handlebars

import "io"

func makeIfHelper(positive bool) HelperFunc {
	return func(h *Helper, r *Registry, ctx *Context, rc *RenderContext, out io.Writer) error {
		param := h.Param(0)
		if param == nil {
			return errParamNotFoundForIndex("if", 0)
		}
		includeZero := false
		if hz := h.HashGet("includeZero"); hz != nil {
			if b, ok := AsBool(hz.Value()); ok {
				includeZero = b
			}
		}

		value := IsTruthy(param.Value(), includeZero)
		if !positive {
			value = !value
		}

		var tmpl *Template
		if value {
			tmpl = h.Template()
		} else {
			tmpl = h.Inverse()
		}
		if tmpl != nil {
			return tmpl.render(r, ctx, rc, out)
		}
		return nil
	}
}

// IfHelper mirrors handlebars::helpers::IF_HELPER.
var IfHelper = makeIfHelper(true)

// UnlessHelper mirrors handlebars::helpers::UNLESS_HELPER.
var UnlessHelper = makeIfHelper(false)
