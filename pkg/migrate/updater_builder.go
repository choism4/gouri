package migrate

import "strings"

// Only literal settings can be transferred. The updater extends the
// installer arguments from plugins.updater.windows at registration.
// clear_installer_args only clears the arguments added by this builder.
func (b *pluginBuilder) updaterOption(method, arg string) (string, bool) {
	var installer string
	switch method {
	case "target", "pubkey", "installer_arg":
		text := b.label(arg)
		if text == "" {
			return "", false
		}
		switch method {
		case "target":
			return "tauriplugin.UpdateTarget(" + text + ")", true
		case "pubkey":
			return "tauriplugin.UpdateKey(" + text + ")", true
		default:
			installer = "tauriplugin.UpdateInstallerArgs(" + text + ")"
		}
	case "installer_args":
		installer = b.listOption("UpdateInstallerArgs", arg)
	case "clear_installer_args":
		b.installerArgs = nil
		return "", arg == ""
	case "header":
		pair := splitTopLevel(arg, ',')
		if len(pair) != 2 {
			return "", false
		}
		name, value := b.label(pair[0]), b.label(pair[1])
		if name == "" || value == "" {
			return "", false
		}
		return "tauriplugin.UpdateHeader(" + name + ", " + value + ")", true
	}
	if installer == "" {
		return "", false
	}
	b.installerArgs = append(b.installerArgs, installer)
	return "", true
}

// Builder::build only applies the extra arguments to an existing Windows
// configuration. Resolve this after applying each platform overlay.
func (s pluginSetup) withInstallerArgs() pluginSetup {
	if len(s.installerArgs) == 0 {
		return s
	}
	call := strings.TrimSuffix(s.call, ")")
	if !strings.HasSuffix(call, "(") {
		call += ", "
	}
	s.call = call + strings.Join(s.installerArgs, ", ") + ")"
	return s
}
