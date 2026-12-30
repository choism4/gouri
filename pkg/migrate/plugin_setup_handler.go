package migrate

import (
	"regexp"
	"strings"
)

type pluginSetupHook struct{ typ, recordPath, body string }

type setupConfig struct {
	name, typ, local string
	record           *moduleStruct
}

// Resolve the configuration declared by plugin::Builder<R,C>. Decode
// it on every registration. Substituting a value at migration time would
// miss platform-specific overlays and invalid configurations.
func (b *pluginBuilder) setupConfig(name, raw string) *setupConfig {
	c := &setupConfig{name: name}
	switch path := b.scope.pluginPath(strings.TrimSpace(raw)); path {
	case "()":
		c.typ = "gourirt.PluginUnit"
	case "String", "std::string::String":
		c.typ = "string"
	case "bool":
		c.typ = "bool"
	case "serde_json::Value":
		c.typ = "any"
	default:
		if b.configRecords == nil {
			return nil
		}
		r := b.configRecords.lookup(b.scope, pathSeparator.ReplaceAllString(raw, "::"))
		if r == nil || r.managed || r.customOutput || r.Shape != "" || r.Name == "" {
			return nil
		}
		c.record = r
		c.typ = r.Name
	}
	return c
}

var configAccess = regexp.MustCompile(`^([a-zA-Z_]\w*)\.config\(\)(?:\.([a-zA-Z_]\w*))?$`)

// Accept only direct reads and known scalar fields. In particular a
// computed expression or a similarly named local cannot supply the value.
func (b *pluginBuilder) configValue(raw, use string) string {
	c := b.pluginConfig
	if c == nil || c.name == "_" || c.typ == "gourirt.PluginUnit" {
		return ""
	}
	s := strings.Join(strings.Fields(raw), "")
	if use == "string" || use == "emit" {
		s = strings.TrimPrefix(s, "&")
	}
	s = strings.TrimPrefix(s, "*")
	s = strings.TrimSuffix(s, ".clone()")
	if use == "string" {
		s = strings.TrimSuffix(s, ".as_str()")
	}
	if c.local != "" && (s == c.local || strings.HasPrefix(s, c.local+".")) {
		s = c.name + ".config()" + strings.TrimPrefix(s, c.local)
	}
	m := configAccess.FindStringSubmatch(s)
	if m == nil || m[1] != c.name {
		return ""
	}
	typ, expr := c.typ, "*api.Config()"
	if m[2] != "" {
		if c.record == nil {
			return ""
		}
		expr = ""
		for _, f := range c.record.Fields {
			if f.RustName != m[2] || f.Skipped || len(f.Cfg) > 0 || f.GoName == "" {
				continue
			}
			switch f.RustType {
			case "String", "std::string::String":
				typ = "string"
			case "bool":
				typ = "bool"
			default:
				return ""
			}
			expr = "api.Config()." + f.GoName
		}
	}
	if use != "manage" && use != "emit" && typ != use {
		return ""
	}
	return expr
}

var apiAppAccess = regexp.MustCompile(`\b([a-zA-Z_]\w*)\s*\.\s*app\s*\(\s*\)`)

// PluginApi::app() is the same handle as the first closure argument.
// Rewrite only receivers in code, preserving text and raw strings.
func (c *setupConfig) appReceivers(body, app string) (string, string, bool) {
	masked := maskRustLiterals(body)
	if app == "_" {
		app = "__gouri_plugin_app"
		if strings.Contains(masked, app) {
			return "", "", false
		}
	}
	if c.name == "_" {
		return body, app, true
	}
	var code strings.Builder
	start := 0
	for _, m := range apiAppAccess.FindAllStringSubmatchIndex(masked, -1) {
		if masked[m[2]:m[3]] != c.name {
			continue
		}
		if !apiAppAccess.MatchString(body[m[0]:m[1]]) {
			return "", "", false
		}
		if prev := strings.TrimSpace(masked[:m[0]]); strings.HasSuffix(prev, ".") || strings.HasSuffix(prev, "::") {
			return "", "", false
		}
		code.WriteString(body[start:m[0]])
		code.WriteString(app)
		start = m[1]
	}
	code.WriteString(body[start:])
	return code.String(), app, true
}

var pluginSetupClosure = regexp.MustCompile(`^(?:move\s+)?\|([^|]+)\|\s*`)

