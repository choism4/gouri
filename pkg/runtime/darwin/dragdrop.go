//go:build darwin && !ios

package darwin

import (
	"fmt"
	"net/url"
	"sync"

	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsPasteboardTypeFileURL               = "public.file-url"
	nsFilenamesPboardType                 = "NSFilenamesPboardType"
	nsPasteboardURLReadingFileURLsOnlyKey = "NSPasteboardURLReadingFileURLsOnlyKey"

	nsDragOperationNone = uintptr(0)
	nsDragOperationCopy = uintptr(1)
)

// DragDropPosition represents a 2D cursor position during a native OS file drag operation.
type DragDropPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// DragDropPayload is the standardized event payload emitted for tauri://drag-enter
// and tauri://drag-drop events.
type DragDropPayload struct {
	Paths    []string         `json:"paths"`
	Position DragDropPosition `json:"position"`
}

// DragOverPayload is the standardized event payload emitted for tauri://drag-over events.
type DragOverPayload struct {
	Position DragDropPosition `json:"position"`
}

var (
	dragWebViewOnce sync.Once
	dragWebViewCls  pureobjc.Class
	dragWebViewErr  error

	dragViewMu      sync.RWMutex
	dragViewWindows = make(map[pureobjc.ID]*Window)
	dragViewActive  = make(map[pureobjc.ID]bool)
)

func ensureDragWebViewClass() (pureobjc.Class, error) {
	dragWebViewOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			dragWebViewErr = err
			return
		}
		superCls := pureobjc.GetClass("WKWebView")
		if superCls == 0 {
			dragWebViewErr = fmt.Errorf("WKWebView class not available")
			return
		}
		var protocols []*pureobjc.Protocol
		if proto := pureobjc.GetProtocol("NSDraggingDestination"); proto != nil {
			protocols = append(protocols, proto)
		}
		cls, err := pureobjc.RegisterClass(
			"GouriWKWebView",
			superCls,
			protocols,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("draggingEntered:"),
					Fn: func(self pureobjc.ID, cmd pureobjc.SEL, sender pureobjc.ID) uintptr {
						var op uintptr
						objc.AutoreleasePool(func() {
							win := lookupDragTarget(self)
							paths := extractDraggedFilePaths(sender)
							if win == nil || len(paths) == 0 {
								setDragActive(self, false)
								if superInstancesRespondTo(superCls, cmd) {
									op = objc.SendSuperUintptrWithID(self, superCls, cmd, sender)
								}
								return
							}
							setDragActive(self, true)
							pos := extractDragPosition(self, sender)
							win.emitEvent("tauri://drag-enter", DragDropPayload{
								Paths:    paths,
								Position: pos,
							})
							op = nsDragOperationCopy
						})
						return op
					},
				},
				{
					Cmd: objc.Sel("draggingUpdated:"),
					Fn: func(self pureobjc.ID, cmd pureobjc.SEL, sender pureobjc.ID) uintptr {
						var op uintptr
						objc.AutoreleasePool(func() {
							win := lookupDragTarget(self)
							active := isDragActive(self)
							if win == nil || (!active && len(extractDraggedFilePaths(sender)) == 0) {
								if superInstancesRespondTo(superCls, cmd) {
									op = objc.SendSuperUintptrWithID(self, superCls, cmd, sender)
								}
								return
							}
							setDragActive(self, true)
							pos := extractDragPosition(self, sender)
							win.emitEvent("tauri://drag-over", DragOverPayload{
								Position: pos,
							})
							op = nsDragOperationCopy
						})
						return op
					},
				},
				{
					Cmd: objc.Sel("performDragOperation:"),
					Fn: func(self pureobjc.ID, cmd pureobjc.SEL, sender pureobjc.ID) bool {
						var ok bool
						objc.AutoreleasePool(func() {
							win := lookupDragTarget(self)
							setDragActive(self, false)
							paths := extractDraggedFilePaths(sender)
							if win == nil || len(paths) == 0 {
								if superInstancesRespondTo(superCls, cmd) {
									ok = objc.SendSuperBoolWithID(self, superCls, cmd, sender)
								}
								return
							}
							pos := extractDragPosition(self, sender)
							win.emitEvent("tauri://drag-drop", DragDropPayload{
								Paths:    paths,
								Position: pos,
							})
							ok = true
						})
						return ok
					},
				},
				{
					Cmd: objc.Sel("acceptsFirstMouse:"),
					Fn: func(self pureobjc.ID, cmd pureobjc.SEL, event pureobjc.ID) bool {
						if win := lookupDragWindow(self); win != nil && win.acceptFirstMouse {
							return true
						}
						if superInstancesRespondTo(superCls, cmd) {
							return objc.SendSuperBoolWithID(self, superCls, cmd, event)
						}
						return false
					},
				},
				{
					// Theme changes (system appearance or Window.SetTheme) reach every
					// view; report them as tauri://theme-changed like tao's
					// effectiveAppearance observer. Super is the static WKWebView class.
					Cmd: objc.Sel("viewDidChangeEffectiveAppearance"),
					Fn: func(self pureobjc.ID, cmd pureobjc.SEL) {
						objc.SendSuperVoid(self, superCls, cmd)
						objc.AutoreleasePool(func() {
							if win := lookupDragWindow(self); win != nil {
								win.noteEffectiveAppearanceOnMain(self)
							}
						})
					},
				},
				{
					Cmd: objc.Sel("draggingExited:"),
					Fn: func(self pureobjc.ID, cmd pureobjc.SEL, sender pureobjc.ID) {
						objc.AutoreleasePool(func() {
							win := lookupDragTarget(self)
							wasActive := takeDragActive(self)
							if win == nil || !wasActive {
								if superInstancesRespondTo(superCls, cmd) {
									_ = objc.SendSuperUintptrWithID(self, superCls, cmd, sender)
								}
								return
							}
							win.emitEvent("tauri://drag-leave", nil)
						})
					},
				},
			},
		)
		if err != nil {
			dragWebViewErr = fmt.Errorf("register GouriWKWebView: %w", err)
			return
		}
		dragWebViewCls = cls
	})
	return dragWebViewCls, dragWebViewErr
}

