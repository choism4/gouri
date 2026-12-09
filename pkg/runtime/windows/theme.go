package windows

// ResolveTheme is the window theme tao reports on Windows: an explicit
// "dark" or "light" wins; otherwise the system is dark when the personalize
// key's AppsUseLightTheme is 0 and high contrast is off, and light in every
// other case (missing value included).
func ResolveTheme(explicit string, appsUseLightTheme uint32, haveValue, highContrast bool) string {
	if explicit == "dark" || explicit == "light" {
		return explicit
	}
	if haveValue && appsUseLightTheme == 0 && !highContrast {
		return "dark"
	}
	return "light"
}
