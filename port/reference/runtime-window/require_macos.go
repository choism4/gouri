// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

func init() { scenarios["runtime-window-macos"] = macosSteps }

// nativeValues is what both programs read from AppKit, see native in run_macos.go and probe/src/macos.rs.
func nativeValues(label string) []string {
	var out []string
	for _, name := range []string{"first responder", "key", "can become key", "transparent title bar", "shadow",
		"title visibility", "level", "style mask", "collection behavior", "sharing", "sheet", "content view",
		"page view", "activation policy", "application hidden"} {
		out = append(out, label+"."+name)
	}
	return out
}

func buttonValues(label string) []string {
	return []string{label + ".close button", label + ".minimize button", label + ".zoom button"}
}

// macosSteps are those of scriptMacOS in run_macos.go. After every one of them AppKit was asked as well. A
// window without decorations has no buttons, and one that is not on a screen has no monitor.
func macosSteps(string) []needed {
	asked := func(name, label string) needed {
		values := windowValues(label)
		return needed{
			name:   name,
			values: append(values[:len(values)-1], nativeValues(label)...),
			nulls:  append(buttonValues(label), label+".monitor", label+".badge"),
		}
	}
	first := asked("launch", "main")
	first.events = []event{message("main", "loaded first")}
	first.values = append(first.values, append(buttonValues("main"), "main.monitor")...)
	first.nulls = []string{"main.badge"}
	first.exact = object{"main.title": "First"}
	out := []needed{first}

	// What AppKit has to say after some of the steps, so that both sides cannot have looked at nothing.
	shown := map[string]object{
		"title":       {"main.title": "Second"},
		"badge count": {"main.badge": "3"},
		"badge label": {"main.badge": "new"},
		"no badge":    {"main.badge": nil},
		"accessory":   {"main.activation policy": 1},
		"regular":     {"main.activation policy": 0},
	}
	for _, name := range []string{"title", "not resizable", "resizable", "not minimizable", "minimizable",
		"not closable", "closable", "not maximizable", "maximizable", "focus the page", "undecorated", "decorated",
		"transparent bar", "visible bar", "overlay bar", "traffic lights", "size", "focus the page again", "maximize",
		"unmaximize", "fullscreen", "leave fullscreen", "simple fullscreen", "leave simple fullscreen", "minimize",
		"unminimize", "hide", "show", "focus", "no shadow", "shadow", "on top", "at the bottom", "in the middle",
		"all workspaces", "one workspace", "protected", "not protected", "disabled", "enabled", "not focusable",
		"focusable", "badge count", "badge label", "no badge", "dark", "theme of the system", "background", "center",
		"accessory", "regular", "application hidden", "application shown"} {
		s := asked(name, "main")
		s.calls, s.exact = []string{"call"}, shown[name]
		out = append(out, s)
	}
	for _, label := range []string{"plain", "centered", "undecorated", "transparent-bar", "fullscreen", "maximized", "fixed", "unfocused"} {
		s := asked("window "+label, label)
		s.events = []event{message(label, "loaded second")}
		out = append(out, s, needed{
			name: "window " + label + " ends", calls: []string{"call"}, events: []event{listener(label, "Destroyed")},
		})
	}
	return append(out,
		needed{name: "close button", calls: []string{"call"}, events: []event{listener("main", "Destroyed"), {"ExitRequested", nil}}},
		needed{name: "exit", calls: []string{"exit"}, events: []event{{"ExitRequested", 7}}, exact: object{"exit code": 7}})
}
