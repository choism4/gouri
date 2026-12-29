package migrate

import "strings"

// Consume the entire builder. Omitting a dynamic target, local flag or
// denied scope would change which documents and commands are authorized.
func (p *setupParser) setupCapability(expr string) string {
	if raw := p.script(expr, ".json", ".toml"); raw != "" {
		return "gourirt.RawCapability(" + raw + ")"
	}
	open := strings.IndexByte(expr, '(')
	if open < 1 || strings.TrimPrefix(p.scope.pluginPath(strings.TrimSpace(expr[:open])), "::") != "tauri::ipc::CapabilityBuilder::new" {
		return ""
	}
	arg, pos := setupArguments(expr, open)
	identifier := p.label(arg)
	if pos == 0 || identifier == "" {
		return ""
	}
	var out strings.Builder
	out.WriteString("gourirt.NewCapabilityBuilder(" + identifier + ")")
	for strings.TrimSpace(expr[pos:]) != "" {
		name, arg, next := setupNextMethod(expr, pos)
		if next == 0 {
			return ""
		}
		values := p.capabilityArgs(name, arg)
		if values == "" {
			return ""
		}
		out.WriteString("." + rustIdentToGoPascal(name) + "(" + values + ")")
		pos = next
	}
	return out.String()
}

func (p *setupParser) capabilityArgs(name, arg string) string {
	list := func(raw, kind string, resolve func(string) string) string {
		items, ok := listValues(raw, resolve)
		if !ok {
			return ""
		}
		return "[]" + kind + "{" + strings.Join(items, ",") + "}"
	}
	switch name {
	case "window", "webview", "permission", "remote":
		return p.label(arg)
	case "windows", "webviews":
		return list(arg, "string", p.label)
	case "local":
		return p.setupLiteral(arg, "bool")
	case "platform":
		return p.capabilityPlatform(arg)
	case "platforms":
		return list(arg, "gourirt.CapabilityPlatform", p.capabilityPlatform)
	case "permission_scoped":
		args := menuArgs(arg)
		if len(args) != 3 {
			return ""
		}
		id := p.label(args[0])
		allow, deny := list(args[1], "any", p.label), list(args[2], "any", p.label)
		if id != "" && allow != "" && deny != "" {
			return id + "," + allow + "," + deny
		}
	}
	return ""
}

func (p *setupParser) capabilityPlatform(expr string) string {
	target, ok := strings.CutPrefix(strings.TrimPrefix(p.scope.pluginPath(expr), "::"), "tauri::utils::platform::Target::")
	if !ok {
		return ""
	}
	switch target {
	case "Linux", "Windows", "MacOS", "Android":
		return "gourirt.Platform" + target
	case "Ios":
		return "gourirt.PlatformIOS"
	}
	return ""
}