func (b *pluginBuilder) pluginSetupArgs(expr, config string) (app, api, body, typ string) {
	m := pluginSetupClosure.FindStringSubmatch(expr)
	if m == nil {
		return
	}
	parts := menuArgs(m[1])
	if len(parts) != 2 {
		return
	}
	typ = config
	for i, arg := range parts {
		ident, end := readIdent(arg, 0)
		if ident == "" {
			return "", "", "", ""
		}
		t := strings.TrimSpace(arg[end:])
		if i == 0 {
			app = ident
		} else {
			api = ident
		}
		if t == "" || t == ": _" || t == ":_" {
			continue
		}
		ref, ok := strings.CutPrefix(t, ":")
		if !ok {
			return "", "", "", ""
		}
		ref = strings.TrimSpace(ref)
		if i == 0 {
			if !strings.HasPrefix(ref, "&") {
				return "", "", "", ""
			}
			owner, _, _ := strings.Cut(strings.TrimSpace(ref[1:]), "<")
			if b.scope.pluginPath(strings.TrimSpace(owner)) != "tauri::AppHandle" {
				return "", "", "", ""
			}
			continue
		}
		name, args, ok := strings.Cut(ref, "<")
		if !ok || !strings.HasSuffix(args, ">") || b.scope.pluginPath(strings.TrimSpace(name)) != "tauri::plugin::PluginApi" {
			return "", "", "", ""
		}
		params := menuArgs(args[:len(args)-1])
		if len(params) != 2 {
			return "", "", "", ""
		}
		if params[1] != "_" {
			typ = params[1]
		}
	}
	body = strings.TrimSpace(expr[len(m[0]):])
	return
}

var configBinding = regexp.MustCompile(`^\s*let\s+([a-zA-Z_]\w*)\s*=\s*([a-zA-Z_]\w*)\s*\.\s*config\s*\(\s*\)\s*(?:\.\s*clone\s*\(\s*\)\s*)?;`)
var configShadow = regexp.MustCompile(`\blet\s+(?:mut\s+)?(?:(?:Some|Ok)\s*\(\s*)?([a-zA-Z_]\w*)\b`)

func (c *setupConfig) bind(body, app string) (string, bool) {
	if m := configBinding.FindStringSubmatch(body); m != nil && c.name != "_" && m[2] == c.name {
		if m[1] == app || m[1] == c.name || m[1] == "_" {
			return "", false
		}
		c.local = m[1]
		body = body[len(m[0]):]
	}
	for _, m := range configShadow.FindAllStringSubmatch(maskRustLiterals(body), -1) {
		if m[1] != "_" && (m[1] == c.name || m[1] == c.local) {
			return "", false
		}
	}
	return body, true
}

// Plugin initialization runs at registration time. In particular, an
// early plugin can install listeners and state before the first window.
// Never move the body to application setup, even for a late registration.
func (b pluginBuilder) pluginSetupHandler(expr, configType string) *pluginSetupHook {
	app, api, body, typ := b.pluginSetupArgs(expr, configType)
	if app == "" || api == "" || app == api && app != "_" || typ == "" {
		return nil
	}
	b.pluginConfig = b.setupConfig(api, typ)
	if b.pluginConfig == nil {
		return nil
	}
	if strings.Join(strings.Fields(body), "") == "Ok(())" {
		body = ""
	} else {
		if !matchesOuterDelim(body, '{', '}') {
			return nil
		}
		end := setupReturn.FindStringIndex(body)
		if end == nil {
			return nil
		}
		body = body[1:end[0]]
	}
	body, ok := b.pluginConfig.bind(body, app)
	if !ok {
		return nil
	}
	body, app, ok = b.pluginConfig.appReceivers(body, app)
	if !ok {
		return nil
	}
	p := setupParser{pluginBuilder: &b, app: app}
	steps, ok := p.block(body, map[string]*setupStep{})
	if !ok || !pluginSetupSteps(steps) {
		return nil
	}
	var code strings.Builder
	writeSetupSteps(&code, steps)
	result := &pluginSetupHook{typ: b.pluginConfig.typ, body: code.String()}
	if r := b.pluginConfig.record; r != nil {
		result.recordPath = r.scope.path + "::" + r.rustName
	}
	return result
}

// Tauri initializes a plugin with the plugin store locked. Registering
// another plugin or constructing a webview here can reenter that store.
// Keep those callbacks and application-only operations for manual review.
func pluginSetupSteps(steps []*setupStep) bool {
	for _, s := range steps {
		if s.build != nil || s.native != "" && !s.nativeGet ||
			s.tray != nil || s.trayHandler != "" || s.menu != nil || s.menuAction != "" || s.menuHandler != "" ||
			!pluginSetupSteps(s.present) || !pluginSetupSteps(s.absent) {
			return false
		}
	}
	return true
}
