package tauri

import rt "github.com/choism4/gouri/internal/port/tauriruntime"

// AdapterBuilderForTest omits native plugins. The manager, pending view,
// registration and protocol handlers are the ones used by the application.
func AdapterBuilderForTest() *Builder          { return fakeBuilder() }
func AdapterManagerForTest(a *App) *AppManager { return a.manager() }

func AdapterPairForTest(a *App, p *rt.PendingWebview) (*Webview, error) {
	id := new(viewIdentity)
	if err := a.manager().prepareWebview(a, p, "main", id); err != nil {
		return nil, err
	}
	_, w, err := fakePair(a, "main", p.Label)
	if err == nil {
		w.identity = id
	}
	return w, err
}
