//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"
	"fmt"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
)

// WindowBuilder creates a native window with no initial webview. Use
// NewWebviewWindowBuilder for the usual one-window, one-webview pair.
type WindowBuilder struct {
	source any
	label  string
	config *builderConfig
	edits  []windowBuilderEdit
}

type windowBuilderEdit func(tauri.Manager, *tauri.WindowBuilder) (*tauri.WindowBuilder, error)

// NewWindowBuilder corresponds to tauri::window::WindowBuilder::new.
// source can be the running app, its AppHandle or a native handle.
func NewWindowBuilder(source any, label string) *WindowBuilder {
	return &WindowBuilder{source: source, label: label}
}

// WindowBuilderFromConfig uses a declaration in the active app.windows,
// including one with create set to false. The index is zero-based.
func WindowBuilderFromConfig(source any, index int) *WindowBuilder {
	return &WindowBuilder{source: source, config: &builderConfig{index: index}}
}

// WindowBuilderFromOptions creates a native window builder from a copy of
// a declaration. Subsequent assignments to the original fields are local.
func WindowBuilderFromOptions(source any, opts core.WindowOptions) *WindowBuilder {
	return &WindowBuilder{source: source, config: &builderConfig{options: &opts}}
}

type builderConfig struct {
	index   int
	options *core.WindowOptions
}

func (c *builderConfig) resolve(m tauri.Manager) (*tauriutils.WindowConfig, error) {
	if c.options != nil {
		return desktopadapter.NativeBuilderConfig(webviewWindowApp(m), *c.options)
	}
	index := c.index
	windows := m.Config().App.Windows
	if index < 0 || index >= len(windows) {
		return nil, fmt.Errorf("missing app.windows[%d]", index)
	}
	return &windows[index], nil
}

func (b *WindowBuilder) edit(f func(*tauri.WindowBuilder) *tauri.WindowBuilder) *WindowBuilder {
	return b.tryEdit(func(_ tauri.Manager, w *tauri.WindowBuilder) (*tauri.WindowBuilder, error) { return f(w), nil })
}

func (b *WindowBuilder) tryEdit(f windowBuilderEdit) *WindowBuilder {
	b.edits = append(b.edits, f)
	return b
}

// Menu snapshots this window's menu. The native handle belongs to the
// application and is built on the same dispatcher as the window.
func (b *WindowBuilder) Menu(menu AppMenu) *WindowBuilder {
	menu.Items = desktopadapter.CloneMenuItems(menu.Items)
	return b.tryEdit(func(m tauri.Manager, w *tauri.WindowBuilder) (*tauri.WindowBuilder, error) {
		bar, err := desktopadapter.BuildAppMenu(m.AppHandle(), menu)
		if err != nil {
			return nil, err
		}
		defer bar.Close()
		return w.Menu(bar), nil
	})
}

// OnMenuEvent registers a listener for the window being built.
func (b *WindowBuilder) OnMenuEvent(fn func(MenuWindow, string)) *WindowBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WindowBuilder) *tauri.WindowBuilder {
		return w.OnMenuEvent(desktopadapter.WindowMenuListener(fn))
	})
}

// Icon snapshots the icon for this window. A missing icon is a
// configuration error, even when BuildOptional discards build failures.
func (b *WindowBuilder) Icon(icon WindowIcon) *WindowBuilder {
	snapshot, err := desktopadapter.SnapshotWindowIcon(icon)
	return b.tryEdit(func(_ tauri.Manager, w *tauri.WindowBuilder) (*tauri.WindowBuilder, error) {
		if err != nil {
			return nil, err
		}
		return w.Icon(snapshot)
	})
}

// Effects sets the native effects applied when the window is created.
func (b *WindowBuilder) Effects(config WindowEffectsConfig) *WindowBuilder {
	snapshot := config.Clone()
	return b.edit(func(w *tauri.WindowBuilder) *tauri.WindowBuilder { return w.Effects(snapshot) })
}

// Parent sets a native owner from this application. The original window
// must still be alive when Build runs.
func (b *WindowBuilder) Parent(parent Window) *WindowBuilder {
	return b.linkParent(parent, (*tauri.WindowBuilder).Parent)
}

// Owner sets the owner of a window on Windows.
func (b *WindowBuilder) Owner(owner Window) *WindowBuilder {
	return b.linkParent(owner, (*tauri.WindowBuilder).Owner)
}

// TransientFor sets the transient parent on Linux.
func (b *WindowBuilder) TransientFor(parent Window) *WindowBuilder {
	return b.linkParent(parent, (*tauri.WindowBuilder).TransientFor)
}

