package ipc

import (
	"testing"
	"testing/fstest"
)

// Events go to own pages, and to other pages that a capability lets listen.
func TestWhichPagesReceiveEvents(t *testing.T) {
	load := func(file string) *IPCPolicy {
		p, err := ParseTauriCapabilitiesFS(fstest.MapFS{"c.json": {Data: []byte(file)}}, ".")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	page := func(u string) *PageCall { return &PageCall{Window: "main", Origin: OriginFromURL(u), PageURL: u} }
	local := load(`{"identifier":"a","windows":["main"],"permissions":["core:event:default"]}`)
	remote := load(`{"identifier":"a","windows":["main"],"remote":{"urls":["https://good.example/*"]},"permissions":["core:event:allow-listen"]}`)
	other := load(`{"identifier":"a","windows":["main"],"remote":{"urls":["https://good.example/*"]},"permissions":["core:event:allow-emit"]}`)
	router := NewRouter()
	router.SetPolicy(remote)
	html := page("about:blank")
	html.AppDocument = true
	for name, tc := range map[string]struct {
		guard RuntimeGuard
		page  *PageCall
		want  bool
	}{
		"own page":                           {RuntimeGuard{Policy: local}, page("gouri://localhost/"), true},
		"own page, no policy":                {RuntimeGuard{}, page("gouri://localhost/"), true},
		"own page, no permission":            {RuntimeGuard{Policy: other}, page("gouri://localhost/"), true},
		"development server":                 {RuntimeGuard{Origins: []string{"http://localhost:5173"}}, page("http://localhost:5173/x"), true},
		"document of the application":        {RuntimeGuard{}, html, true},
		"blank page":                         {RuntimeGuard{}, page("about:blank"), false},
		"no page yet":                        {RuntimeGuard{}, nil, false},
		"unknown page":                       {RuntimeGuard{}, page(""), false},
		"other site":                         {RuntimeGuard{Policy: local}, page("https://example.com/"), false},
		"other site, no policy":              {RuntimeGuard{}, page("https://example.com/"), false},
		"other site, everything allowed":     {RuntimeGuard{Policy: AllowAll()}, page("https://example.com/"), false},
		"named site":                         {RuntimeGuard{Policy: remote}, page("https://good.example/x"), true},
		"another site than the named one":    {RuntimeGuard{Policy: remote}, page("https://example.com/"), false},
		"named site that may not listen":     {RuntimeGuard{Policy: other}, page("https://good.example/x"), false},
		"named site, policy on the router":   {RuntimeGuard{Raw: rawFor(router)}, page("https://good.example/x"), true},
		"another site, policy on the router": {RuntimeGuard{Raw: rawFor(router)}, page("https://example.com/"), false},
	} {
		if got := tc.guard.MayReceiveEvents(tc.page); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
