// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/templating/init.rs.

package templating

import (
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
	"github.com/choism4/gouri/internal/port/cargomobile2/reserved_names"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/cargomobile2/util/git"
	"github.com/choism4/gouri/internal/port/handlebars"
	"github.com/choism4/gouri/internal/port/heck"
)

// TemplateConfig provides the values templating.Init inserts into Bicycle's base data.
// Keeping this an interface avoids an import cycle with config (which imports templating).
type TemplateConfig interface {
	PopulateTemplateData(m *bicycle.JsonMap)
}

func getStr(h *handlebars.Helper) string {
	v := h.Param(0)
	if v == nil {
		return ""
	}
	s, ok := handlebars.AsString(v.Value())
	if !ok {
		return ""
	}
	return s
}

func getStrArray(h *handlebars.Helper, fn func(string) string) ([]string, bool) {
	v := h.Param(0)
	if v == nil {
		return nil, false
	}
	arr, ok := handlebars.AsArray(v.Value())
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, elem := range arr {
		s, ok := handlebars.AsString(elem)
		if !ok {
			return nil, false
		}
		out = append(out, fn(s))
	}
	return out, true
}

func rustDebugQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case 0:
			b.WriteString(`\0`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteString(`\n`)
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		default:
			if r >= 0x20 && r <= 0x7e {
				b.WriteRune(r)
			} else if unicode.IsPrint(r) && !unicode.In(r, unicode.Mn, unicode.Me) {
				b.WriteRune(r)
			} else {
				b.WriteString(`\u{`)
				b.WriteString(strconv.FormatInt(int64(r), 16))
				b.WriteByte('}')
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func htmlEscapeHelper(h *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	return handlebars.WriteString(out, handlebars.EscapeHTML(getStr(h)))
}

func joinHelper(h *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	arr, ok := getStrArray(h, func(s string) string { return s })
	if !ok {
		return handlebars.ErrOtherMessage("`join` helper wasn't given an array")
	}
	return handlebars.WriteString(out, strings.Join(arr, ", "))
}

func quoteAndJoinHelper(h *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	arr, ok := getStrArray(h, rustDebugQuote)
	if !ok {
		return handlebars.ErrOtherMessage("`quote-and-join` helper wasn't given an array")
	}
	return handlebars.WriteString(out, strings.Join(arr, ", "))
}

func quoteAndJoinColonPrefixHelper(h *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	arr, ok := getStrArray(h, func(s string) string { return rustDebugQuote(":" + s) })
	if !ok {
		return handlebars.ErrOtherMessage("`quote-and-join-colon-prefix` helper wasn't given an array")
	}
	return handlebars.WriteString(out, strings.Join(arr, ", "))
}

func snakeCaseHelper(h *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	return handlebars.WriteString(out, heck.ToSnekCase(getStr(h)))
}

func identLastPartHelper(h *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	parts := strings.Split(getStr(h), ".")
	return handlebars.WriteString(out, parts[len(parts)-1])
}

func identNoLastPartHelper(h *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	parts := strings.Split(getStr(h), ".")
	if len(parts) <= 1 {
		return handlebars.WriteString(out, "")
	}
	return handlebars.WriteString(out, strings.Join(parts[:len(parts)-1], "."))
}

func escapeKotlinKeywordHelper(h *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	parts := strings.Split(getStr(h), ".")
	for i, s := range parts {
		for _, kw := range reserved_names.KotlinOnlyKeywords {
			if s == kw {
				parts[i] = "`" + s + "`"
				break
			}
		}
	}
	return handlebars.WriteString(out, strings.Join(parts, "."))
}

func appRoot(ctx *handlebars.Context) (string, error) {
	rootObj, ok := handlebars.AsObject(ctx.Data())
	if !ok {
		return "", handlebars.ErrOtherMessage("`app` missing from template data.")
	}
	appVal, ok := rootObj.Get("app")
	if !ok {
		return "", handlebars.ErrOtherMessage("`app` missing from template data.")
	}
	appObj, ok := handlebars.AsObject(appVal)
	if !ok {
		return "", handlebars.ErrOtherMessage("`app.root-dir` missing from template data.")
	}
	rd, ok := appObj.Get("root-dir")
	if !ok {
		return "", handlebars.ErrOtherMessage("`app.root-dir` missing from template data.")
	}
	s, ok := handlebars.AsString(rd)
	if !ok {
		return "", handlebars.ErrOtherMessage("`app.root-dir` contained invalid UTF-8.")
	}
	return s, nil
}

func prefixPathHelper(h *handlebars.Helper, _ *handlebars.Registry, ctx *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	root, err := appRoot(ctx)
	if err != nil {
		return err
	}
	return handlebars.WriteString(out, util.PrefixPath(root, getStr(h)))
}

func unprefixPathHelper(h *handlebars.Helper, _ *handlebars.Registry, ctx *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	root, err := appRoot(ctx)
	if err != nil {
		return err
	}
	res, err := util.UnprefixPath(root, getStr(h))
	if err != nil {
		return handlebars.ErrOtherMessage("Attempted to unprefix a path that wasn't in the app root dir.")
	}
	return handlebars.WriteString(out, res)
}

func dotToSlashHelper(h *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	return handlebars.WriteString(out, strings.ReplaceAll(getStr(h), ".", "/"))
}

// DetectAuthor mirrors templating::init::detect_author using runner.
func DetectAuthor(runner util.Runner) string {
	g := git.New(".", runner)
	name := "Watashi"
	if n, err := g.UserName(); err == nil {
		name = n
	}
	email := "watashi@example.com"
	if e, err := g.UserEmail(); err == nil {
		email = e
	}
	return strings.TrimSpace(name) + " <" + strings.TrimSpace(email) + ">"
}

// Init mirrors cargo_mobile2::templating::init.
func Init(cfg TemplateConfig, runner util.Runner) *bicycle.Bicycle {
	helpers := map[string]handlebars.HelperFunc{
		"html-escape":                 htmlEscapeHelper,
		"join":                        joinHelper,
		"quote-and-join":              quoteAndJoinHelper,
		"quote-and-join-colon-prefix": quoteAndJoinColonPrefixHelper,
		"snake-case":                  snakeCaseHelper,
		"ident-no-last-part":          identNoLastPartHelper,
		"ident-last-part":             identLastPartHelper,
		"escape-kotlin-keyword":       escapeKotlinKeywordHelper,
		"dot-to-slash":                dotToSlashHelper,
	}
	data := bicycle.NewJsonMap()
	if cfg != nil {
		helpers["prefix-path"] = prefixPathHelper
		helpers["unprefix-path"] = unprefixPathHelper
		cfg.PopulateTemplateData(data)
		if runner != nil {
			data.Insert("author", DetectAuthor(runner))
		}
	}
	return bicycle.New(nil, helpers, data)
}
