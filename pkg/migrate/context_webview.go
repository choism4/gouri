package migrate

import (
	"fmt"
	"strconv"
	"strings"
)

// App URLs represent paths relative to the application's frontend. Keep the
// WebviewUrl discriminator until after checking the path for ambiguous URLs.
func (b *pluginBuilder) contextPage(expr string) string {
	name, arg, ok := b.call(expr)
	if !ok {
		return ""
	}
	variant := lastRustName(name)
	if tauriWindowName(strings.TrimSuffix(name, "::"+variant)) != "WebviewUrl" {
		return ""
	}
	if value := b.setupAppPage(variant, arg); value != "" {
		return "window.URL=" + value
	}
	return ""
}

func (b *pluginBuilder) contextWebviewField(field, expr string) string {
	target := "window." + rustIdentToGoPascal(field)
	switch field {
	case "url":
		return b.contextPage(expr)
	case "theme":
		switch b.setupTheme(expr) {
		case "gourirt.ThemeSystem":
			return `window.Theme=""`
		case "gourirt.ThemeDark":
			return `window.Theme="dark"`
		case "gourirt.ThemeLight":
			return `window.Theme="light"`
		}
		return ""
	case "title_bar_style":
		if style, ok := strings.CutPrefix(b.setupTitleBarStyle(expr), "gourirt.TitleBarStyle"); ok {
			return target + "=" + strconv.Quote(style)
		}
		return ""

	}

	// Clearing an override and supplying an empty value can have different
	// effects, especially for the browser's user agent.
	var value string
	switch b.scope.pluginPath(expr) {
	case "None", "Option::None", "std::option::Option::None":
	default:
		inner, ok := b.someValue(expr)
		if !ok {
			return ""
		}
		value = inner
		if value == "" {
			return ""
		}
	}
	switch field {
	case "user_agent":
		if value == "" {
			return `window.UserAgent="";window.EmptyUserAgent=false`
		}
		if agent := b.label(value); agent != "" {
			return "window.UserAgent=" + agent + ";window.EmptyUserAgent=" + strconv.FormatBool(agent == `""`)
		}
		return ""
	case "background_color":
		if value == "" {
			return `window.BackgroundColor=""`
		}
		channels := b.setupColor(value)
		if len(channels) != 4 {
			return ""
		}
		var color strings.Builder
		color.WriteByte('#')
		for _, channel := range channels {
			n, err := strconv.ParseUint(channel, 10, 8)
			if err != nil {
				return ""
			}
			fmt.Fprintf(&color, "%02x", n)
		}
		return target + "=" + strconv.Quote(color.String())
	case "window_classname", "tabbing_identifier", "additional_browser_args", "parent", "activity_name", "created_by_activity_name", "requested_by_scene_identifier":
		if value == "" {
			return target + "=nil"
		}
		value = b.label(value)
	case "data_directory":
		if value == "" {
			return target + "=nil"
		}
		value = b.setupPath(value)
	case "data_store_identifier", "profile_identifier":
		if value == "" {
			return target + "=nil"
		}
		profile := b.setupProfile(value)
		if profile == "" {
			return ""
		}
		return "data,_:=json.Marshal(" + profile + ");v:=json.RawMessage(data);" + target + "=&v"
	case "devtools":
		if value == "" {
			return target + "=nil"
		}
		value = b.setupLiteral(value, "bool")
	default:
		return ""
	}
	if value == "" {
		return ""
	}
	return "v:=" + value + ";" + target + "=&v"
}
