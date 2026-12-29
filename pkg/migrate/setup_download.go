package migrate

import "strings"

// An incomplete decision could let a download through. Only translate a
// full match with a final wildcard, preserving the order of side effects.
func (b *pluginBuilder) downloadHandler(view, event, body string) string {
	m := eventMatch.FindStringSubmatch(body)
	if m == nil || event == "_" || m[1] != event {
		return ""
	}
	arms, tail, ok := eventBlock(body[len(m[0]):])
	if !ok {
		return ""
	}
	tail = strings.TrimSpace(strings.TrimPrefix(tail, ";"))
	if tail != "" && tail != "true" && tail != "false" {
		return ""
	}
	var code strings.Builder
	code.WriteString("func(view *gourirt.ManagedWebview,event gourirt.WebviewDownloadEvent)bool{switch e:=event.(type){\n")
	seen := map[string]bool{}
	for arms != "" {
		p, rest, ok := parseEventVariant(arms)
		if !ok || !strings.HasPrefix(rest, "=>") {
			return ""
		}
		rest = strings.TrimSpace(rest[2:])
		var source string
		if strings.HasPrefix(rest, "{") {
			source, arms, ok = eventBlock(rest)
			if !ok {
				return ""
			}
			arms = strings.TrimSpace(strings.TrimPrefix(arms, ","))
		} else {
			part := splitTopLevel(rest, ',')
			if len(part) == 0 {
				return ""
			}
			source = strings.TrimSpace(part[0])
			arms = strings.TrimSpace(strings.Join(part[1:], ","))
		}
		arm := desktopEventArm{values: map[string]string{}}
		kind := b.scope.pluginPath(p.variant)
		if seen[kind] {
			return ""
		}
		seen[kind] = true
		switch kind {
		case "tauri::webview::DownloadEvent::Requested":
			if !arm.fields(p, map[string]string{"url": "e.URL", "destination": "*e.Destination"}) {
				return ""
			}
			code.WriteString("case gourirt.DownloadEventRequested:\n")
		case "tauri::webview::DownloadEvent::Finished":
			if !arm.fields(p, map[string]string{"url": "e.URL", "path": "e.Path", "success": "e.Success"}) {
				return ""
			}
			code.WriteString("case gourirt.DownloadEventFinished:\n")
		case "_":
			if p.form != 0 || arms != "" {
				return ""
			}
			code.WriteString("default:\n")
		default:
			return ""
		}
		result := b.downloadBranch(view, &arm, source, tail)
		if result == "" {
			return ""
		}
		code.WriteString("_=e\n" + result + "\n")
	}
	if !seen["_"] {
		return ""
	}
	return code.String() + "}}"
}

func (b *pluginBuilder) downloadBranch(view string, arm *desktopEventArm, source, tail string) string {
	var urlName, destination, pathName string
	for name, value := range arm.values {
		if name == view {
			return ""
		}
		switch value {
		case "e.URL":
			urlName = name
		case "e.Path":
			pathName = name
		case "*e.Destination":
			destination = name
		}
	}
	if urlName != "" {
		arm.values[urlName] = "e.URL.AsStr()"
		for method, call := range map[string]string{"as_str": "AsStr", "scheme": "Scheme", "path": "Path", "to_string": "AsStr"} {
			arm.values[urlName+"."+method+"()"] = "e.URL." + call + "()"
		}
	}
	if pathName != "" {
		arm.values[pathName+".is_some()"] = "e.Path!=nil"
		arm.values[pathName+".is_none()"] = "e.Path==nil"
	}
	var code strings.Builder
	statements := splitTopLevel(source, ';')
	if tail == "" {
		if len(statements) == 0 {
			return ""
		}
		tail = strings.TrimSpace(statements[len(statements)-1])
		statements = statements[:len(statements)-1]
	}
	for _, stmt := range statements {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" || stmt == "()" {
			continue
		}
		if destination != "" {
			if name, end := readIdent(stmt, 0); name == destination {
				method, arg, stop := setupNextMethod(stmt, end)
				if method != "set_file_name" || strings.TrimSpace(stmt[stop:]) != "" {
					return ""
				}
				file := b.label(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(arg), ",")))
				if file == "" {
					return ""
				}
				code.WriteString("e.SetFileName(" + file + ")\n")
				continue
			}
			if strings.HasPrefix(stmt, "*") {
				left, right, ok := strings.Cut(stmt, "=")
				if !ok || strings.TrimSpace(left[1:]) != destination {
					return ""
				}
				file := b.setupPath(strings.TrimSpace(right))
				if file == "" {
					return ""
				}
				code.WriteString("*e.Destination=" + file + "\n")
				continue
			}
		}
		// ManagedWebview borrows the native view. Only transfer its event
		// emissions here, not commands that need the command-handle API.
		call := stmt
		if decl := setupLet.FindStringSubmatch(call); decl != nil && decl[1] == "_" {
			call = call[len(decl[0]):]
		}
		receiver, end := readIdent(call, 0)
		method, _, _ := setupNextMethod(call, end)
		if view == "_" || receiver != view || method != "emit" && method != "emit_to" {
			return ""
		}
		action := b.eventStatements(arm, stmt, func(name string) string {
			if name == view {
				return "view"
			}
			return ""
		}, func(string) bool { return true })
		if action == "" {
			return ""
		}
		code.WriteString(action)
	}
	needsURL := false
	decision := predicateExpression("download", tail, func(_, part string) string {
		compact := strings.Join(strings.Fields(part), "")
		switch bound := arm.values[compact]; bound {
		case "e.Success", "e.Path!=nil", "e.Path==nil":
			return bound
		}
		if urlName != "" {
			needsURL = true
			return b.navigationTerm(urlName, part)
		}
		return ""
	})
	if decision == "" {
		return ""
	}
	if needsURL {
		code.WriteString("u:=e.URL\n")
	}
	return code.String() + "return " + decision
}
