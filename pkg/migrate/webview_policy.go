package migrate

import "strings"

// Only transfer expressions whose entire decision can be preserved. In
// particular an unrecognized condition or match arm leaves the setup manual.
func (b *pluginBuilder) webviewPolicy(method, expr string) string {
	m := eventClosure.FindStringSubmatch(expr)
	if m == nil || m[2] == "" || m[1] != "_" && m[1] == m[2] {
		return ""
	}
	body := strings.TrimSpace(expr[len(m[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
	}
	switch method {
	case "on_download":
		if body == "true" || body == "false" {
			return "func(*gourirt.ManagedWebview,gourirt.WebviewDownloadEvent)bool{return " + body + "}"
		}
	case "on_new_window":
		if result := b.newWindowDecision(m[1], body); result != "" {
			return "func(u gourirt.NavigationURL,_ gourirt.NewWindowFeatures)gourirt.NewWindowResponse{" + result + "}"
		}
	case "on_permission_request":
		if result := b.permissionDecision(m[2], body); result != "" {
			return "func(_ *gourirt.ManagedWebview,k gourirt.PermissionKind)gourirt.PermissionResponse{" + result + "}"
		}
	}
	return ""
}

func (b *pluginBuilder) newWindowResult(expr string) string {
	switch b.scope.pluginPath(strings.TrimSpace(expr)) {
	case "tauri::webview::NewWindowResponse::Allow":
		return "return gourirt.NewWindowAllow{}"
	case "tauri::webview::NewWindowResponse::Deny":
		return "return gourirt.NewWindowDeny{}"
	}
	return ""
}

func (b *pluginBuilder) newWindowDecision(name, expr string) string {
	return callbackDecision(name, expr, b.navigationCondition, b.newWindowResult)
}

func callbackDecision(name, expr string, test func(string, string) string, result func(string) string) string {
	if !strings.HasPrefix(expr, "if ") && !strings.HasPrefix(expr, "if(") {
		return result(expr)
	}
	brace := strings.IndexByte(maskRustLiterals(expr), '{')
	if brace < 3 {
		return ""
	}
	condition := test(name, expr[2:brace])
	yes, tail, ok := eventBlock(expr[brace:])
	if !ok || condition == "" || !strings.HasPrefix(tail, "else") {
		return ""
	}
	no, tail, ok := eventBlock(strings.TrimSpace(tail[len("else"):]))
	onTrue, onFalse := result(yes), result(no)
	if !ok || tail != "" || onTrue == "" || onFalse == "" {
		return ""
	}
	return "if " + condition + "{" + onTrue + "}\n" + onFalse
}

func (b *pluginBuilder) permissionResult(expr string) string {
	path := b.scope.pluginPath(strings.TrimSpace(expr))
	if response, ok := strings.CutPrefix(path, "tauri::webview::PermissionResponse::"); ok {
		switch response {
		case "Allow", "Deny", "Default":
			return "return gourirt.PermissionResponse" + response
		}
	}
	return ""
}

func (b *pluginBuilder) permissionDecision(name, expr string) string {
	m := eventMatch.FindStringSubmatch(expr)
	if m == nil {
		return b.permissionResult(expr)
	}
	if name == "_" || m[1] != name {
		return ""
	}
	arms, tail, ok := eventBlock(expr[len(m[0]):])
	if !ok || tail != "" {
		return ""
	}
	var out strings.Builder
	out.WriteString("switch k{\n")
	seen := map[string]bool{}
	choices := splitTopLevel(strings.TrimSuffix(strings.TrimSpace(arms), ","), ',')
	for i, arm := range choices {
		pattern, result, ok := strings.Cut(arm, "=>")
		code := b.permissionResult(result)
		if !ok || code == "" {
			return ""
		}
		if strings.TrimSpace(pattern) == "_" {
			if i != len(choices)-1 {
				return ""
			}
			return out.String() + "default:" + code + "\n}"
		}
		var kinds []string
		for _, p := range strings.Split(pattern, "|") {
			path := b.scope.pluginPath(strings.TrimSpace(p))
			kind, ok := strings.CutPrefix(path, "tauri::webview::PermissionKind::")
			if !ok || seen[kind] {
				return ""
			}
			switch kind {
			case "Microphone", "Camera", "Geolocation", "Notifications", "ClipboardRead", "DisplayCapture", "Midi", "Sensors", "MediaKeySystemAccess", "LocalFonts", "WindowManagement", "PointerLock", "AutomaticDownloads", "FileSystemAccess", "Autoplay", "Other":
				seen[kind] = true
				kinds = append(kinds, "gourirt.PermissionKind"+kind)
			default:
				return ""
			}
		}
		out.WriteString("case " + strings.Join(kinds, ",") + ":" + code + "\n")
	}
	return ""
}
