package migrate

import (
	"strings"
	"testing"
)

func TestProfileConstants(t *testing.T) {
	source := `mod account {
   pub const READER:[u8;16]=[0x2au8;16];
   pub const NEXT:[u8;16usize]=READER;
 }
 use account::NEXT as ACTIVE;
 ` + desktopSetupSource(`let w=state.get_webview_window("main").unwrap();
 w.set_title("Start")?;
 View::from_config(state,&state.config().app.windows[1])?
   .data_store_identifier(ACTIVE).profile_identifier(account::READER)
   .title("Reader").build()?;`)
	r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
	id := "[16]byte{" + strings.Repeat("42, ", 15) + "42}"
	for _, want := range []string{`.SetTitle("Start")`, ".DataStoreIdentifier(" + id + ")", ".ProfileIdentifier(" + id + ")", `.Title("Reader")`} {
		var ok bool
		_, main, ok = strings.Cut(main, want)
		if !ok {
			t.Fatalf("missing %q, warnings %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestUnresolvedProfileConstants(t *testing.T) {
	for _, decl := range []string{
		`const ID:[u8;16]=OTHER; const OTHER:[u8;16]=ID;`,
		`const ID:[u8;16]=compute();`,
		`#[cfg(windows)] const ID:[u8;16]=[1;16];`,
		`#[cfg(unix)] mod profiles{pub const ID:[u8;16]=[2;16];} use profiles::ID;`,
		`const ID:[u8;16]=[256;16];`,
		`const ID:[u8;8]=[1;16];`,
		`const ID:[u8;16]=[1;16];const ID:[u8;16]=[2;16];`,
	} {
		source := decl + "\n" + desktopSetupSource(`View::from_config(state,&state.config().app.windows[1])?.profile_identifier(ID).build()?;`)
		r, main := pluginApp(t, setupActionsConfig, setupActionsCargo, source)
		if strings.Contains(main, "WithSlimSetup(") || !strings.Contains(strings.Join(r.Warnings, " "), "window operations") {
			t.Fatalf("unexpected ID for %q, warnings %v", decl, r.Warnings)
		}
	}
}
