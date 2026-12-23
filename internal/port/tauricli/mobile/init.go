// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/init.rs.

package mobile

import (
	"io"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"unicode"

	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/reserved_names"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/handlebars"
	"github.com/choism4/gouri/internal/port/heck"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
)

var nodeBinaryRe = regexp.MustCompile(`(nodejs|node)\-?([1-9]*)*$`)

func fileStem(p string) string {
	base := filepath.Base(p)
	ext := filepath.Ext(base)
	return strings.TrimSuffix(base, ext)
}

// ResolveBinaryAndArgs translates the binary/argument resolution logic in
// src/mobile/init.rs::exec. envLookup and debugBuild are injected for deterministic
// cross-platform testing.
func ResolveBinaryAndArgs(
	target Target,
	args []string,
	envLookup func(string) (string, bool),
	debugBuild bool,
) (string, []string, string) {
	var binary string
	var buildArgs []string

	if len(args) > 0 {
		bin := args[0]
		buildArgs = []string{"tauri"}
		stem := fileStem(bin)
		switch {
		case nodeBinaryRe.MatchString(stem):
			if _, ok := envLookup("PNPM_PACKAGE_NAME"); ok {
				binary = "pnpm"
			} else if isPnpmDlx(envLookup) {
				binary = "pnpm"
				buildArgs = []string{"dlx", "@tauri-apps/cli"}
			} else if isPnpmRun(envLookup) {
				binary = "pnpm"
			} else if npmExecPath, ok := envLookup("npm_execpath"); ok {
				managerStem := fileStem(npmExecPath)
				isNpm := managerStem == "npm-cli"
				if isNpm {
					binary = "npm"
					buildArgs = append([]string{"run", "--"}, buildArgs...)
				} else if managerStem == "npx-cli" {
					binary = "npx"
				} else {
					binary = managerStem
				}
			} else {
				binary = bin
			}
		case stem == "deno":
			buildArgs = append([]string{"task"}, buildArgs...)
			binary = "deno"
		case !debugBuild && stem == "cargo-tauri":
			binary = "cargo"
		default:
			binary = bin
		}
	} else {
		binary = "cargo"
		buildArgs = []string{"tauri"}
	}

	buildArgs = append(buildArgs, target.CommandName(), target.IdeBuildScriptName())

	if strings.HasSuffix(binary, ".exe") || strings.HasSuffix(binary, ".cmd") || strings.HasSuffix(binary, ".bat") {
		// remove Windows-only extension (4 bytes)
		binary = binary[:len(binary)-4]
	}

	escaped := make([]string, len(buildArgs))
	for i, arg := range buildArgs {
		escaped[i] = ShellEscape(arg)
	}
	return binary, buildArgs, strings.Join(escaped, " ")
}

// NewHandlebars mirrors fn handlebars(app: &App) -> (Handlebars<'static>, JsonMap)
// in src/mobile/init.rs.
func NewHandlebars(a *app.App) (*handlebars.Registry, *helpers.JsonMap) {
	h := handlebars.New()
	h.RegisterEscapeFn(handlebars.NoEscape)

	h.RegisterHelper("html-escape", htmlEscapeHelper)
	h.RegisterHelper("join", joinHelper)
	h.RegisterHelper("quote-and-join", quoteAndJoinHelper)
	h.RegisterHelper("quote-and-join-colon-prefix", quoteAndJoinColonPrefixHelper)
	h.RegisterHelper("shell-escape", shellEscapeHelper)
	h.RegisterHelper("snake-case", snakeCaseHelper)
	h.RegisterHelper("escape-kotlin-keyword", escapeKotlinKeywordHelper)
	// don't mix these up or very bad things will happen to all of us
	h.RegisterHelper("prefix-path", prefixPathHelper)
	h.RegisterHelper("unprefix-path", unprefixPathHelper)

	m := helpers.NewJsonMap()
	m.Insert("app", a)
	return h, m
}

func getStr(helper *handlebars.Helper) string {
	p := helper.Param(0)
	if p == nil {
		return ""
	}
	s, ok := handlebars.AsString(p.Value())
	if !ok {
		return ""
	}
	return s
}

func getStrArray(helper *handlebars.Helper, formatter func(string) string) ([]string, bool) {
	p := helper.Param(0)
	if p == nil {
		return nil, false
	}
	arr, ok := handlebars.AsArray(p.Value())
	if !ok {
		return nil, false
	}
	out := make([]string, len(arr))
	for i, val := range arr {
		s, ok := handlebars.AsString(val)
		if !ok {
			return nil, false
		}
		out[i] = formatter(s)
	}
	return out, true
}

