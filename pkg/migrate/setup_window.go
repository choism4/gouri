package migrate

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Keep the configuration indices in source order. Looking up the options
// at runtime also picks up changes to the platform-specific configuration.
type windowSetup struct {
	indices []int
	manual  bool
}

var (
	setupEntry      = regexp.MustCompile(`^\s*(?:main|run)\s*\(\s*\)\s*\{\s*`)
	setupMethod     = regexp.MustCompile(`^\s*\.\s*(\w+)\s*\(`)
	setupClosure    = regexp.MustCompile(`^\s*(?:move\s+)?\|\s*([a-zA-Z_]\w*)\s*\|\s*\{`)
	setupReturn     = regexp.MustCompile(`^\s*Ok\s*\(\s*\(\s*\)\s*\)\s*\}\s*,?\s*$`)
	setupFromConfig = regexp.MustCompile(`^\s*(?:let\s+\w+\s*=\s*)?([a-zA-Z_]\w*(?:\s*::\s*\w+)*)\s*::\s*from_config\s*\(`)
	setupBuild      = regexp.MustCompile(`^\s*\.\s*build\s*\(\s*\)`)
	setupIndex      = regexp.MustCompile(`^(\w+)(?:\.handle\(\))?,&(\w+)\.config\(\)\.app\.windows\[([0-9]+)\],?$`)
)

// A setup callback can delay creation or choose windows at runtime.
// Only transfer a complete, direct setup on a single app builder. Never
// transfer just one call from a callback with other work or conditions.
func resolveWindowSetup(modules []*rustModule) windowSetup {
	var plan windowSetup
	builders := 0
	for _, m := range modules {
		if m.path != "crate" {
			continue
		}
		for _, fn := range m.pluginFunctions {
			if !entryFunction.MatchString(fn.body) {
				continue
			}
			masked := maskRustLiterals(fn.body)
			if !appContext.MatchString(masked) {
				continue
			}
			builders++
			if !strings.Contains(masked, "setup") || !(strings.Contains(masked, "from_config") || strings.Contains(masked, "WebviewWindowBuilder")) {
				continue
			}
			plan.indices = directWindowSetup(m, fn, masked)
			plan.manual = len(plan.indices) == 0
		}
	}
	if builders > 1 && len(plan.indices) > 0 {
		return windowSetup{manual: true}
	}
	return plan
}

func directWindowSetup(m *rustModule, fn pluginFunction, masked string) []int {
	start := setupEntry.FindStringIndex(masked)
	if start == nil || fn.conditional {
		return nil
	}
	pos := start[1]
	builder := rustConstructor.FindStringSubmatch(masked[pos:])
	if builder == nil || !strings.HasPrefix(masked[pos:], builder[0]) || m.pluginPath(builder[1]) != "tauri::Builder" {
		return nil
	}
	pos += len(builder[0])
	var order []int
	for {
		method := setupMethod.FindStringSubmatch(masked[pos:])
		if method == nil {
			return nil
		}
		open := pos + len(method[0]) - 1
		end, _ := matchBalanced(masked, open, '(', ')')
		if end <= open+1 || masked[end-1] != ')' {
			return nil
		}
		switch method[1] {
		case "setup":
			if len(order) != 0 {
				return nil
			}
			order = setupConfigCalls(m, fn.body[open+1:end-1])
			if len(order) == 0 {
				return nil
			}
		case "run":
			if match := appContext.FindStringIndex(masked[pos:end]); match == nil || strings.TrimSpace(masked[pos:pos+match[0]]) != "" {
				return nil
			}
			return order
		case "invoke_handler", "plugin", "manage", "menu", "on_window_event", "on_page_load", "on_menu_event":
			// These builder methods preserve the setup callback.
		default:
			return nil
		}
		pos = end
	}
}

func setupConfigCalls(m *rustModule, body string) []int {
	prefix := setupClosure.FindStringSubmatch(body)
	if prefix == nil {
		return nil
	}
	pos := len(prefix[0])
	var indices []int
	for !setupReturn.MatchString(body[pos:]) {
		call := setupFromConfig.FindStringSubmatch(body[pos:])
		if call == nil || m.pluginPath(call[1]) != "tauri::WebviewWindowBuilder" {
			return nil
		}
		open := pos + len(call[0]) - 1
		end, _ := matchBalanced(body, open, '(', ')')
		if end <= open+1 || body[end-1] != ')' {
			return nil
		}
		args := setupIndex.FindStringSubmatch(strings.Join(strings.Fields(body[open+1:end-1]), ""))
		if args == nil || args[1] != prefix[1] || args[2] != prefix[1] {
			return nil
		}
		index, err := strconv.ParseUint(args[3], 10, 31)
		if err != nil {
			return nil
		}
		next, ok := consumeBuilderResult(body, end)
		if !ok {
			return nil
		}
		build := setupBuild.FindStringIndex(body[next:])
		if build == nil {
			return nil
		}
		tail, ok := consumeBuilderResult(body, next+build[1])
		if !ok {
			return nil
		}
		tail = skipSpacesAndNewlines(body, tail)
		if tail >= len(body) || body[tail] != ';' {
			return nil
		}
		indices = append(indices, int(index))
		pos = tail + 1
	}
	return indices
}

func (s windowSetup) option() string {
	if len(s.indices) == 0 {
		return ""
	}
	var indices []string
	for _, idx := range s.indices {
		indices = append(indices, strconv.Itoa(idx))
	}
	return fmt.Sprintf(`
 opts=append(opts,gourirt.WithSetup(func(app core.App)error{
  for _,index:=range []int{%s} {
   if index>=len(cfg.App.Windows){return fmt.Errorf("missing app.windows[%%d] in setup",index)}
   if _,err:=app.CreateWindow(cfg.App.Windows[index]);err!=nil{
    return fmt.Errorf("create app.windows[%%d] in setup: %%w",index,err)
   }
  }
  return nil
 }))
`, strings.Join(indices, ", "))
}
