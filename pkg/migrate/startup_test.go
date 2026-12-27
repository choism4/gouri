package migrate

import (
	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/pkg/core"
	"testing"
)

func TestTauriStartupWindows(t *testing.T) {
	for _, tc := range []struct {
		app     string
		total   int
		startup string
	}{
		{`{}`, 0, ""}, {`{"windows":[]}`, 0, ""},
		{`{"windows":[{"label":"defer","create":false},{"label":"start"},{"label":"hidden","visible":false,"create":true}]}`, 3, "start hidden "},
	} {
		_, b, _, err := TranslateConfigBytesWithJSON([]byte(`{"identifier":"com.example.test","app":`+tc.app+`}`), "Demo")
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := core.ParseConfig(b)
		if err != nil {
			t.Fatal(err)
		}
		app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: "darwin"})
		if err != nil {
			t.Fatal(err)
		}
		var got string
		for _, w := range app.Config.App.Windows {
			if w.Create {
				got += w.Label + " "
			}
		}
		if got != tc.startup || len(app.Config.App.Windows) != tc.total {
			t.Errorf("%s: startup %q, %d declarations", tc.app, got, len(app.Config.App.Windows))
		}
	}
	cfg, err := core.ParseConfig([]byte(`{"productName":"Demo","identifier":"com.example.native","app":{"windows":[]}}`))
	if err != nil || len(cfg.App.Windows) != 1 {
		t.Fatal("native default window changed", err)
	}
}