func superInstancesRespondTo(superCls pureobjc.Class, sel pureobjc.SEL) bool {
	if superCls == 0 {
		return false
	}
	return pureobjc.Send[bool](pureobjc.ID(superCls), objc.Sel("instancesRespondToSelector:"), sel)
}

func registerDragView(viewID pureobjc.ID, w *Window) {
	if viewID == 0 || w == nil {
		return
	}
	dragViewMu.Lock()
	dragViewWindows[viewID] = w
	dragViewMu.Unlock()
	if !w.dragDropEnabled {
		// WKWebView registers the types it needs for HTML5 drag-and-drop itself.
		return
	}

	types := objc.NSArray(
		objc.NSString(nsPasteboardTypeFileURL),
		objc.NSString(nsFilenamesPboardType),
	)
	viewID.Send(objc.Sel("registerForDraggedTypes:"), types)
}

func unregisterDragView(viewID pureobjc.ID) {
	if viewID == 0 {
		return
	}
	dragViewMu.Lock()
	delete(dragViewWindows, viewID)
	delete(dragViewActive, viewID)
	dragViewMu.Unlock()
}

// lookupDragTarget returns the window that handles native file drags on
// viewID, or nil when the view has none or the window disabled drag-and-drop
// (dragDropEnabled: false). nil makes every drag method fall through to
// WKWebView, as wry does without a drag-drop handler.
func lookupDragTarget(viewID pureobjc.ID) *Window {
	if w := lookupDragWindow(viewID); w != nil && w.dragDropEnabled {
		return w
	}
	return nil
}

func lookupDragWindow(viewID pureobjc.ID) *Window {
	dragViewMu.RLock()
	w := dragViewWindows[viewID]
	dragViewMu.RUnlock()
	return w
}

func setDragActive(viewID pureobjc.ID, active bool) {
	dragViewMu.Lock()
	if active {
		dragViewActive[viewID] = true
	} else {
		delete(dragViewActive, viewID)
	}
	dragViewMu.Unlock()
}

