// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauripluginfs

import (
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// An entry of a scope is a text or an object with one. A folder that the system does not have is left out.
func TestDecodeEntry(t *testing.T) {
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{PackageInfo: tauriutils.PackageInfo{Name: "App"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	decode := decodeEntry(app.Handle().Path())
	home, err := app.Handle().Path().HomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{
		`"$HOME/a/*"`:          filepath.Join(home, "a", "*"),
		`{"path":"$HOME/**"}`:  filepath.Join(home, "**"),
		`{"path":"/x","y":[]}`: filepath.FromSlash("/x"),
		`{"url":"x"}`:          "error data did not match any variant of untagged enum EntryRaw",
		`null`:                 "error data did not match any variant of untagged enum EntryRaw",
		`3`:                    "error data did not match any variant of untagged enum EntryRaw",
	} {
		var v acl.Value
		if err := v.UnmarshalJSON([]byte(text)); err != nil {
			t.Fatal(err)
		}
		got := "nothing"
		if p, err := decode(v); err != nil {
			got = "error " + err.Error()
		} else if p != nil {
			got = *p
		}
		if got != want {
			t.Errorf("%s = %s, want %s", text, got, want)
		}
	}
}