func (b *WindowBuilder) linkParent(parent Window, link func(*tauri.WindowBuilder, *tauri.Window) (*tauri.WindowBuilder, error)) *WindowBuilder {
	return b.tryEdit(func(m tauri.Manager, native *tauri.WindowBuilder) (*tauri.WindowBuilder, error) {
		w := desktopWindow(parent)
		if w == nil || m.GetWindow(w.Label()) != w {
			return nil, &tauri.Error{Kind: tauri.ErrKindWindowNotFound}
		}
		return link(native, w)
	})
}

func (b *WindowBuilder) InnerSizeConstraints(limits WindowSizeConstraints) *WindowBuilder {
	return b.edit(func(w *tauri.WindowBuilder) *tauri.WindowBuilder { return w.InnerSizeConstraints(limits) })
}

// Build creates the window and registers it with the application manager.
func (b *WindowBuilder) Build() (Window, error) {
	return b.build(false)
}

// BuildOptional discards a failure of the final build, as in Rust's
// build().ok(). Configuration, menu and parent errors still propagate.
func (b *WindowBuilder) BuildOptional() (Window, error) {
	return b.build(true)
}

func (b *WindowBuilder) build(optional bool) (Window, error) {
	m := desktopManager(b.source)
	if m == nil {
		return nil, errors.New("window: missing desktop manager")
	}
	var native *tauri.WindowBuilder
	if b.config == nil {
		native = tauri.NewWindowBuilder(m, b.label)
	} else {
		cfg, err := b.config.resolve(m)
		if err != nil {
			return nil, err
		}
		native, err = tauri.WindowBuilderFromConfig(m, cfg)
		if err != nil {
			return nil, err
		}
	}
	for _, edit := range b.edits {
		next, err := edit(m, native)
		if err != nil {
			native.Close()
			return nil, err
		}
		native = next
	}
	w, err := native.Build()
	if err != nil {
		if optional {
			return nil, nil
		}
		return nil, err
	}
	return windowHandle(w), nil
}

func (b *WindowBuilder) Title(value string) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Title(value) })
}

func (b *WindowBuilder) WindowClassname(value string) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.WindowClassname(value) })
}

func (b *WindowBuilder) TabbingIdentifier(value string) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.TabbingIdentifier(value) })
}

func (b *WindowBuilder) Center() *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Center() })
}

func (b *WindowBuilder) PreventOverflow() *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.PreventOverflow() })
}

func (b *WindowBuilder) Focus() *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Focus() })
}

func (b *WindowBuilder) Position(x, y float64) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Position(x, y) })
}

func (b *WindowBuilder) InnerSize(width, height float64) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.InnerSize(width, height) })
}

func (b *WindowBuilder) MinInnerSize(width, height float64) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.MinInnerSize(width, height) })
}

func (b *WindowBuilder) MaxInnerSize(width, height float64) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.MaxInnerSize(width, height) })
}

func (b *WindowBuilder) Visible(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Visible(value) })
}

func (b *WindowBuilder) Resizable(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Resizable(value) })
}

func (b *WindowBuilder) Focused(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Focused(value) })
}

func (b *WindowBuilder) Focusable(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Focusable(value) })
}

func (b *WindowBuilder) Maximized(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Maximized(value) })
}

func (b *WindowBuilder) Maximizable(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Maximizable(value) })
}

func (b *WindowBuilder) Minimizable(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Minimizable(value) })
}

func (b *WindowBuilder) Closable(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Closable(value) })
}

func (b *WindowBuilder) Fullscreen(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Fullscreen(value) })
}

func (b *WindowBuilder) Transparent(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Transparent(value) })
}

func (b *WindowBuilder) Decorations(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Decorations(value) })
}

func (b *WindowBuilder) AlwaysOnTop(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.AlwaysOnTop(value) })
}

func (b *WindowBuilder) AlwaysOnBottom(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.AlwaysOnBottom(value) })
}

func (b *WindowBuilder) VisibleOnAllWorkspaces(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.VisibleOnAllWorkspaces(value) })
}

func (b *WindowBuilder) ContentProtected(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.ContentProtected(value) })
}

func (b *WindowBuilder) SkipTaskbar(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.SkipTaskbar(value) })
}

func (b *WindowBuilder) Shadow(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.Shadow(value) })
}

func (b *WindowBuilder) HiddenTitle(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.HiddenTitle(value) })
}

func (b *WindowBuilder) DragAndDrop(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.DragAndDrop(value) })
}

