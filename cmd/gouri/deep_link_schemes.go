package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// deepLinkDesktopSchemes reads plugins["deep-link"].desktop, which tauri-plugin-deep-link
// accepts as one {"schemes": [...]} object or a list of them.
func deepLinkDesktopSchemes(cfg core.Config) ([]string, error) {
	raw := cfg.PluginConfig("deep-link")
	if len(raw) == 0 {
		return nil, nil
	}
	var top struct {
		Desktop json.RawMessage `json:"desktop"`
	}
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, fmt.Errorf("plugins.deep-link: %w", err)
	}
	if len(top.Desktop) == 0 || string(top.Desktop) == "null" {
		return nil, nil
	}
	type protocol struct {
		Schemes []string `json:"schemes"`
	}
	var list []protocol
	if strings.HasPrefix(strings.TrimSpace(string(top.Desktop)), "[") {
		if err := json.Unmarshal(top.Desktop, &list); err != nil {
			return nil, fmt.Errorf("plugins.deep-link.desktop: %w", err)
		}
	} else {
		var one protocol
		if err := json.Unmarshal(top.Desktop, &one); err != nil {
			return nil, fmt.Errorf("plugins.deep-link.desktop: %w", err)
		}
		list = []protocol{one}
	}
	var out []string
	for _, p := range list {
		for _, s := range p.Schemes {
			if s = strings.TrimSpace(s); s != "" {
				if strings.ContainsAny(s, ";\r\n\t ") {
					return nil, fmt.Errorf("plugins.deep-link.desktop scheme %q is not a URL scheme", s)
				}
				out = append(out, s)
			}
		}
	}
	return dedupeStrings(out), nil
}

// dedupeStrings drops repeated entries, keeping the first occurrence.
func dedupeStrings(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
