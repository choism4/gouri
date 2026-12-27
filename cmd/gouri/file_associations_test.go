package main

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

const documentTypes = `[
  {"ext":[".note","nb"],"name":"Demo.Note","description":"Notes & comments","mimeType":"text/x-note"},
  {"ext":["tif","tiff"],"mimeType":"image/tiff","role":"Viewer"},
  {"ext":["txt"]}
]`

// Compare the complete desktop entries extracted from Tauri CLI debs,
// including the change to Exec arguments in 2.13.
func TestFileAssociationsDesktop(t *testing.T) {
	for _, cli := range []string{"2.12.6", "2.13.0", "2.13.1"} {
		for _, test := range []struct {
			name         string
			files, links bool
			arg, mime    string
		}{
			{"no handlers", false, false, "", ""},
			{"documents", true, false, " %F", "text/x-note;image/tiff"},
			{"schemes", false, true, " %U", "x-scheme-handler/notes;x-scheme-handler/notepad;x-scheme-handler/editor"},
			{"both", true, true, " %U", "text/x-note;image/tiff;x-scheme-handler/notes;x-scheme-handler/notepad;x-scheme-handler/editor"},
		} {
			t.Run(cli+"/"+test.name, func(t *testing.T) {
				cfg := installerTestConfig()
				cfg.App.TauriWindowDefaults = true
				cfg.Build.TauriCLIVersion = cli
				cfg.ProductName = "Notes Viewer"
				cfg.Bundle.Category = "Utility"
				cfg.Bundle.ShortDescription = "Plain text viewer"
				if test.files {
					cfg.Bundle.FileAssociations = json.RawMessage(documentTypes)
				}
				if test.links {
					cfg.Plugins = &core.PluginsConfig{Other: map[string]json.RawMessage{
						"deep-link": json.RawMessage(`{"desktop":[{"schemes":["notes","notepad"]},{"schemes":["editor"]}]}`),
					}}
				}
				arg := test.arg
				if cli == "2.12.6" {
					arg = ""
				}
				want := "[Desktop Entry]\nCategories=Utility;\nComment=Plain text viewer\nExec=notes" + arg + "\nStartupWMClass=notes\nIcon=notes\nName=Notes Viewer\nTerminal=false\nType=Application\n"
				if test.mime != "" {
					want += "MimeType=" + test.mime + "\n"
				}
				got, err := installedDesktopEntry(t.TempDir(), cfg, "notes", "")
				if err != nil || got != want {
					t.Fatalf("got %q, %v, Tauri %q", got, err, want)
				}
			})
		}
	}
}

func TestRenderNSISFileAssociations(t *testing.T) {
	appDir, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	cfg := installerTestConfig()
	cfg.Bundle.FileAssociations = json.RawMessage(documentTypes)
	opts, err := resolveNSISOptions(cfg)
	if err != nil {
		t.Fatal(err)
	}
	data, err := nsisTemplateData(appDir, t.TempDir(), cfg, app, "x64", opts, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := nsisTemplateFS.ReadFile("nsis_template/installer.nsi")
	if err != nil {
		t.Fatal(err)
	}
	script, err := renderNSISTemplate(string(tpl), data)
	if err != nil {
		t.Fatal(err)
	}
	for ext, item := range map[string]string{"note": `"Demo.Note" "Notes & comments"`, "nb": `"Demo.Note" "Notes & comments"`, "tif": `"tif" "TIF File"`, "tiff": `"tiff" "TIFF File"`, "txt": `"txt" "TXT File"`} {
		want := `!insertmacro APP_ASSOCIATE "` + ext + `" ` + item
		class, _, _ := strings.Cut(item, " ")
		undo := `!insertmacro APP_UNASSOCIATE "` + ext + `" ` + class
		for _, line := range []string{want, undo} {
			if strings.Count(script, line) != 1 {
				t.Errorf("expected once: %s", line)
			}
		}
	}
}

func TestRenderMSITemplateFileAssociations(t *testing.T) {
	appDir, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	cfg := installerTestConfig()
	cfg.Bundle.FileAssociations = json.RawMessage(documentTypes)
	opts, err := resolveMSIOptions(cfg)
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	tpl, d, err := msiTemplateData(appDir, work, cfg, app, "x64", opts)
	if err != nil {
		t.Fatal(err)
	}
	src, err := renderMSITemplate(tpl, d, work, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal([]byte(src), new(struct{})); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"note", "nb", "tif", "tiff", "txt"} {
		desc := ""
		if ext == "note" || ext == "nb" {
			desc = "Notes &amp; comments"
		}
		for _, item := range []string{
			`<ProgId Id="Demo App.` + ext + `" Advertise="yes" Description="` + desc + `">`,
			`<Extension Id="` + ext + `" Advertise="yes">`,
		} {
			if strings.Count(src, item) != 1 {
				t.Errorf("expected once: %s", item)
			}
		}
	}
	if strings.Count(src, `<Verb Id="open" Command="Open with Demo App" Argument="&quot;%1&quot;" />`) != 5 {
		t.Error("missing open verb")
	}
}

func TestFileAssociationsMigration(t *testing.T) {
	src := filepath.Join(t.TempDir(), "src-tauri")
	file := filepath.Join(src, "tauri.conf.json")
	for _, input := range []string{`[{"ext":[".note"],"mime-type":"text/x-note"}]`, `[]`, `null`} {
		writeTestFile(t, file, `{"identifier":"org.example.notes","bundle":{"fileAssociations":`+input+`}}`)
		_, out, warnings, err := migrate.TranslateConfigWithJSON(src)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range warnings {
			if strings.Contains(w, "fileAssociations") {
				t.Fatal(w)
			}
		}
		cfg, err := core.ParseConfig(out)
		if err != nil {
			t.Fatal(err)
		}
		got, err := fileAssociations(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(input, "note") && (len(got) != 1 || len(got[0].Ext) != 1 || got[0].Ext[0] != "note" || got[0].MimeType == nil || *got[0].MimeType != "text/x-note") {
			t.Errorf("wrong file type: %s", out)
		}
	}
	for _, input := range []string{`{}`, `[{}]`, `[{"ext":"txt"}]`, `[{"ext":[],"role":"writer"}]`, `[{"ext":[],"rank":"First"}]`, `[{"ext":[],"exportedType":{}}]`} {
		writeTestFile(t, file, `{"identifier":"org.example.notes","bundle":{"fileAssociations":`+input+`}}`)
		if _, _, _, err := migrate.TranslateConfigWithJSON(src); err == nil || !strings.Contains(err.Error(), "fileAssociations") {
			t.Errorf("invalid %s: %v", input, err)
		}
	}
}