func isDragActive(viewID pureobjc.ID) bool {
	dragViewMu.RLock()
	active := dragViewActive[viewID]
	dragViewMu.RUnlock()
	return active
}

func takeDragActive(viewID pureobjc.ID) bool {
	dragViewMu.Lock()
	active := dragViewActive[viewID]
	delete(dragViewActive, viewID)
	dragViewMu.Unlock()
	return active
}

func extractDraggedFilePaths(sender pureobjc.ID) []string {
	if sender == 0 {
		return nil
	}
	pb := sender.Send(objc.Sel("draggingPasteboard"))
	if pb == 0 {
		return nil
	}
	return extractPasteboardFilePaths(pb)
}

func extractPasteboardFilePaths(pb pureobjc.ID) []string {
	if pb == 0 {
		return nil
	}

	var paths []string
	nsURLCls := objc.Class("NSURL")
	if nsURLCls != 0 && objc.RespondsToSelector(pb, objc.Sel("readObjectsForClasses:options:")) {
		classes := objc.NSArray(pureobjc.ID(nsURLCls))
		opts := pureobjc.ID(objc.Class("NSMutableDictionary")).Send(objc.Sel("dictionaryWithCapacity:"), uintptr(1))
		if nsNumCls := objc.Class("NSNumber"); nsNumCls != 0 {
			yesNum := pureobjc.ID(nsNumCls).Send(objc.Sel("numberWithBool:"), true)
			if yesNum != 0 {
				opts.Send(objc.Sel("setObject:forKey:"), yesNum, objc.NSString(nsPasteboardURLReadingFileURLsOnlyKey))
			}
		}
		objs := pb.Send(objc.Sel("readObjectsForClasses:options:"), classes, opts)
		if objs != 0 {
			count := objc.SendUintptr(objs, objc.Sel("count"))
			objAtSel := objc.Sel("objectAtIndex:")
			isFileURLSel := objc.Sel("isFileURL")
			pathSel := objc.Sel("path")
			for i := uintptr(0); i < count; i++ {
				item := objs.Send(objAtSel, i)
				if item == 0 || !objc.IsKindOfClass(item, nsURLCls) {
					continue
				}
				if objc.SendBool(item, isFileURLSel) {
					if p := objc.GoString(item.Send(pathSel)); p != "" {
						paths = append(paths, p)
					}
				}
			}
		}
	}
	if len(paths) > 0 {
		return paths
	}

	if objc.RespondsToSelector(pb, objc.Sel("propertyListForType:")) {
		plist := pb.Send(objc.Sel("propertyListForType:"), objc.NSString(nsFilenamesPboardType))
		if plist != 0 && objc.IsKindOfClass(plist, objc.Class("NSArray")) {
			for _, p := range objc.GoStringArray(plist) {
				if p != "" {
					paths = append(paths, p)
				}
			}
		}
	}
	if len(paths) > 0 {
		return paths
	}

	if objc.RespondsToSelector(pb, objc.Sel("stringForType:")) {
		rawURL := objc.GoString(pb.Send(objc.Sel("stringForType:"), objc.NSString(nsPasteboardTypeFileURL)))
		if rawURL != "" {
			if parsed, err := url.Parse(rawURL); err == nil && parsed.Scheme == "file" && parsed.Path != "" {
				paths = append(paths, parsed.Path)
			}
		}
	}
	return paths
}

func extractDragPosition(viewID, sender pureobjc.ID) DragDropPosition {
	if sender == 0 || viewID == 0 {
		return DragDropPosition{}
	}
	loc := objc.SendPoint(sender, objc.Sel("draggingLocation"))
	pt := objc.SendPointWithPointAndID(viewID, objc.Sel("convertPoint:fromView:"), loc, pureobjc.ID(0))
	if !objc.SendBool(viewID, objc.Sel("isFlipped")) {
		bounds := objc.SendRect(viewID, objc.Sel("bounds"))
		pt.Y = bounds.Size.Height - pt.Y
	}
	return DragDropPosition{X: pt.X, Y: pt.Y}
}
