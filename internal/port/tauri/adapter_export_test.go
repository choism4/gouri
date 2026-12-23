package tauri

// AdapterBuilderForTest omits native plugins. The manager, pending view,
// registration and protocol handlers are the ones used by the application.
func AdapterBuilderForTest() *Builder          { return fakeBuilder() }
func AdapterManagerForTest(a *App) *AppManager { return a.manager() }
