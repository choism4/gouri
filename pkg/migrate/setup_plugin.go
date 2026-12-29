package migrate

import (
	"regexp"
	"strconv"
	"strings"
)

// A plugin is bound to the manager only when the application registers
// it. Injecting its JS into an already configured webview changes the
// page's startup state.
func (p *sourcePlugin) setupFactory() string { return "migratedSetupPlugin" + strconv.Itoa(p.order+1) }

var setupPluginReceiver = regexp.MustCompile(`^(?:let\s+_\s*=\s*)?([a-zA-Z_]\w*)\s*(?:\.\s*handle\s*\(\s*\)\s*)?`)

func (p *setupParser) pluginStatement(stmt string, step *setupStep) bool {
	if len(p.plugins) == 0 {
		return false
	}
	receiver := setupPluginReceiver.FindStringSubmatch(stmt)
	if receiver == nil || receiver[1] != p.app {
		return false
	}
	method := strings.TrimSpace(stmt[len(receiver[0]):])
	match := pluginCall.FindStringIndex(method)
	if match == nil || match[0] != 0 {
		return false
	}
	end, _ := matchBalanced(maskRustLiterals(method), match[1]-1, '(', ')')
	if end <= match[1] || method[end-1] != ')' {
		return false
	}
	plugin := p.plugins[method[:end]]
	if plugin == nil || !plugin.registered || !plugin.inSetup {
		return false
	}
	tail, discard, ok := setupResult(method, end)
	if !ok || tail != "" {
		return false
	}
	step.plugin, step.discard = plugin, discard
	return true
}

func hasSetupPlugin(steps []*setupStep, p *sourcePlugin) bool {
	for _, step := range steps {
		if step.plugin == p || hasSetupPlugin(step.present, p) || hasSetupPlugin(step.absent, p) {
			return true
		}
	}
	return false
}
