package main

import (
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
	associations, err := fileAssociations(cfg)
	if err != nil {
		return "", err
	}
	var mime []string
	for _, association := range associations {
		if association.MimeType != nil {
			mime = append(mime, *association.MimeType)
		}
	}
	for _, s := range schemes {
		mime = append(mime, "x-scheme-handler/"+s)
	}
	execArg := ""
	// CLI 2.13 added exec_arg to the default template. A URL handler
	// receives both files and URLs. A file-only app receives local paths.
	// Keep the current template for native apps and unpinned projects.
	if !versionBefore("v"+cfg.Build.TauriCLIVersion, "v2.13.0") {
		switch {
		case len(schemes) > 0:
			execArg = " %U"
		case len(associations) > 0:
			execArg = " %F"
		}
	}
	category, err := categoryFor(cfg)
	if err != nil {
		return "", err
	}
	vars := map[string]string{
		"categories":       category.desktop,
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
