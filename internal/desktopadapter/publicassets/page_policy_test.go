package publicassets_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/desktopadapter/publicassets"
	"github.com/choism4/gouri/pkg/core"
)

// TestPolicyNamesTheScriptsOfThePage asks the application for its page, with each value of
// app.security.dangerousDisableAssetCspModification.
func TestPolicyNamesTheScriptsOfThePage(t *testing.T) {
	const page = `<!DOCTYPE html><html><head><style>p{}</style><script src="https://example.org/x.js"></script></head><body><script>alert(1)</script></body></html>`
	files := fstest.MapFS{"index.html": {Data: []byte(page)}, "a/b.js": {Data: []byte("one\r\ntwo")}, "c.mjs": {Data: []byte("three")}, "d.css": {Data: []byte("p{}")}}
	hash := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	scripts := []string{hash("alert(1)"), hash("one\ntwo"), hash("three")}
	slices.Sort(scripts)
	number := regexp.MustCompile(`nonce-\d+`)

	for _, tc := range []struct {
		setting       string // "" for none
		script, style bool
	}{{"", false, false}, {"false", true, true}, {"true", false, false}, {`["style-src"]`, true, false}, {`["script-src"]`, false, true}, {`["script-src","style-src"]`, false, false}, {"[]", true, true}} {
		t.Run(tc.setting, func(t *testing.T) {
			security := `{"csp": "default-src 'self'; style-src 'unsafe-inline'"}`
			if tc.setting != "" {
				security = strings.TrimSuffix(security, "}") + `, "dangerousDisableAssetCspModification": ` + tc.setting + "}"
			}
			cfg := core.Config{ProductName: "p", Identifier: "i", Assets: files, App: core.AppConfig{UseTauriOrigin: true}}
			if err := json.Unmarshal([]byte(security), &cfg.App.Security); err != nil {
				t.Fatal(err)
			}
			handlers, _, _ := connected(t, cfg, publicassets.Options{})
			got := request(t, handlers["tauri"], "GET", "tauri://localhost/", nil)
			value, _ := got.Headers.GetStr("content-security-policy")
			header := string(value.Bytes())
			policy := map[string][]string{}
			for _, d := range strings.Split(number.ReplaceAllString(header, "nonce"), ";") {
				words := strings.Fields(d)
				slices.Sort(words[1:])
				policy[words[0]] = words[1:]
			}
			var wantScript []string
			wantStyle := []string{"'unsafe-inline'"}
			if tc.script {
				wantScript = append([]string{"'nonce'", "'self'"}, scripts...)
			}
			if tc.style {
				wantStyle = []string{"'nonce'", "'self'", "'unsafe-inline'"}
			}
			if !slices.Equal(policy["script-src"], wantScript) || !slices.Equal(policy["style-src"], wantStyle) {
				t.Errorf("policy %q\nwant script-src %q, style-src %q", header, wantScript, wantStyle)
			}
			html := string(got.Body)
			if strings.Contains(html, "__TAURI") || !tc.script && !tc.style && html != page {
				t.Errorf("page %s", html)
			}
			for tag, want := range map[string]bool{`<style nonce="`: tc.style, `<script src="https://example.org/x.js" nonce="`: tc.script} {
				if strings.Contains(html, tag) != want {
					t.Errorf("%s is there: %v, in %s", tag, !want, html)
				}
			}
			for _, n := range regexp.MustCompile(`nonce="(\d+)"`).FindAllStringSubmatch(html, -1) {
				if !strings.Contains(header, "'nonce-"+n[1]+"'") {
					t.Errorf("the policy does not have the number %s", n[1])
				}
			}
		})
	}
}
