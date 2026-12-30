package wkwebview

import "slices"

// The part of the fake for the delegates. A block is an object that has to be called exactly once.

func (f *fake) CallBlockInt(block ID, value int) { f.callBlock(block, value) }
func (f *fake) CallBlockID(block, value ID) {
	if value == 0 {
		f.callBlock(block, nil)
		return
	}
	f.callBlock(block, f.live(value, "block").url)
}

func (f *fake) callBlock(block ID, value any) {
	defer f.on("CallBlock", block)()
	o := f.live(block, "CallBlock")
	if o.called = append(o.called, value); len(o.called) > 1 {
		f.exception("a block is called twice")
	}
}

// answer is WebKit asking fn for something. It returns what fn passes to the block; never calling it
// raises an exception.
func (f *fake) answer(fn func(block ID)) any {
	f.t.Helper()
	block := f.object("block")
	defer f.drop(block)
	f.AutoreleasePool(func() { fn(block) })
	called := f.objects[block].called
	if len(called) == 0 {
		f.exception("a block is never called")
		return nil
	}
	return called[0]
}

// request makes a request object, without a URL if that is "".
func (f *fake) newRequest(url string) ID {
	id := f.object("request")
	f.objects[id].url = url
	return id
}

func (f *fake) ActionRequest(a ID) ID {
	return f.getter("ActionRequest", a, func(o *object) ID { return o.request })
}
func (f *fake) ActionNavigationType(a ID) int { return f.live(a, "navigationType").navigationType }
func (f *fake) ActionTarget(a ID) (mainFrame, ok bool) {
	o := f.live(a, "targetFrame")
	return !o.subFrame && !o.noTarget, !o.noTarget
}
func (f *fake) ErrorDetails(e ID) (domain string, code int, message, url string) {
	o := f.live(e, "error")
	return o.domain, o.navigationType, o.message, o.url
}
func (f *fake) ActionRespondsToShouldPerformDownload(a ID) bool {
	return !f.live(a, "responds").noDownloads
}
func (f *fake) ActionShouldPerformDownload(a ID) bool {
	o := f.live(a, "shouldPerformDownload")
	if o.noDownloads {
		f.exception("shouldPerformDownload is not known here")
	}
	return o.download
}
func (f *fake) NavigationResponseCanShowMIMEType(r ID) bool { return f.live(r, "mime").showable }
func (f *fake) NavigationResponseHeader(r ID, name string) (string, bool) {
	v, ok := f.live(r, "header").responseFields[name]
	return v, ok
}
func (f *fake) DownloadSetDelegate(d, delegate ID) {
	f.set("DownloadSetDelegate", d, func(o *object) { o.delegate = delegate }, delegate)
}
func (f *fake) DownloadOriginalRequest(d ID) ID {
	return f.getter("DownloadOriginalRequest", d, func(o *object) ID { return o.request })
}
func (f *fake) FileURLWithPath(path string) ID {
	id := f.object("file url")
	f.objects[id].url = path
	return id
}

// Popups.

// open is a page that calls window.open. It returns the new web view, borrowed from the test, or 0.
func (f *fake) open(v *InnerWebView, url string) (created ID) {
	onCall := f.onCall
	f.onCall = nil
	config, action, features := f.NewConfiguration(), f.object("action"), f.object("features")
	f.onCall = onCall
	f.objects[action].request = f.newRequest(url)
	f.AutoreleasePool(func() {
		// WebKit uses these after the delegate has returned.
		opener, delegate := f.keep(v.webview), f.objects[v.webview].ui
		defer f.drop(opener)
		created = uiCreateWebView(delegate, opener, config, action, features)
		if created != 0 && f.live(created, "created").from != config {
			f.exception("the web view was not made with the configuration")
		}
	})
	f.drop(config)
	f.drop(action)
	f.drop(features)
	return created
}

// popups are the open windows that openWindow has made.
func (f *fake) popups() (all []ID) {
	for id, o := range f.objects {
		if o.kind == "popup window" && o.refs > 0 && !o.closed {
			all = append(all, id)
		}
	}
	slices.Sort(all)
	return all
}

func (f *fake) NewWindow(frame NSRect, styleMask uint) ID {
	id := f.made("NewWindow", "popup window")
	if id != 0 {
		f.objects[id].frame, f.objects[id].mask = frame, styleMask
	}
	return id
}
func (f *fake) WindowSetDelegate(w, d ID) {
	f.set("WindowSetDelegate", w, func(o *object) { o.delegate = d }, d)
}
func (f *fake) WindowMakeKeyAndOrderFront(w ID) {
	f.set("WindowMakeKeyAndOrderFront", w, func(o *object) {
		if o.closed {
			f.errorf("WindowMakeKeyAndOrderFront on a closed window")
		}
		o.visible = true
	})
}
func (f *fake) WindowScreenFrame(w ID) (NSRect, bool) {
	defer f.on("WindowScreenFrame", w)()
	return NSRect{Origin: f.screen, Size: NSSize{Width: 1920, Height: 1080}}, !f.noScreen
}
func (f *fake) NewWKWebView(frame NSRect, config ID) ID {
	id := f.made("NewWKWebView", "webview")
	if id != 0 {
		f.copyConfiguration(id, frame, config)
	}
	return id
}
func (f *fake) IsWKWebView(id ID) bool { return f.live(id, "isKindOfClass:").kind == "webview" }

