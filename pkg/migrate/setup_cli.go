package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

var cliSetupCall = regexp.MustCompile(`\.\s*cli\s*\(\s*\)`)

// CliExt reads the process arguments unless Rust supplies its own argv.
// Only recognize a complete call on the current app (or its handle).
func (p *setupParser) cliMatch(expr string) (string, int) {
	root := setupPluginReceiver.FindStringSubmatch(expr)
	if root == nil || root[1] != p.app {
		return "", 0
	}
	method, arg, end := setupNextMethod(expr, len(root[0]))
	if method != "cli" || arg != "" {
		return "", 0
	}
	method, arg, end = setupNextMethod(expr, end)
	switch method {
	case "matches":
		if arg == "" {
			return "tauriplugin.CommandLine(app)", end
		}
	case "matches_from":
		if values, ok := listValues(arg, p.label); ok {
			return "tauriplugin.ParseCommandLine(app,[]string{" + strings.Join(values, ",") + "})", end
		}
	}
	return "", 0
}

// Keep parsing at the point of the Rust call. A subsequent manage must
// see that result, even when it came from a different argument list.
func (p *setupParser) cliBinding(expr string, step *setupStep) string {
	call, end := p.cliMatch(expr)
	if end == 0 {
		return ""
	}
	if tail, discard, ok := setupResult(expr, end); !ok || discard || tail != "" {
		return ""
	}
	local := fmt.Sprintf("launchArgs%d", step.id)
	step.statement = fmt.Sprintf("%s,err:=%s\nif err!=nil{return err}\n_=%s\n", local, call, local)
	return local
}

func (p *setupParser) cliGuard(expr string, step *setupStep) int {
	call, end := p.cliMatch(expr)
	if end == 0 {
		return 0
	}
	step.cliValue = fmt.Sprintf("launchArgs%d", step.id)
	errName := fmt.Sprintf("launchErr%d", step.id)
	step.guardSetup = fmt.Sprintf("%s,%s:=%s\n_=%s\n", step.cliValue, errName, call, step.cliValue)
	step.guard = errName + "==nil"
	return end
}