func (b *WindowBuilder) NoRedirectionBitmap(value bool) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.NoRedirectionBitmap(value) })
}

func (b *WindowBuilder) BackgroundColor(value WindowColor) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.BackgroundColor(value) })
}

func (b *WindowBuilder) Theme(value WindowTheme) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder {
		if value == ThemeSystem {
			return native.Theme(nil)
		}
		return native.Theme(&value)
	})
}

func (b *WindowBuilder) TitleBarStyle(value TitleBarStyle) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.TitleBarStyle(value) })
}

func (b *WindowBuilder) PreventOverflowWithMargin(value WindowSize) *WindowBuilder {
	return b.edit(func(native *tauri.WindowBuilder) *tauri.WindowBuilder { return native.PreventOverflowWithMargin(value) })
}

// WebviewBuilder creates a child in an existing native window. The
// webview label is independent of its parent's label and must be unique
// among the application's live webviews.
type WebviewBuilder struct {
	label  string
	target WebviewURL
	opener *NewWindowOpener
	config *builderConfig
	edits  []func(*tauri.WebviewBuilder) *tauri.WebviewBuilder
	err    error
}

// NewWebviewBuilder follows Tauri's URL parsing for app assets, external
// URLs and custom protocols. Pass "index.html" for WebviewUrl::default().
func NewWebviewBuilder(label, raw string) *WebviewBuilder {
	return &WebviewBuilder{label: label, target: tauriutils.ParseWebviewUrl(raw)}
}

// NewWebviewBuilderWithURL preserves the explicit URL variant of a child
// webview. Build reports an invalid variant or absolute URL.
func NewWebviewBuilderWithURL(label string, target WebviewURL) *WebviewBuilder {
	parsed, err := desktopadapter.BuilderURL(target)
	return &WebviewBuilder{label: label, target: parsed, err: err}
}

// WebviewBuilderFromConfig uses the webview settings at the given
// app.windows index in the parent's application.
func WebviewBuilderFromConfig(index int) *WebviewBuilder {
	return &WebviewBuilder{config: &builderConfig{index: index}}
}

// WebviewBuilderFromOptions creates a child webview builder from a copy
// of a declaration. Build resolves URLs using the parent application.
func WebviewBuilderFromOptions(opts core.WindowOptions) *WebviewBuilder {
	return &WebviewBuilder{config: &builderConfig{options: &opts}}
}

func (b *WebviewBuilder) edit(f func(*tauri.WebviewBuilder) *tauri.WebviewBuilder) *WebviewBuilder {
	b.edits = append(b.edits, f)
	return b
}

// Build corresponds to Window::add_child. The runtime creates the
// webview on the event loop, using the supplied logical or physical bounds.
func (b *WebviewBuilder) Build(parent Window, position WindowPosition, size WindowSize) (Webview, error) {
	if b.err != nil {
		return nil, b.err
	}
	w := desktopWindow(parent)
	if w == nil || w.GetWindow(w.Label()) != w {
		return nil, &tauri.Error{Kind: tauri.ErrKindWindowNotFound}
	}
	if position == nil || size == nil {
		return nil, errors.New("child webview: position and size are required")
	}
	var native *tauri.WebviewBuilder
	if b.config == nil {
		native = tauri.NewWebviewBuilder(b.label, b.target)
	} else {
		cfg, err := b.config.resolve(w)
		if err != nil {
			return nil, err
		}
		native, err = tauri.WebviewBuilderFromConfig(cfg)
		if err != nil {
			return nil, err
		}
	}
	for _, edit := range b.edits {
		native = edit(native)
	}
	if b.opener != nil {
		next, err := desktopadapter.ApplyOpener(native, *b.opener)
		if err != nil {
			native.Close()
			return nil, err
		}
		native = next
	}
	view, err := w.AddChild(native, position, size)
	if err != nil {
		return nil, err
	}
	return commandWebview{view}, nil
}

// WebviewsForWindow returns the views currently parented by this exact
// window. The order, like Tauri's map traversal, is unspecified.
func WebviewsForWindow(parent Window) []Webview {
	return WindowWebviews(parent)
}

func (b *WebviewBuilder) UserAgent(value string) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.UserAgent(value) })
}

func (b *WebviewBuilder) InitializationScript(value string) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.InitializationScript(value) })
}

func (b *WebviewBuilder) InitializationScriptForAllFrames(value string) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder {
		return native.InitializationScriptForAllFrames(value)
	})
}