func htmlEscapeHelper(helper *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	return handlebars.WriteString(out, handlebars.EscapeHTML(getStr(helper)))
}

// ShellEscape quotes a string so it is interpreted as a single word by a POSIX shell.
// Mirrors shell_escape in src/mobile/init.rs.
func ShellEscape(s string) string {
	if s != "" && allShellSafe(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func allShellSafe(s string) bool {
	for _, r := range s {
		if r > 0x7f {
			return false
		}
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !isAlphaNum && !strings.ContainsRune("-_./:@%+=,", r) {
			return false
		}
	}
	return true
}

func shellEscapeHelper(helper *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	return handlebars.WriteString(out, ShellEscape(getStr(helper)))
}

func joinHelper(helper *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	arr, ok := getStrArray(helper, func(s string) string { return s })
	if !ok {
		return handlebars.ErrParamTypeMismatch("join", "0", "array")
	}
	return handlebars.WriteString(out, strings.Join(arr, ", "))
}

// rustDebugQuote mirrors Rust's `format!("{s:?}")` for &str.
// Note: combining marks (Unicode category M) are escaped by Rust's
// char::escape_debug unless preceded by a printable base character; in
// tauri-cli mobile init, quote-and-join is only invoked with fixed ABI/arch/
// target lists and CLI wrapper args (cargo/pnpm/npm/npx/deno/tauri/script names),
// never arbitrary user text, so combining marks cannot reach a generated file.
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
			} else if unicode.IsPrint(r) {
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

func quoteAndJoinHelper(helper *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	arr, ok := getStrArray(helper, rustDebugQuote)
	if !ok {
		return handlebars.ErrParamTypeMismatch("quote-and-join", "0", "array")
	}
	return handlebars.WriteString(out, strings.Join(arr, ", "))
}

func quoteAndJoinColonPrefixHelper(helper *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	arr, ok := getStrArray(helper, func(s string) string { return rustDebugQuote(":" + s) })
	if !ok {
		return handlebars.ErrParamTypeMismatch("quote-and-join-colon-prefix", "0", "array")
	}
	return handlebars.WriteString(out, strings.Join(arr, ", "))
}

func snakeCaseHelper(helper *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	return handlebars.WriteString(out, heck.ToSnekCase(getStr(helper)))
}

func escapeKotlinKeywordHelper(helper *handlebars.Helper, _ *handlebars.Registry, _ *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	parts := strings.Split(getStr(helper), ".")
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
	rootDirVal, ok := appObj.Get("root-dir")
	if !ok {
		return "", handlebars.ErrOtherMessage("`app.root-dir` missing from template data.")
	}
	s, ok := handlebars.AsString(rootDirVal)
	if !ok {
		return "", handlebars.ErrOtherMessage("`app.root-dir` contained invalid UTF-8.")
	}
	return s, nil
}

func prefixPathHelper(helper *handlebars.Helper, _ *handlebars.Registry, ctx *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	root, err := appRoot(ctx)
	if err != nil {
		return err
	}
	return handlebars.WriteString(out, util.PrefixPath(root, getStr(helper)))
}

func unprefixPathHelper(helper *handlebars.Helper, _ *handlebars.Registry, ctx *handlebars.Context, _ *handlebars.RenderContext, out io.Writer) error {
	root, err := appRoot(ctx)
	if err != nil {
		return err
	}
	res, err := util.UnprefixPath(root, getStr(helper))
	if err != nil {
		return handlebars.ErrOtherMessage("Attempted to unprefix a path that wasn't in the app root dir.")
	}
	return handlebars.WriteString(out, res)
}

func isPnpmRun(envLookup func(string) (string, bool)) bool {
	ua, ok := envLookup("npm_config_user_agent")
	return ok && strings.HasPrefix(ua, "pnpm/")
}

func isPnpmDlx(envLookup func(string) (string, bool)) bool {
	return isPnpmDlxForOS(envLookup, runtime.GOOS)
}

// isPnpmDlxForOS mirrors is_pnpm_dlx in src/mobile/init.rs: walks
// PathBuf::from(node_path).components() directly without splitting on PathListSeparator.
func isPnpmDlxForOS(envLookup func(string) (string, bool), goos string) bool {
	nodePath, ok := envLookup("NODE_PATH")
	if !ok {
		return false
	}
	isSep := func(r rune) bool {
		if goos == "windows" {
			return r == '/' || r == '\\'
		}
		return r == '/'
	}
	segs := strings.FieldsFunc(nodePath, isSep)
	for i := 0; i+1 < len(segs); i++ {
		if segs[i] == "pnpm" && segs[i+1] == "dlx" {
			return true
		}
	}
	return false
}
