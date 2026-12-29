package migrate

import (
	"regexp"
	"strings"
)

// A direct protocol handler or a forwarding closure may use a common
// response helper. Resolve its arguments and imports in the defining
// module. Never follow an arbitrary call across a thread boundary.
type protocolFunction struct {
	scope                *rustModule
	owner, request, body string
}

const protocolType = `([a-zA-Z_]\w*(?:\s*::\s*[a-zA-Z_]\w*)*)`
const protocolBytes = `\s*<\s*Vec\s*<\s*u8\s*>\s*>`

var protocolSignature = regexp.MustCompile(
	`^\s*([a-zA-Z_]\w*)\s*\(\s*([a-zA-Z_]\w*)\s*:\s*` + protocolType +
		`\s*(?:<\s*(?:'_\s*,\s*)?(?:tauri\s*::\s*)?Wry\s*>)?\s*,\s*([a-zA-Z_]\w*)\s*:\s*` +
		protocolType + protocolBytes + `\s*,?\s*\)\s*->\s*` + protocolType + protocolBytes + `\s*\{`)

func protocolFunctions(modules []*rustModule) *rustSymbols[protocolFunction] {
	defs := newRustSymbols[protocolFunction](modules)
	for _, m := range modules {
		if m.dependency != nil {
			continue
		}
		for _, fn := range m.pluginFunctions {
			match := protocolSignature.FindStringSubmatch(fn.body)
			if match == nil {
				continue
			}
			anyTarget, all := fn.target.onDesktop()
			if !anyTarget {
				continue
			}
			key := m.path + "::" + match[1]
			if _, seen := defs.paths[key]; seen || !all || fn.conditional ||
				m.pluginPath(match[3]) != "tauri::UriSchemeContext" ||
				strings.TrimPrefix(m.pluginPath(match[5]), "tauri::") != "http::Request" ||
				strings.TrimPrefix(m.pluginPath(match[6]), "tauri::") != "http::Response" {
				defs.paths[key] = nil
				continue
			}
			block := strings.TrimSpace(fn.body[len(match[0])-1:])
			if matchesOuterDelim(block, '{', '}') {
				defs.paths[key] = &protocolFunction{m, match[2], match[4], strings.TrimSpace(block[1 : len(block)-1])}
			}
		}
	}
	return &defs
}

func (c protocolCallback) named(name, finish string) string {
	if c.protocols == nil || !setupPath.MatchString(name) {
		return ""
	}
	if !strings.Contains(name, "::") && (name == c.owner || name == c.request || name == c.reply ||
		regexp.MustCompile(`\b(?:let\s+(?:mut\s+)?|fn\s+)`+regexp.QuoteMeta(name)+`\b`).MatchString(c.prefix)) {
		return ""
	}
	def := c.protocols.lookup(c.scope, name)
	if def == nil {
		return ""
	}
	helper := *c.pluginBuilder
	helper.scope = def.scope
	helper.protocols = nil
	target := protocolCallback{resourceClosure: resourceClosure{pluginBuilder: &helper, request: def.request}, owner: def.owner}
	return target.response(def.body, finish)
}
