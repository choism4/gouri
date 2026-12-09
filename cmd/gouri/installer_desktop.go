package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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
// handlebars template at templatePath (relative to appDir). Exec and Icon are names looked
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
	out, err := renderHandlebars(tpl, vars)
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

// renderHandlebars renders the handlebars subset desktop templates use: {{var}} and
// {{{var}}} (no HTML escaping, like tauri-bundler's no_escape), {{#if var}}, {{#unless var}},
// {{else}}, {{! comments}}, and handlebars' standalone rule (a line holding only a block tag
// is removed with its line break). Anything else is an error rather than literal output.
func renderHandlebars(tpl string, vars map[string]string) (string, error) {
	toks, err := lexHandlebars(tpl)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	pos, err := renderHandlebarsBlock(&b, toks, 0, vars, true, "")
	if err != nil {
		return "", err
	}
	if pos != len(toks) {
		return "", fmt.Errorf("unexpected {{%s}}", toks[pos].tag)
	}
	return b.String(), nil
}

type hbToken struct {
	text string // literal text when tag == ""
	tag  string // trimmed tag body without braces
}

func lexHandlebars(tpl string) ([]hbToken, error) {
	var toks []hbToken
	for len(tpl) > 0 {
		i := strings.Index(tpl, "{{")
		if i < 0 {
			toks = append(toks, hbToken{text: tpl})
			break
		}
		if i > 0 {
			toks = append(toks, hbToken{text: tpl[:i]})
		}
		rest := tpl[i:]
		closer := "}}"
		if strings.HasPrefix(rest, "{{{") {
			closer = "}}}"
		}
		j := strings.Index(rest, closer)
		if j < 0 {
			return nil, fmt.Errorf("unclosed %q", rest[:min(len(rest), 20)])
		}
		body := rest[len(closer):j]
		if strings.HasPrefix(body, "!") {
			toks = append(toks, hbToken{tag: "!"})
		} else {
			toks = append(toks, hbToken{tag: strings.TrimSpace(strings.Trim(body, "~"))})
		}
		tpl = rest[j+len(closer):]
	}
	// Standalone block tags: a block tag alone on its line takes the whitespace before it
	// and the line break after it. Decide on the original text, then trim.
	standalone := make([]bool, len(toks))
	for k, t := range toks {
		if !hbIsBlockTag(t.tag) {
			continue
		}
		prevOK := k == 0
		if k > 0 && toks[k-1].tag == "" {
			prev := toks[k-1].text
			line := prev[strings.LastIndex(prev, "\n")+1:]
			prevOK = strings.TrimLeft(line, " \t") == "" && (strings.Contains(prev, "\n") || k == 1)
		}
		nextOK := k == len(toks)-1
		if k+1 < len(toks) && toks[k+1].tag == "" {
			next := toks[k+1].text
			if nl := strings.Index(next, "\n"); nl >= 0 {
				nextOK = strings.TrimRight(strings.TrimSuffix(next[:nl], "\r"), " \t") == ""
			} else {
				nextOK = k+2 == len(toks) && strings.TrimSpace(next) == ""
			}
		}
		standalone[k] = prevOK && nextOK
	}
	for k := range toks {
		if !standalone[k] {
			continue
		}
		if k > 0 && toks[k-1].tag == "" {
			prev := toks[k-1].text
			toks[k-1].text = prev[:strings.LastIndex(prev, "\n")+1]
		}
		if k+1 < len(toks) && toks[k+1].tag == "" {
			next := toks[k+1].text
			if nl := strings.Index(next, "\n"); nl >= 0 {
				toks[k+1].text = next[nl+1:]
			} else {
				toks[k+1].text = ""
			}
		}
	}
	return toks, nil
}

func hbIsBlockTag(tag string) bool {
	return tag == "!" || tag == "else" || strings.HasPrefix(tag, "#") || strings.HasPrefix(tag, "/")
}

// renderHandlebarsBlock renders toks from pos until the {{/name}} or {{else}} closing the
// current block (name "" is the top level) and returns the index of that closing tag.
func renderHandlebarsBlock(b *strings.Builder, toks []hbToken, pos int, vars map[string]string, emit bool, name string) (int, error) {
	for pos < len(toks) {
		t := toks[pos]
		switch {
		case t.tag == "" && t.text != "":
			if emit {
				b.WriteString(t.text)
			}
		case t.tag == "" || t.tag == "!":
		case t.tag == "else":
			if name == "" {
				return 0, fmt.Errorf("{{else}} outside a block")
			}
			return pos, nil
		case strings.HasPrefix(t.tag, "/"):
			if strings.TrimSpace(t.tag[1:]) != name {
				return 0, fmt.Errorf("{{%s}} does not close {{#%s}}", t.tag, name)
			}
			return pos, nil
		case strings.HasPrefix(t.tag, "#"):
			fields := strings.Fields(t.tag[1:])
			if len(fields) != 2 || (fields[0] != "if" && fields[0] != "unless") {
				return 0, fmt.Errorf("unsupported block {{%s}} (only #if and #unless)", t.tag)
			}
			val, known := vars[fields[1]]
			if !known {
				return 0, fmt.Errorf("unknown variable %q", fields[1])
			}
			cond := val != ""
			if fields[0] == "unless" {
				cond = !cond
			}
			end, err := renderHandlebarsBlock(b, toks, pos+1, vars, emit && cond, fields[0])
			if err != nil {
				return 0, err
			}
			if toks[end].tag == "else" {
				end, err = renderHandlebarsBlock(b, toks, end+1, vars, emit && !cond, fields[0])
				if err != nil {
					return 0, err
				}
				if toks[end].tag == "else" {
					return 0, fmt.Errorf("two {{else}} in one {{#%s}}", fields[0])
				}
			}
			pos = end
		default:
			val, known := vars[t.tag]
			if !known {
				return 0, fmt.Errorf("unknown variable {{%s}}", t.tag)
			}
			if emit {
				b.WriteString(val)
			}
		}
		pos++
	}
	if name != "" {
		return 0, fmt.Errorf("{{#%s}} is not closed", name)
	}
	return pos, nil
}