func feature[T any](f *fake, name string, id ID, field func(*windowFeatures) *T) *T {
	defer f.on("WindowFeatures"+name, id)()
	return field(&f.features)
}
func (f *fake) WindowFeaturesWidth(id ID) *float64 {
	return feature(f, "Width", id, func(w *windowFeatures) *float64 { return w.Width })
}
func (f *fake) WindowFeaturesHeight(id ID) *float64 {
	return feature(f, "Height", id, func(w *windowFeatures) *float64 { return w.Height })
}
func (f *fake) WindowFeaturesX(id ID) *float64 {
	return feature(f, "X", id, func(w *windowFeatures) *float64 { return w.X })
}
func (f *fake) WindowFeaturesY(id ID) *float64 {
	return feature(f, "Y", id, func(w *windowFeatures) *float64 { return w.Y })
}
func (f *fake) WindowFeaturesAllowsResizing(id ID) *bool {
	return feature(f, "AllowsResizing", id, func(w *windowFeatures) *bool { return w.AllowsResizing })
}

// close is the user closing a popup. AppKit uses the window after it has told the delegate.
func (f *fake) closePopup(w ID) {
	f.AutoreleasePool(func() {
		if d := f.live(w, "close").delegate; d != 0 {
			f.live(d, "windowWillClose:")
			popupWillClose(d, w)
		}
		f.live(w, "after windowWillClose:").closed = true
	})
}

// The panel.

func (f *fake) OpenPanel() ID                                     { return f.made("OpenPanel", "panel") }
func (f *fake) OpenPanelSetCanChooseFiles(_ ID, on bool)          { f.panel.files = on }
func (f *fake) OpenPanelSetAllowsMultipleSelection(_ ID, on bool) { f.panel.multiple = on }
func (f *fake) OpenPanelSetCanChooseDirectories(_ ID, on bool)    { f.panel.directories = on }
func (f *fake) OpenPanelRunModal(p ID) int {
	defer f.on("OpenPanelRunModal", p)()
	if f.panel.running != nil {
		f.panel.running()
	}
	return f.panel.answer
}
func (f *fake) OpenPanelURLs(p ID) ID {
	defer f.on("OpenPanelURLs", p)()
	id := f.object("urls")
	f.objects[id].url = f.panel.urls
	return id
}
func (f *fake) OpenPanelParametersAllowsMultipleSelection(p ID) bool {
	return slices.Contains(f.live(p, "params").paths, "multiple")
}
func (f *fake) OpenPanelParametersAllowsDirectories(p ID) bool {
	return slices.Contains(f.live(p, "params").paths, "directories")
}

// Drag and drop, and the mouse.

func (f *fake) DraggingFileURLPaths(i ID) []string { return f.live(i, "paths").paths }
func (f *fake) DraggingFilenames(i ID) []string    { return f.live(i, "filenames").filenames }
func (f *fake) DraggingLocation(i ID) NSPoint      { return f.live(i, "location").event.at }
func (f *fake) WebViewSuperDraggingEntered(w, i ID) uint {
	defer f.on("super draggingEntered:", w, i)()
	return f.superDrag
}
func (f *fake) WebViewSuperDraggingUpdated(w, i ID) uint {
	defer f.on("super draggingUpdated:", w, i)()
	return f.superDrag
}
func (f *fake) WebViewSuperPerformDragOperation(w, i ID) bool {
	defer f.on("super performDragOperation:", w, i)()
	return f.superDrop
}
func (f *fake) WebViewSuperDraggingExited(w, i ID) { defer f.on("super draggingExited:", w, i)() }

func (f *fake) EventType(e ID) uint                { return f.live(e, "type").event.kind }
func (f *fake) EventButtonNumber(e ID) int         { return f.live(e, "button").event.button }
func (f *fake) EventClickCount(e ID) int           { return f.live(e, "clicks").event.clicks }
func (f *fake) EventModifierFlags(e ID) uint       { return f.live(e, "mods").event.mods }
func (f *fake) EventLocationInWindow(e ID) NSPoint { return f.live(e, "location").event.at }
func (f *fake) PressedMouseButtons() uint          { return f.pressed }
func (f *fake) ViewConvertPointFromWindow(v ID, p NSPoint) NSPoint {
	o := f.live(v, "convert").frame.Origin
	return NSPoint{X: p.X - o.X, Y: p.Y - o.Y}
}
func (f *fake) ViewMouseDown(v, e ID)        { defer f.on("mouseDown:", v, e)() }
func (f *fake) ViewMouseUp(v, e ID)          { defer f.on("mouseUp:", v, e)() }
func (f *fake) WebViewPageZoom(w ID) float64 { return f.live(w, "zoom").zoom }

func (f *fake) WindowClose(window ID) {
	if f.live(window, "close").closed {
		f.errorf("second native close")
	}
	// AppKit may run another callback before posting windowWillClose:.
	f.on("WindowClose")()
	f.closePopup(window)
}
