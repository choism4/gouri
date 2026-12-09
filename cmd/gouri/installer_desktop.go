package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/hbs"
	"github.com/choism4/gouri/pkg/core"
)

// tauriMainDesktopTemplate is tauri-bundler's freedesktop/main.desktop.
const tauriMainDesktopTemplate = `[Desktop Entry]
Categories={{categories}}
{{#if comment}}
Comment={{comment}}
{{/if}}
Exec={{exec}}{{exec_arg}}
StartupWMClass={{exec}}
Icon={{icon}}
Name={{name}}
Terminal=false
Type=Application
{{#if mime_type}}
MimeType={{mime_type}}
{{/if}}
`

// installedDesktopEntry renders the .desktop entry of a packaged Linux app the way
// tauri-bundler's freedesktop::generate_desktop_file does: from main.desktop, or from the
// handlebars template at templatePath (relative to appDir), without HTML escaping. Exec and Icon are names looked
// up on PATH and in the icon theme. Values are escaped for the Desktop Entry format.
func installedDesktopEntry(appDir string, cfg core.Config, binaryName, templatePath string) (string, error) {
	tpl := tauriMainDesktopTemplate
	if templatePath != "" {
		p := filepath.FromSlash(templatePath)
		if !filepath.IsAbs(p) {
			p = filepath.Join(appDir, p)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("read desktopTemplate: %w", err)
		}
		tpl = string(data)
	}
	schemes, err := deepLinkDesktopSchemes(cfg)
	if err != nil {
		return "", err
	}
	var mime []string
	for _, s := range schemes {
		mime = append(mime, "x-scheme-handler/"+s)
	}
	execArg := ""
	if len(schemes) > 0 {
		// %U hands deep-link URLs to the app; without a field code launchers drop them.
		execArg = " %U"
	}
	vars := map[string]string{
		"categories":       "Utility;",
		"comment":          desktopEscapeString(strings.TrimSpace(cfg.Bundle.ShortDescription)),
		"exec":             desktopQuoteExecArg(binaryName),
		"exec_arg":         execArg,
		"icon":             desktopEscapeString(binaryName),
		"name":             desktopEscapeString(cfg.ProductName),
		"mime_type":        desktopEscapeString(strings.Join(mime, ";")),
		"long_description": desktopEscapeString(strings.TrimSpace(cfg.Bundle.LongDescription)),
	}
	out, err := hbs.Render(tpl, vars)
	if err != nil {
		if templatePath != "" {
			return "", fmt.Errorf("desktopTemplate %s: %w", templatePath, err)
		}
		return "", err
	}
	return out, nil
}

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
	return dedupe(out), nil
}
