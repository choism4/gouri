package migrate

import (
	"regexp"
	"strconv"
	"strings"
)

type setupRegistration struct {
	source *sourcePlugin
	crate  string
}

// A plugin is bound to the manager only when the application registers
// it. Injecting its JS into an already configured webview changes the
// page's startup state.
func (p *sourcePlugin) setupFactory() string { return "migratedSetupPlugin" + strconv.Itoa(p.order+1) }

var removePluginCall = regexp.MustCompile(`\.\s*remove_plugin\s*\(`)
var setupPluginReceiver = regexp.MustCompile(`^(?:let\s+_\s*=\s*)?([a-zA-Z_]\w*)\s*(\.\s*handle\s*\(\s*\)\s*)?`)

func (p *setupParser) pluginStatement(stmt string, step *setupStep) bool {
	receiver := setupPluginReceiver.FindStringSubmatch(stmt)
	if receiver == nil || receiver[1] != p.app {
		return false
	}
	method := strings.TrimSpace(stmt[len(receiver[0]):])
	if match := removePluginCall.FindStringIndex(method); match != nil && match[0] == 0 {
		// remove_plugin returns bool. Only an ignored result is a
		// statement here. Keep the call between the original builds.
		arg, end := setupArguments(method, match[1]-1)
		label := p.label(arg)
		if receiver[2] == "" || end != len(method) || label == "" {
			return false
		}
		step.statement = "gourirt.RemovePlugin(app," + label + ")\n"
		return true
	}
	if len(p.plugins) == 0 {
		return false
	}
	match := pluginCall.FindStringIndex(method)
	if match == nil || match[0] != 0 {
		return false
	}
	end, _ := matchBalanced(maskRustLiterals(method), match[1]-1, '(', ')')
	if end <= match[1] || method[end-1] != ')' {
		return false
	}
	plugin := p.plugins[method[:end]]
	if plugin.crate == "" && (plugin.source == nil || !plugin.source.registered || !plugin.source.inSetup) {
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
		if step.plugin.source == p || hasSetupPlugin(step.present, p) || hasSetupPlugin(step.absent, p) {
			return true
		}
	}
	return false
}

// Return the Cargo plugins from a completely translated setup block.
// Platform selection happens during plugin generation, before this
// callback runs. Only an active variant will have an entry in the map.
func (s desktopSetup) setupCrates() []string {
	var out []string
	var collect func([]*setupStep)
	collect = func(steps []*setupStep) {
		for _, step := range steps {
			if step.plugin.crate != "" {
				out = append(out, step.plugin.crate)
			}
			collect(step.present)
			collect(step.absent)
		}
	}
	collect(s.steps)
	return out
}
