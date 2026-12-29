package migrate

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const sqlConfig = `{"identifier":"org.example.sql","productName":"App","plugins":{"sql":{"preload":["sqlite:journal.db"]}}}`
const sqlCargo = `[dependencies]
tauri-plugin-sql={version="2", features=["sqlite","postgres"]}
`

func TestSQLMigrationBuilder(t *testing.T) {
	report, main := pluginApp(t, sqlConfig, sqlCargo, `
use tauri_plugin_sql::{Builder as Database, Migration as Step, MigrationKind as Kind};
const DB: &str="sqlite:journal.db";
fn main() {
    let steps: Vec<Step> = vec![
        Step {
            version: 1_000_i64,
            description: "create",
            sql: r#"CREATE TABLE journal (n INT, t TEXT);
  INSERT INTO journal VALUES (0, 'a, {b} // c');
"#,
            kind: Kind::Up,
        },
        Step {description:"remove",version:1001, kind: Kind::Down,sql:"DROP TABLE journal;"},
    ];
    tauri::Builder::default().plugin(Database::default()
        .add_migrations(DB,steps)
        .add_migrations("postgres://localhost/app", vec![
            Step{version:3,sql:"SELECT 1;
SELECT \
        \x32;\n",description:"ch\u{61}nge",kind:Kind::Up},
        ]).build());
}`)
	for _, want := range []string{
		`tauriplugin.SQL(tauriplugin.SQLDrivers(tauriplugin.SQLite(), sqlpostgres.Driver()), tauriplugin.SQLMigrations("sqlite:journal.db"`,
		`tauriplugin.SQLMigration{Version: 1000, Description: "create", SQL: "CREATE TABLE journal (n INT, t TEXT);\n  INSERT INTO journal VALUES (0, 'a, {b} // c');\n"}`,
		`SQL: "DROP TABLE journal;", Down: true`,
		`tauriplugin.SQLMigrations("postgres://localhost/app", tauriplugin.SQLMigration{Version: 3, Description: "change", SQL: "SELECT 1;\nSELECT 2;\n"})`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %q", want)
		}
	}
	if s := strings.Join(report.Warnings, "\n"); strings.Contains(s, "tauriplugin.SQLMigrations") || strings.Contains(s, "tauri_plugin_sql with a Builder") {
		t.Error(s)
	}
	if t.Failed() {
		t.Log(main)
		return
	}
	vetGenerated(t, report.OutputDir)
}

func TestSQLDynamicMigrations(t *testing.T) {
	const step = `tauri_plugin_sql::Migration{version:1,description:"a",sql:"SELECT 1",kind:tauri_plugin_sql::MigrationKind::Up}`
	for name, code := range map[string]string{
		"runtime steps":   `.add_migrations("sqlite:a.db",steps())`,
		"runtime query":   `.add_migrations("sqlite:a.db",vec![` + strings.Replace(step, `"SELECT 1"`, `query()`, 1) + `])`,
		"partial":         `.add_migrations("sqlite:a.db",vec![` + step + `]).add_migrations(url(),vec![])`,
		"partial list":    `.add_migrations("sqlite:a.db",vec![` + step + `,more()])`,
		"runtime version": `.add_migrations("sqlite:a.db",vec![` + strings.Replace(step, "version:1", "version:_1", 1) + `])`,
	} {
		t.Run(name, func(t *testing.T) {
			r, main := pluginApp(t, sqlConfig, sqlCargo, `fn main(){tauri::Builder::default().plugin(tauri_plugin_sql::Builder::default()`+code+`.build());}`)
			if strings.Contains(main, "tauriplugin.SQLMigrations(") || !strings.Contains(main, "sqlpostgres.Driver()") || !strings.Contains(strings.Join(r.Warnings, "\n"), "tauriplugin.SQLMigrations") {
				t.Fatalf("unresolved migrations, warnings %q", r.Warnings)
			}
		})
	}
}

func TestSQLConditionalRegistration(t *testing.T) {
	const app = `tauri::Builder::default().plugin(tauri_plugin_sql::Builder::default().add_migrations("sqlite:a.db",vec![tauri_plugin_sql::Migration{version:1,description:"never",sql:"DELETE FROM t",kind:tauri_plugin_sql::MigrationKind::Up}]).build());`
	for name, src := range map[string]string{
		"function":  `#[cfg(target_os="windows")] fn run(){` + app + `}`,
		"scope":     `#[cfg(target_os="macos")] mod platform { pub fn run(){` + app + `}}`,
		"branch":    `fn main(){ if enabled() { ` + app + ` }}`,
		"helper":    `fn optional_app(){` + app + `}`,
		"statement": `fn main(){ #[cfg(debug_assertions)] ` + app + `}`,
	} {
		t.Run(name, func(t *testing.T) {
			report, main := pluginApp(t, sqlConfig, sqlCargo, src)
			if strings.Contains(main, "DELETE FROM t") || !strings.Contains(strings.Join(report.Warnings, "\n"), "tauriplugin.SQLMigrations") {
				t.Fatalf("conditional migration was not deferred, warnings %q", report.Warnings)
			}
		})
	}
}

func TestSQLIncludeStr(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(dir, "src-tauri")
	src := filepath.Join(project, "src", "backend")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	const query = "\ufeffSELECT 1;\r\nSELECT 2;\r\n"
	for name, text := range map[string]string{"migration.sql": query, "broken.sql": "\xff", "ignored.txt": query, "../outside.sql": query} {
		if err := os.WriteFile(filepath.Join(project, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"migration.sql", "broken.sql", "ignored.txt", "../outside.sql", "missing.sql"} {
		t.Run(name, func(t *testing.T) {
			rust := `fn run(){tauri::Builder::default().plugin(tauri_plugin_sql::Builder::default().add_migrations("sqlite:a.db",vec![
                tauri_plugin_sql::Migration{version:1,description:"x",sql:include_str!(r#"../../` + name + `"#),kind:tauri_plugin_sql::MigrationKind::Up}
            ]).build());}`
			if err := os.WriteFile(filepath.Join(src, "mod.rs"), []byte(rust), 0o600); err != nil {
				t.Fatal(err)
			}
			result, err := scanRustProject(project, false, true)
			if err != nil {
				t.Fatal(err)
			}
			opt := result.pluginBuilders["sql"]
			if name == "migration.sql" {
				if !strings.Contains(opt.call, "SQL: "+strconv.Quote(query)) {
					t.Errorf("missing exact script bytes in %q", opt.call)
				}
			} else if !opt.unresolved || opt.call != "" {
				t.Errorf("unexpected option for %s", name)
			}
		})
	}
}
