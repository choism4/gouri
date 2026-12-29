package migrate

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// A statement creates or looks up a window, or calls one method on a
// previously bound window. Keep generated handles independent of Rust names.
type setupStep struct {
	build  *setupWindow
	label  string
	handle string
	call   string
}

var (
	setupLet    = regexp.MustCompile(`^let\s+([a-zA-Z_]\w*)\s*=\s*`)
	setupLookup = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*\.\s*(?:handle\s*\(\s*\)\s*\.\s*)?get_webview_window\s*\(`)
)

// Keep the receiver of each call, even when a binding is shadowed later.
// A lookup is evaluated where it occurs, including an unused unwrap.
func (b *pluginBuilder) setupWindowCalls(body string) []setupStep {
	prefix := setupClosure.FindStringSubmatch(body)
	if prefix == nil {
		return nil
	}
	app := prefix[1]
	parts := splitTopLevel(body[len(prefix[0]):], ';')
	if len(parts) < 2 || !setupReturn.MatchString(parts[len(parts)-1]) {
		return nil
	}
	var steps []setupStep
	bindings := map[string]int{}
	for _, statement := range parts[:len(parts)-1] {
		stmt := strings.TrimSpace(statement)
		binding := ""
		if decl := setupLet.FindStringSubmatch(stmt); decl != nil {
			binding = decl[1]
			if binding == app {
				return nil
			}
			stmt = stmt[len(decl[0]):]
		}
		i := len(steps)
		tail := ""
		if match := setupLookup.FindStringSubmatch(stmt); match != nil {
			if match[1] != app {
				return nil
			}
			open := len(match[0]) - 1
			end, _ := matchBalanced(stmt, open, '(', ')')
			if end <= open+1 || stmt[end-1] != ')' {
				return nil
			}
			label := b.label(strings.TrimSuffix(strings.TrimSpace(stmt[open+1:end-1]), ","))
			if label == "" || !strings.HasPrefix(strings.TrimSpace(stmt[end:]), ".") {
				return nil
			}
			next, ok := consumeBuilderResult(stmt, end)
			if !ok {
				return nil
			}
			steps = append(steps, setupStep{label: label})
			tail = strings.TrimSpace(stmt[next:])
		} else if call := setupConstructor.FindStringSubmatch(stmt); call != nil {
			w, ok := b.creation(app, stmt, call)
			if !ok {
				return nil
			}
			steps = append(steps, setupStep{build: w})
		} else {
			receiver, pos := readIdent(stmt, 0)
			var ok bool
			i, ok = bindings[receiver]
			if !ok || binding != "" {
				return nil
			}
			tail = strings.TrimSpace(stmt[pos:])
			if tail == "" {
				return nil
			}
		}
		if tail != "" {
			if binding != "" {
				return nil
			}
			method := b.setupAction(tail)
			if method == "" {
				return nil
			}
			name := "window" + strconv.Itoa(i+1)
			steps[i].handle = name
			steps = append(steps, setupStep{handle: name, call: method})
		} else if binding != "" && binding != "_" {
			bindings[binding] = i
		}
	}
	return steps
}

func (b *pluginBuilder) setupAction(expr string) string {
	match := setupMethod.FindStringSubmatch(expr)
	if match == nil {
		return ""
	}
	open := len(match[0]) - 1
	end, _ := matchBalanced(expr, open, '(', ')')
	if end <= open+1 || expr[end-1] != ')' {
		return ""
	}
	tail, ok := consumeBuilderResult(expr, end)
	if !ok || tail != len(expr) {
		return ""
	}
	arg := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr[open+1:end-1]), ","))
	switch match[1] {
	case "show", "hide", "center", "set_focus", "maximize", "unmaximize", "minimize", "unminimize":
		if arg != "" {
			return ""
		}
	case "set_resizable", "set_enabled", "set_decorations", "set_maximizable", "set_minimizable",
		"set_closable", "set_shadow", "set_always_on_top", "set_always_on_bottom", "set_visible_on_all_workspaces",
		"set_fullscreen", "set_skip_taskbar", "set_content_protected", "set_focusable", "set_ignore_cursor_events", "set_cursor_visible":
		if arg != "true" && arg != "false" {
			return ""
		}
	case "set_title":
		arg = b.label(arg)
		if arg == "" {
			return ""
		}
	default:
		return ""
	}
	return rustIdentToGoPascal(match[1]) + "(" + arg + ")"
}

func (s windowSetup) option() string {
	if len(s.steps) == 0 {
		return ""
	}
	var code strings.Builder
	code.WriteString(`
 opts=append(opts,gourirt.WithSetup(func(app core.App)error{
`)
	for _, step := range s.steps {
		if step.call != "" {
			fmt.Fprintf(&code, "if err:=%s.%s;err!=nil{return fmt.Errorf(\"update window in setup: %%w\",err)}\n", step.handle, step.call)
			continue
		}
		label := step.label
		if w := step.build; w != nil {
			var init string
			if w.index >= 0 {
				fmt.Fprintf(&code, "if %d>=len(cfg.App.Windows){return fmt.Errorf(\"missing app.windows[%d] in setup\")}\n", w.index, w.index)
				init = fmt.Sprintf("gourirt.WebviewWindowBuilderFromConfig(app,cfg.App.Windows[%d])", w.index)
			} else {
				init = fmt.Sprintf("gourirt.NewWebviewWindowBuilder(app,%s,%s)", w.label, w.url)
			}
			create := init + strings.Join(w.edits, "") + ".Build()"
			if step.handle == "" {
				fmt.Fprintf(&code, "if _,err:=%s;err!=nil{return fmt.Errorf(\"create window in setup: %%w\",err)}\n", create)
				continue
			}
			fmt.Fprintf(&code, "%sCreated,err:=%s\nif err!=nil{return fmt.Errorf(\"create window in setup: %%w\",err)}\n", step.handle, create)
			label = step.handle + "Created.ID()"
		}
		get := "gourirt.GetWebviewWindow(app," + label + ")"
		if step.handle == "" {
			fmt.Fprintf(&code, "if _,ok:=%s;!ok{return fmt.Errorf(\"window %%q missing in setup\",%s)}\n", get, label)
		} else {
			fmt.Fprintf(&code, "%s,ok:=%s\nif !ok{return fmt.Errorf(\"window %%q missing in setup\",%s)}\n", step.handle, get, label)
		}
	}
	code.WriteString("return nil\n}))\n")
	return code.String()
}
