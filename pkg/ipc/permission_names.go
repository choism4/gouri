package ipc

import (
	"fmt"
	"slices"
	"strings"
	"sync"
)

// gouriCommands are plugin commands that Gouri has and Tauri's permission files
// do not name.
var gouriCommands = []string{
	"plugin:notification|action", "plugin:notification|send", "plugin:os|eol",
	"plugin:path|app_cache_dir", "plugin:path|app_config_dir", "plugin:path|app_data_dir",
	"plugin:path|app_local_data_dir", "plugin:path|desktop_dir", "plugin:path|document_dir",
	"plugin:path|download_dir", "plugin:path|home_dir", "plugin:path|resolve_resource",
	"plugin:path|runtime_dir", "plugin:path|temp_dir", "plugin:path|video_dir",
	"plugin:window|emit_to", "plugin:clipboard|write_html",
}

// knownCommands returns the names of all plugin commands, by plugin.
var knownCommands = sync.OnceValue(func() map[string][]string {
	out := map[string][]string{}
	add := func(cmd string) {
		rest, isPlugin := strings.CutPrefix(cmd, "plugin:")
		plugin, name, ok := strings.Cut(rest, "|")
		if isPlugin && ok && !slices.Contains(out[plugin], name) {
			out[plugin] = append(out[plugin], name)
		}
	}
	for _, def := range tauriPermissionTable {
		for _, cmd := range append(append([]string(nil), def.Allow...), def.Deny...) {
			add(cmd)
		}
	}
	for cmd := range compatCommandGates {
		add(cmd)
	}
	for _, cmd := range gouriCommands {
		add(cmd)
	}
	return out
})

// unknownCommand says why cmd, which a permission names, cannot be right, or
// returns "" if it exists.
func unknownCommand(cmd string) string {
	split := func(cmd string) (plugin, name string) {
		plugin, name, _ = strings.Cut(strings.TrimPrefix(cmd, "plugin:"), "|")
		return plugin, name
	}
	plugin, name := split(cmd)
	known := knownCommands()
	if p, n := split(CanonicalCommand(cmd)); slices.Contains(known[p], n) {
		return ""
	}
	names, ok := known[plugin]
	if !ok {
		plugins := make([]string, 0, len(known))
		for p := range known {
			plugins = append(plugins, p)
		}
		return fmt.Sprintf("Gouri has no plugin %q%s", plugin, didYouMean(plugin, plugins))
	}
	if slices.Contains(names, name) {
		return ""
	}
	return fmt.Sprintf("the plugin %q has no command %q%s", plugin, name, didYouMean(name, names))
}

func didYouMean(got string, names []string) string {
	best, distance := "", max(2, len(got)/3)+1
	slices.Sort(names)
	for _, name := range names {
		if d := editDistance(got, name); d < distance {
			best, distance = name, d
		}
	}
	if best == "" {
		return ""
	}
	return fmt.Sprintf(" (did you mean %q?)", best)
}

func editDistance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		diagonal := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			cost := diagonal
			if a[i-1] != b[j-1] {
				cost++
			}
			diagonal = row[j]
			row[j] = min(cost, row[j]+1, row[j-1]+1)
		}
	}
	return row[len(b)]
}

// checkPlatforms refuses platform names Tauri does not know. A capability for a
// misspelt platform would be inactive everywhere, together with what it denies.
func checkPlatforms(platforms []string) error {
	known := []string{"macOS", "windows", "linux", "android", "iOS"}
	for _, p := range platforms {
		if !slices.ContainsFunc(known, func(k string) bool { return strings.EqualFold(k, strings.TrimSpace(p)) }) {
			return fmt.Errorf("unknown platform %q: use macOS, windows, linux, android or iOS", p)
		}
	}
	return nil
}
