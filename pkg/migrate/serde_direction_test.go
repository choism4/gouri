package migrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGeneratedSerdeDirections(t *testing.T) {
	report, _ := pluginApp(t, `{"identifier":"org.example.events"}`, "", `
        #[derive(Debug, Serialize, Deserialize)]
        struct Settings {
            label: String,
            #[serde(skip_serializing)]
            initial_value: Option<String>,
            #[serde(skip_deserializing)]
            state: bool,
            #[serde(skip)]
            local: String,
        }
        #[derive(Debug, Serialize, Deserialize)]
        struct Action {
            name: String,
            #[serde(flatten, default, skip_serializing)]
            unknown: std::collections::BTreeMap<String, serde_json::Value>,
        }

        #[derive(Debug, Serialize, Deserialize)]
        struct Page {
            id: String,
            labels: Vec<String>,
            #[serde(flatten)]
            options: DisplayOptions,
            #[serde(flatten, default, skip_serializing_if = "HashMap::is_empty")]
            extra: std::collections::HashMap<String, serde_json::Value>,
        }

        #[derive(Debug, Serialize, Deserialize)]
        #[serde(rename_all = "camelCase")]
        struct DisplayOptions {
            font_size: i32,
            #[serde(skip_serializing_if = "Option::is_none")]
            title: Option<String>,
        }
    `)
	check, err := os.ReadFile(filepath.Join("testdata", "serde", "directions_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(report.OutputDir, "directions_test.go"), check, 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-mod=mod", "-run", "^TestRoundTrip$", ".")
	cmd.Dir = report.OutputDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
