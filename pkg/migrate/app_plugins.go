package migrate

import (
	"fmt"
	"slices"
	"strings"
)

// missingPluginWarnings lists Cargo plugins that have no Gouri translation.
func missingPluginWarnings(crates map[string]crate) (warnings []string) {
	var missing []string
	for name := range crates {
		plugin, ok := strings.CutPrefix(name, "tauri-plugin-")
		if !ok ||
			slices.ContainsFunc(translatedPlugins, func(p translatedPlugin) bool { return p.name == plugin }) {
			continue
		}
		missing = append(missing, name)
	}
	slices.Sort(missing)
	for _, name := range missing {
		warnings = append(warnings, fmt.Sprintf("%s has no counterpart in Gouri: its commands answer with an error until there is one in Go", name))
	}
	return warnings
}
