package migrate

import (
	"strconv"
	"strings"
)

// A dependency alone must never start a listener. Require a complete
// registration at startup and keep the host specified by that builder.
func (b *pluginBuilder) localhostCall(body, masked string, start, open int) string {
	end, _ := matchBalanced(body, open, '(', ')')
	if end <= open+1 || body[end-1] != ')' {
		return ""
	}
	arg := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body[open+1:end-1]), ","))
	port := b.localhostPort(arg, body[:start], masked[:start])
	if port == "" {
		return ""
	}
	var host string
	for {
		dot := skipSpacesAndNewlines(body, end)
		if dot >= len(body) || body[dot] != '.' {
			return ""
		}
		method, stop := readIdent(body, skipSpacesAndNewlines(body, dot+1))
		open = skipSpacesAndNewlines(body, stop)
		if open >= len(body) || body[open] != '(' {
			return ""
		}
		end, _ = matchBalanced(body, open, '(', ')')
		if end <= open+1 || body[end-1] != ')' {
			return ""
		}
		arg = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body[open+1:end-1]), ","))
		switch method {
		case "host":
			if arg != "" && rustTypePath.FindString(arg) == arg {
				if i, j, ok := localInitializer(masked[:start], arg); ok {
					arg = body[i:j]
				}
			}
			host = b.label(arg)
			if host == "" || host == `""` {
				return ""
			}
		case "build":
			if arg != "" || !b.startupRegistration(masked, start, end) {
				return ""
			}
			if host != "" {
				port += ", tauriplugin.LocalhostHost(" + host + ")"
			}
			return "tauriplugin.Localhost(" + port + ")"
		default:
			// In particular, never drop an on_request callback.
			return ""
		}
	}
}

func (b *pluginBuilder) localhostPort(expr, body, masked string) string {
	if expr == "" {
		return ""
	}
	if rustTypePath.FindString(expr) == expr {
		if start, end, ok := localInitializer(masked, expr); ok {
			expr = strings.TrimSpace(body[start:end])
		}
		if item := b.symbols.lookup(b.scope, expr); item != nil && item.constant {
			expr = item.literal
		}
	}
	if len(expr) == 0 || expr[0] < '0' || expr[0] > '9' {
		return ""
	}
	digits := strings.ReplaceAll(strings.TrimSuffix(expr, "u16"), "_", "")
	base := 10
	if strings.HasPrefix(digits, "0x") || strings.HasPrefix(digits, "0o") || strings.HasPrefix(digits, "0b") {
		base = 0
	}
	n, err := strconv.ParseUint(digits, base, 16)
	if err != nil {
		return ""
	}
	return strconv.FormatUint(n, 10)
}