func (b *WebviewBuilder) DataDirectory(value string) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.DataDirectory(value) })
}

func (b *WebviewBuilder) AdditionalBrowserArgs(value string) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.AdditionalBrowserArgs(value) })
}

func (b *WebviewBuilder) ExtensionsPath(value string) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.ExtensionsPath(value) })
}

func (b *WebviewBuilder) AutoResize() *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.AutoResize() })
}

func (b *WebviewBuilder) DisableDragDropHandler() *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.DisableDragDropHandler() })
}

func (b *WebviewBuilder) EnableClipboardAccess() *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.EnableClipboardAccess() })
}

func (b *WebviewBuilder) DisableJavaScript() *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.DisableJavaScript() })
}

func (b *WebviewBuilder) Focused(value bool) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.Focused(value) })
}

func (b *WebviewBuilder) Transparent(value bool) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.Transparent(value) })
}

func (b *WebviewBuilder) Incognito(value bool) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.Incognito(value) })
}

func (b *WebviewBuilder) AcceptFirstMouse(value bool) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.AcceptFirstMouse(value) })
}

func (b *WebviewBuilder) ZoomHotkeysEnabled(value bool) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.ZoomHotkeysEnabled(value) })
}

func (b *WebviewBuilder) BrowserExtensionsEnabled(value bool) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder {
		return native.BrowserExtensionsEnabled(value)
	})
}

func (b *WebviewBuilder) BrowserAcceleratorKeys(value bool) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.BrowserAcceleratorKeys(value) })
}

func (b *WebviewBuilder) UseHTTPSScheme(value bool) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.UseHTTPSScheme(value) })
}

func (b *WebviewBuilder) Devtools(value bool) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.Devtools(value) })
}

func (b *WebviewBuilder) AllowLinkPreview(value bool) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.AllowLinkPreview(value) })
}

func (b *WebviewBuilder) LimitNavigationsToAppBoundDomains(value bool) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder {
		return native.LimitNavigationsToAppBoundDomains(value)
	})
}

func (b *WebviewBuilder) GeneralAutofillEnabled(value bool) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.GeneralAutofillEnabled(value) })
}

func (b *WebviewBuilder) BackgroundColor(value WindowColor) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.BackgroundColor(value) })
}

func (b *WebviewBuilder) BackgroundThrottling(value BackgroundThrottlingPolicy) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.BackgroundThrottling(value) })
}

func (b *WebviewBuilder) ScrollBarStyle(value ScrollBarStyle) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.ScrollBarStyle(value) })
}

func (b *WebviewBuilder) DataStoreIdentifier(value [16]byte) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.DataStoreIdentifier(value) })
}

func (b *WebviewBuilder) ProfileIdentifier(value [16]byte) *WebviewBuilder {
	return b.edit(func(native *tauri.WebviewBuilder) *tauri.WebviewBuilder { return native.ProfileIdentifier(value) })
}

// ProxyURL parses and records the webview proxy for use at Build.
func (b *WebviewBuilder) ProxyURL(raw string) *WebviewBuilder {
	u, err := url.Parse(raw)
	if err != nil {
		b.err = err
		return b
	}
	return b.edit(func(w *tauri.WebviewBuilder) *tauri.WebviewBuilder { return w.ProxyURL(u) })
}

// OnNavigation decides whether this webview may navigate to the parsed URL.
func (b *WebviewBuilder) OnNavigation(fn func(NavigationURL) bool) *WebviewBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewBuilder) *tauri.WebviewBuilder {
		return w.OnNavigation(desktopadapter.NavigationPolicy(fn))
	})
}

// OnPageLoad runs after application and plugin callbacks on this webview.
func (b *WebviewBuilder) OnPageLoad(fn WebviewPageLoadHandler) *WebviewBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewBuilder) *tauri.WebviewBuilder {
		return w.OnPageLoad(func(v *tauri.Webview, p tauri.PageLoadPayload) {
			defer desktopadapter.GuardViewCallback("on_child_page_load_panic")
			fn(commandWebview{v}, desktopadapter.NativePageEvent(v.WindowLabel(), p))
		})
	})
}

// OnDocumentTitleChanged receives the title of this webview's document.
func (b *WebviewBuilder) OnDocumentTitleChanged(fn func(Webview, string)) *WebviewBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewBuilder) *tauri.WebviewBuilder {
		return w.OnDocumentTitleChanged(func(v *tauri.Webview, title string) {
			defer desktopadapter.GuardViewCallback("on_child_document_title_panic")
			fn(commandWebview{v}, title)
		})
	})
}
