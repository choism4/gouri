// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/ios/scene.rs.
package ios

// The typed native delegate supplies the session role, minimal windowing
// control style and empty restoration callbacks. There is no background event.
import (
	"errors"
	"log/slog"
	"net/url"
	"strconv"
	"strings"

	t "github.com/choism4/gouri/internal/port/tao"
)

func (l *EventLoop) ConnectScene(scene, options ID) {
	l.main()
	s := &l.state
	if l.closed || s.phase == terminated {
		return
	}
	first := !s.firstScene
	if first {
		s.firstScene = true
		l.ready()
	}
	if !l.ui.IsWindowScene(scene) {
		return
	}
	if len(s.awaiting) > 0 {
		w := s.awaiting[0]
		s.awaiting = s.awaiting[1:]
		if w.live() {
			l.ui.SetScene(w.id, scene)
		}
		l.ui.Release(w.id)
	} else if !first {
		e := t.NewSceneRequested(scene, options,
			func(id ID) { l.main(); l.ui.Retain(id) },
			func(id ID) { l.main(); l.ui.Release(id) })
		l.dispatch(false, eventWrapper{event: e, release: e.Close})
	}
	q := s.unassigned
	s.unassigned = nil
	for _, w := range q {
		if w.live() && l.ui.Scene(w.id) == 0 {
			l.ui.SetScene(w.id, scene)
		}
		l.ui.Release(w.id)
	}
}

func (l *EventLoop) attach(w *Window, requester *string) {
	ui := l.ui
	var first, requested ID
	for _, scene := range ui.Scenes() {
		if requester != nil && ui.SceneID(scene) == *requester {
			requested = scene
		}
		if !ui.IsWindowScene(scene) {
			continue
		}
		if len(ui.Windows(scene)) == 0 {
			ui.SetScene(w.id, scene)
			return
		}
		if first == 0 {
			first = scene
		}
	}
	if ui.MultipleScenes() {
		ui.Retain(w.id)
		l.state.awaiting = append(l.state.awaiting, w)
		ui.Activate(requested, 0, l.atLeast(17, 0))
	} else if first != 0 {
		ui.SetScene(w.id, first)
	} else {
		ui.Retain(w.id)
		l.state.unassigned = append(l.state.unassigned, w)
	}
}

func (l *EventLoop) sceneEvents(scene ID, event t.WindowEvent) {
	l.main()
	if l.closed || l.state.phase == terminated || !l.ui.IsWindowScene(scene) {
		return
	}
	// The NSArray owns its members. Only the numeric window IDs reach the handler.
	var batch []eventWrapper
	for _, id := range l.ui.Windows(scene) {
		batch = append(batch, windowEvent(id, event))
	}
	if len(batch) == 0 {
		slog.Debug("tao: scene has no windows; no window events were emitted")
	}
	for _, e := range batch {
		l.dispatch(false, e)
	}
}

func (l *EventLoop) DisconnectScene(id ID) {
	l.main()
	if l.state.phase == terminated {
		slog.Debug("tao: ignoring `sceneDidDisconnect` after application termination")
		return
	}
	l.sceneEvents(id, t.WindowEventDestroyed{})
}
func (l *EventLoop) SceneActive(id ID) { l.sceneEvents(id, t.WindowEventFocused{Focused: true}) }
func (l *EventLoop) Resign(id ID) {
	l.main()
	if id == 0 {
		if !l.state.firstScene {
			l.legacy(t.WindowEventSuspended{})
		}
		return
	}
	l.sceneEvents(id, t.WindowEventFocused{})
	l.sceneEvents(id, t.WindowEventSuspended{})
}

func (l *EventLoop) Foreground(id ID) {
	l.main()
	if id == 0 {
		if !l.state.firstScene {
			l.legacy(t.WindowEventResumed{})
		}
		return
	}
	l.sceneEvents(id, t.WindowEventResumed{})
}

func (l *EventLoop) legacy(event t.WindowEvent) {
	var batch []eventWrapper
	for _, id := range l.ui.Windows(0) {
		if l.windows[id] != nil {
			batch = append(batch, windowEvent(id, event))
		}
	}
	l.dispatch(false, batch...)
}

func (l *EventLoop) OpenURLs(raw []string) bool {
	l.main()
	var urls []*url.URL
	for _, s := range raw {
		u, err := parseLink(s)
		if err != nil {
			slog.Error("tao: failed to parse URL " + s + " from scene:openURLContexts: " + err.Error())
			continue
		}
		urls = append(urls, u)
	}
	if len(urls) == 0 {
		return false
	}
	l.emit(t.EventOpened{URLs: urls})
	return true
}

// Preserve the original spelling of native absolute links even if net/url
// rejects the percent escapes accepted by the url crate in opaque hosts.
func parseLink(s string) (*url.URL, error) {
	scheme, rest, ok := strings.Cut(s, ":")
	if !ok {
		return nil, errors.New("relative URL without a base")
	}
	if _, err := url.Parse(scheme + ":x"); err != nil || scheme == "" {
		return nil, errors.New("invalid scheme")
	}
	if strings.HasPrefix(rest, "//") {
		authority := rest[2:]
		if n := strings.IndexAny(authority, "/?#"); n >= 0 {
			authority = authority[:n]
		}
		authority = authority[strings.LastIndexByte(authority, '@')+1:]
		if n := strings.LastIndexByte(authority, ':'); n > strings.LastIndexByte(authority, ']') && n+1 < len(authority) {
			if _, err := strconv.ParseUint(authority[n+1:], 10, 16); err != nil {
				return nil, errors.New("invalid port number")
			}
		}
	}
	if u, err := url.Parse(s); err == nil && u.IsAbs() && u.String() == s {
		return u, nil
	}
	return &url.URL{Scheme: scheme, Opaque: rest}, nil
}
