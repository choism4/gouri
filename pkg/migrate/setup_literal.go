package migrate

import "strings"

// Resolve fixed values through imports in the declaring module. A scalar
// parsed for Serde defaults may already have lost its source type or units.
// Check the Rust type at each step and parse the result at its use site.
func (b *pluginBuilder) setupLiteral(raw, kind string) string {
	scope := b.scope
	seen := map[*defaultItem]bool{}
	invert := false
	for {
		raw = strings.TrimSpace(raw)
		if kind == "bool" {
			if strings.HasPrefix(raw, "!") {
				invert = !invert
				raw = raw[1:]
				continue
			}
			if matchesOuterDelim(raw, '(', ')') {
				raw = raw[1 : len(raw)-1]
				continue
			}
			if raw == "true" || raw == "false" {
				if (raw == "true") != invert {
					return "true"
				}
				return "false"
			}
		}
		if raw == "" || rustTypePath.FindString(raw) != raw {
			break
		}
		item := b.symbols.lookup(scope, raw)
		if item == nil || !item.constant || item.kind != kind || item.scope.conditional || seen[item] {
			return ""
		}
		seen[item] = true
		raw, scope = item.expr, item.scope
	}
	if kind != "bool" {
		return raw
	}
	pred, ok := strings.CutPrefix(raw, "cfg!")
	pred = strings.TrimSpace(pred)
	if !ok || !matchesOuterDelim(pred, '(', ')') {
		return ""
	}
	condition := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(pred[1:len(pred)-1]), ","))
	if invert {
		condition = "not(" + condition + ")"
	}
	guard, ok := scope.commandTarget.features.cfgExpr(condition, true)
	if !ok {
		return ""
	}
	return guard
}
