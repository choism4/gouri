package migrate

import "strings"

// Plugin initialization runs at registration time. In particular, an
// early plugin can install listeners and state before the first window.
// Never move the body to application setup, even for a late registration.
func (b pluginBuilder) pluginSetupHandler(expr string) (string, bool) {
	m := eventClosure.FindStringSubmatch(expr)
	if m == nil || m[2] == "" || m[1] == m[2] && m[1] != "_" {
		return "", false
	}
	body := strings.TrimSpace(expr[len(m[0]):])
	if strings.Join(strings.Fields(body), "") == "Ok(())" {
		return "", true
	}
	if !matchesOuterDelim(body, '{', '}') {
		return "", false
	}
	body = body[1:]
	end := setupReturn.FindStringIndex(body)
	if end == nil {
		return "", false
	}
	if strings.TrimSpace(body[:end[0]]) == "" {
		return "", true
	}
	if m[1] == "_" {
		return "", false
	}
	b.handleSetup = true
	p := setupParser{pluginBuilder: &b, app: m[1]}
	steps, ok := p.block(body[:end[0]], map[string]*setupStep{})
	if !ok || !pluginSetupSteps(steps) {
		return "", false
	}
	var code strings.Builder
	writeSetupSteps(&code, steps)
	if code.Len() == 0 {
		return "", true
	}
	return "func(app gourirt.AppHandle,_ json.RawMessage)error{\n" + code.String() + "return nil\n}", true
}

// Tauri initializes a plugin with the plugin store locked. Registering
// another plugin or constructing a webview here can reenter that store.
// Keep those callbacks and application-only operations for manual review.
func pluginSetupSteps(steps []*setupStep) bool {
	for _, s := range steps {
		if s.build != nil || s.native != "" && !s.nativeGet ||
			s.tray != nil || s.trayHandler != "" || s.menu != nil || s.menuAction != "" || s.menuHandler != "" ||
			!pluginSetupSteps(s.present) || !pluginSetupSteps(s.absent) {
			return false
		}
	}
	return true
}
