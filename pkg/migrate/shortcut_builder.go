package migrate

func (b *pluginBuilder) shortcutOption(method, arg string) (string, bool) {
	switch method {
	case "with_shortcut":
		if value := b.label(arg); value != "" {
			return "tauriplugin.Shortcuts(" + value + ")", true
		}
	case "with_shortcuts":
		if list := b.listOption("Shortcuts", arg); list != "" {
			return list, true
		}
	case "with_handler":
		b.shortcutHandler = true
		return "", arg != ""
	}
	return "", false
}
