package open

import "testing"

func TestCommands(t *testing.T) {
	last := func(path string) [][]string {
		all := args(commands(path))
		return all[len(all)-len(desktopLaunchers):]
	}
	const evil = "--load-modules=/tmp/evil.so"
	same(t, last(evil), [][]string{{"xdg-open", "./" + evil}, {"gio", "open", "./" + evil}, {"gnome-open", "./" + evil},
		{"kde-open6", "--", evil}, {"kde-open5", "--", evil}, {"kde-open", "--", evil}})
	const url = "https://example.com"
	same(t, last(url), [][]string{{"xdg-open", url}, {"gio", "open", url}, {"gnome-open", url},
		{"kde-open6", "--", url}, {"kde-open5", "--", url}, {"kde-open", "--", url}})
	same(t, withCommand("a b", "viewer").Args, []string{"viewer", "a b"})
}
