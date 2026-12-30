// The macOS half of the parity ruler: a dylib the driver inserts into both the
// Tauri and the Gouri app (DYLD_INSERT_LIBRARIES), so both are read by the same
// code through AppKit rather than through their own window APIs.
//
// It only observes. It never creates NSApp (NSApp is read through the global,
// which stays nil until the app makes its own NSApplication subclass), never
// changes a window and never swizzles.
//
//   PARITY_PROBE_SOCKET  unix socket; every "snapshot" line gets one JSON line
//   PARITY_PROBE_LOG     file that receives one JSON line per AppKit notification
//
// This is test tooling, not part of any Go build: scripts/parity.sh compiles it
// with clang on the CI runner.
#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>
#import <objc/runtime.h>
#import <sys/socket.h>
#import <sys/un.h>
#import <mach/mach_time.h>

static FILE *gLog;
static uint64_t gSeq;

static double nowMs(void) {
  static mach_timebase_info_data_t tb;
  if (tb.denom == 0) mach_timebase_info(&tb);
  return (double)mach_absolute_time() * tb.numer / tb.denom / 1e6;
}

static NSData *json(id value) {
  NSData *d = [NSJSONSerialization dataWithJSONObject:value options:NSJSONWritingSortedKeys error:nil];
  return d ?: [@"{\"error\":\"unserialisable\"}" dataUsingEncoding:NSUTF8StringEncoding];
}

// AppKit rects have a bottom-left origin on the primary screen; traces use top-left.
static NSArray *flip(NSRect r) {
  CGFloat h = NSScreen.screens.count ? NSScreen.screens[0].frame.size.height : 0;
  return @[ @(r.origin.x), @(h - r.origin.y - r.size.height), @(r.size.width), @(r.size.height) ];
}
static NSArray *rect(NSRect r) {
  return @[ @(r.origin.x), @(r.origin.y), @(r.size.width), @(r.size.height) ];
}
static NSArray *size(NSSize s) {
  // CGFLOAT_MAX is not a JSON number every reader accepts.
  return @[ s.width > 1e6 ? @"max" : (id)@(s.width), s.height > 1e6 ? @"max" : (id)@(s.height) ];
}

// The first class in the chain that a system framework provides. Classes an app
// registers at run time have no image; classes it links are in its executable.
static Class systemClass(Class c) {
  for (; c; c = class_getSuperclass(c)) {
    const char *image = class_getImageName(c);
    if (image && (strncmp(image, "/System/", 8) == 0 || strncmp(image, "/usr/lib/", 9) == 0)) {
      NSString *name = NSStringFromClass(c);
      if (![name hasPrefix:@"NSKVONotifying_"]) return c;
    }
  }
  return Nil;
}
static NSString *systemName(id o) {
  Class c = o ? systemClass(object_getClass(o)) : Nil;
  return c ? NSStringFromClass(c) : @"";
}
static NSString *className(id o) { return o ? NSStringFromClass([o class]) : @""; }

// An image as an 8x8 grid of 4-bit RGBA, enough to tell icons and cursors apart.
static NSString *fingerprint(NSImage *image) {
  if (!image) return @"none";
  NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL pixelsWide:32 pixelsHigh:32
    bitsPerSample:8 samplesPerPixel:4 hasAlpha:YES isPlanar:NO colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:128 bitsPerPixel:32];
  [NSGraphicsContext saveGraphicsState];
  NSGraphicsContext.currentContext = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
  [image drawInRect:NSMakeRect(0, 0, 32, 32) fromRect:NSZeroRect operation:NSCompositingOperationCopy fraction:1];
  [NSGraphicsContext restoreGraphicsState];
  unsigned char *p = rep.bitmapData;
  NSMutableString *out = [NSMutableString string];
  for (int gy = 0; gy < 8; gy++) for (int gx = 0; gx < 8; gx++) for (int c = 0; c < 4; c++) {
    int sum = 0;
    for (int y = 0; y < 4; y++) for (int x = 0; x < 4; x++) sum += p[(gy * 4 + y) * 128 + (gx * 4 + x) * 4 + c];
    [out appendFormat:@"%x", (sum / 16) >> 4];
  }
  return out;
}

static NSArray *menuItems(NSMenu *menu, int depth) {
  NSMutableArray *out = [NSMutableArray array];
  for (NSMenuItem *item in menu.itemArray) {
    if (item.isSeparatorItem) { [out addObject:@{ @"separator": @YES }]; continue; }
    NSMutableDictionary *d = [@{
      @"title": item.title ?: @"", @"key": item.keyEquivalent ?: @"",
      @"mods": @(item.keyEquivalentModifierMask & NSEventModifierFlagDeviceIndependentFlagsMask),
      @"enabled": @(item.isEnabled), @"hidden": @(item.isHidden), @"state": @(item.state),
      @"hasImage": @(item.image != nil),
    } mutableCopy];
    SEL action = item.action;
    // An app-defined action selector names the implementation, not behaviour.
    BOOL system = action && ([NSApp respondsToSelector:action] || [NSWindow instancesRespondToSelector:action] ||
      [NSText instancesRespondToSelector:action] || [WKWebView instancesRespondToSelector:action] ||
      action == @selector(undo:) || action == @selector(redo:) || action == @selector(submenuAction:));
    d[@"action"] = !action ? @"" : system ? NSStringFromSelector(action) : @"custom";
    if (item.submenu && depth < 4) d[@"items"] = menuItems(item.submenu, depth + 1);
    [out addObject:d];
  }
  return out;
}

static void findWebViews(NSView *v, NSMutableArray *out) {
  if ([v isKindOfClass:[WKWebView class]]) { [out addObject:v]; return; }
  for (NSView *s in v.subviews) findWebViews(s, out);
}

static id kvc(id o, NSString *key) {
  @try { id v = [o valueForKey:key]; return v ?: NSNull.null; } @catch (NSException *e) { return @"unavailable"; }
}

static NSDictionary *webview(WKWebView *w) {
  WKWebViewConfiguration *c = w.configuration;
  NSMutableDictionary *d = [NSMutableDictionary dictionary];
  d[@"systemClass"] = systemName(w);
  d[@"class"] = className(w);
  d[@"frameInWindow"] = rect([w convertRect:w.bounds toView:nil]);
  d[@"autoresizing"] = @(w.autoresizingMask);
  d[@"hidden"] = @(w.isHiddenOrHasHiddenAncestor);
  d[@"firstResponder"] = @(w.window.firstResponder == w);
  d[@"allowsMagnification"] = @(w.allowsMagnification);
  d[@"allowsBackForwardGestures"] = @(w.allowsBackForwardNavigationGestures);
  d[@"allowsLinkPreview"] = @(w.allowsLinkPreview);
  d[@"customUserAgent"] = w.customUserAgent ?: @"";
  d[@"drawsBackground"] = kvc(w, @"drawsBackground");
  if (@available(macOS 13.3, *)) d[@"inspectable"] = @(w.isInspectable);
  if (@available(macOS 12.3, *)) d[@"elementFullscreenEnabled"] = @(c.preferences.isElementFullscreenEnabled);
  if (@available(macOS 13.0, *)) d[@"fullscreenState"] = @(w.fullscreenState);
  d[@"jsCanOpenWindows"] = @(c.preferences.javaScriptCanOpenWindowsAutomatically);
  d[@"tabFocusesLinks"] = @(c.preferences.tabFocusesLinks);
  d[@"suppressesIncrementalRendering"] = @(c.suppressesIncrementalRendering);
  d[@"airplay"] = @(c.allowsAirPlayForMediaPlayback);
  d[@"mediaNeedsUserAction"] = @(c.mediaTypesRequiringUserActionForPlayback);
  d[@"persistentStore"] = @(c.websiteDataStore.isPersistent);
  d[@"applicationNameForUserAgent"] = c.applicationNameForUserAgent ?: @"";
  d[@"developerExtras"] = kvc(c.preferences, @"developerExtrasEnabled");
  d[@"limitsNavigationsToAppBoundDomains"] = @(c.limitsNavigationsToAppBoundDomains);
  d[@"hasUIDelegate"] = @(w.UIDelegate != nil);
  d[@"hasNavigationDelegate"] = @(w.navigationDelegate != nil);
  NSMutableArray *types = [[w.registeredDraggedTypes sortedArrayUsingSelector:@selector(compare:)] mutableCopy];
  d[@"draggedTypes"] = types;
  return d;
}

// The views the parity app puts with the webview itself, by the start of their class name.
static void findNativeViews(NSView *v, NSMutableArray *out) {
  if ([className(v) hasPrefix:@"ParityNativeView"]) { [out addObject:v]; return; }
  for (NSView *s in v.subviews) findNativeViews(s, out);
}

static NSDictionary *nativeView(NSView *v, WKWebView *web) {
  NSWindow *w = v.window;
  NSRect at = [v convertRect:v.bounds toView:nil];
  NSView *top = w.contentView;
  NSPoint middle = NSMakePoint(NSMidX(at), NSMidY(at));
  // hitTest: wants the coordinates of the superview.
  NSView *hit = [top hitTest:[top.superview convertPoint:middle fromView:nil]];
  NSArray *siblings = v.superview.subviews;
  BOOL together = web && web.superview == v.superview;
  return @{
    @"name": v.identifier ?: @"", @"class": className(v), @"screen": flip([w convertRectToScreen:at]),
    @"frameInWindow": rect(at), @"autoresizing": @(v.autoresizingMask), @"hidden": @(v.isHiddenOrHasHiddenAncestor),
    @"order": !together ? @"elsewhere" : [siblings indexOfObject:v] > [siblings indexOfObject:web] ? @"above" : @"below",
    @"hit": hit == v ? @"view" : web && [hit isDescendantOf:web] ? @"webview" : @"other",
    @"layer": className(v.layer), @"layerScale": @(v.layer.contentsScale),
    @"firstResponder": @(w.firstResponder == v),
  };
}

static NSDictionary *button(NSWindow *w, NSWindowButton which) {
  NSButton *b = [w standardWindowButton:which];
  if (!b) return @{ @"present": @NO };
  return @{ @"present": @YES, @"enabled": @(b.isEnabled), @"hidden": @(b.isHiddenOrHasHiddenAncestor),
            @"frame": rect([b convertRect:b.bounds toView:nil]),
            @"screen": flip([w convertRectToScreen:[b convertRect:b.bounds toView:nil]]) };
}

static NSDictionary *window(NSWindow *w) {
  NSMutableDictionary *d = [NSMutableDictionary dictionary];
  d[@"class"] = className(w);
  d[@"systemClass"] = systemName(w);
  d[@"title"] = w.title ?: @"";
  d[@"number"] = @(w.windowNumber);
  d[@"owner"] = @{
    @"pid": @(getpid()), @"delegate": className(w.delegate),
    @"controller": className(w.windowController), @"contentView": className(w.contentView),
  };
  d[@"styleMask"] = @(w.styleMask);
  d[@"collectionBehavior"] = @(w.collectionBehavior);
  d[@"level"] = @(w.level);
  d[@"visible"] = @(w.isVisible);
  d[@"miniaturized"] = @(w.isMiniaturized);
  d[@"zoomed"] = @(w.isZoomed);
  d[@"key"] = @(w.isKeyWindow);
  d[@"main"] = @(w.isMainWindow);
  d[@"canBecomeKey"] = @(w.canBecomeKeyWindow);
  d[@"canBecomeMain"] = @(w.canBecomeMainWindow);
  d[@"opaque"] = @(w.isOpaque);
  d[@"alpha"] = @(w.alphaValue);
  d[@"hasShadow"] = @(w.hasShadow);
  d[@"background"] = [w.backgroundColor colorUsingColorSpace:NSColorSpace.sRGBColorSpace].description ?: @"";
  d[@"titleVisibility"] = @(w.titleVisibility);
  d[@"titlebarTransparent"] = @(w.titlebarAppearsTransparent);
  d[@"movable"] = @(w.isMovable);
  d[@"movableByBackground"] = @(w.isMovableByWindowBackground);
  d[@"acceptsMouseMoved"] = @(w.acceptsMouseMovedEvents);
  d[@"ignoresMouse"] = @(w.ignoresMouseEvents);
  d[@"hidesOnDeactivate"] = @(w.hidesOnDeactivate);
  d[@"tabbingMode"] = @(w.tabbingMode);
  d[@"sharingType"] = @(w.sharingType);
  d[@"animationBehavior"] = @(w.animationBehavior);
  d[@"restorable"] = @(w.isRestorable);
  d[@"documentEdited"] = @(w.isDocumentEdited);
  d[@"toolbar"] = @(w.toolbar != nil);
  d[@"releasedWhenClosed"] = @(w.isReleasedWhenClosed);
  d[@"appearance"] = w.effectiveAppearance.name ?: @"";
  d[@"frame"] = flip(w.frame);
  d[@"content"] = flip([w contentRectForFrameRect:w.frame]);
  d[@"contentLayout"] = rect(w.contentLayoutRect);
  d[@"minSize"] = size(w.minSize);
  d[@"maxSize"] = size(w.maxSize);
  d[@"contentMinSize"] = size(w.contentMinSize);
  d[@"contentMaxSize"] = size(w.contentMaxSize);
  d[@"resizeIncrements"] = size(w.contentResizeIncrements);
  d[@"scale"] = @(w.backingScaleFactor);
  d[@"onActiveSpace"] = @(w.isOnActiveSpace);
  d[@"childWindows"] = @(w.childWindows.count);
  d[@"hasSheet"] = @(w.attachedSheet != nil);
  d[@"buttons"] = @{ @"close": button(w, NSWindowCloseButton), @"minimize": button(w, NSWindowMiniaturizeButton),
                     @"zoom": button(w, NSWindowZoomButton) };
  d[@"firstResponder"] = systemName(w.firstResponder);
  d[@"contentViewSystemClass"] = systemName(w.contentView);
  d[@"contentViewClass"] = className(w.contentView);
  NSMutableArray *views = [NSMutableArray array], *found = [NSMutableArray array];
  if (w.contentView) findWebViews(w.contentView, found);
  for (WKWebView *v in found) [views addObject:webview(v)];
  d[@"webviews"] = views;
  NSMutableArray *own = [NSMutableArray array], *described = [NSMutableArray array];
  if (w.contentView) findNativeViews(w.contentView, own);
  for (NSView *v in own) [described addObject:nativeView(v, found.firstObject)];
  if (own.count) d[@"nativeViews"] = described;
  return d;
}

static NSDictionary *snapshot(void) {
  static NSPanel *extra;
  NSString *marker = [NSString stringWithFormat:@"%s.panel", getenv("PARITY_PROBE_SOCKET")];
  if (!extra && [NSFileManager.defaultManager fileExistsAtPath:marker]) {
    extra = [[NSPanel alloc] initWithContentRect:NSMakeRect(1100, 200, 140, 80)
      styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    extra.title = @"Control";
    extra.level = NSFloatingWindowLevel;
    [extra orderFrontRegardless];
  }
  NSApplication *app = NSApp;
  if (!app) return @{ @"error": @"no NSApplication yet" };
  NSMutableDictionary *out = [NSMutableDictionary dictionary];
  out[@"app"] = @{
    @"class": className(app), @"systemClass": systemName(app),
    @"active": @(app.isActive), @"hidden": @(app.isHidden), @"running": @(app.isRunning),
    @"activationPolicy": @(app.activationPolicy), @"presentationOptions": @(app.presentationOptions),
    @"icon": fingerprint(app.applicationIconImage), @"dockBadge": app.dockTile.badgeLabel ?: @"",
    @"menu": app.mainMenu ? menuItems(app.mainMenu, 0) : @[],
    @"windowsMenu": app.windowsMenu.title ?: @"", @"servicesMenu": app.servicesMenu.title ?: @"",
    @"helpMenu": app.helpMenu.title ?: @"", @"appearance": app.effectiveAppearance.name ?: @"",
    @"automaticTabbing": @(NSWindow.allowsAutomaticWindowTabbing),
    @"pressAndHold": [NSUserDefaults.standardUserDefaults objectForKey:@"ApplePressAndHoldEnabled"] ?: @"unset",
  };
  NSMutableArray *windows = [NSMutableArray array];
  for (NSWindow *w in app.windows) [windows addObject:window(w)];
  out[@"windows"] = windows;
  // Front-to-back order of this process's on-screen windows, as the window server has it.
  NSMutableArray *order = [NSMutableArray array];
  NSArray *list = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly, kCGNullWindowID));
  for (NSDictionary *info in list) {
    if ([info[(id)kCGWindowOwnerPID] intValue] != getpid()) continue;
    [order addObject:@{ @"number": info[(id)kCGWindowNumber], @"layer": info[(id)kCGWindowLayer] }];
  }
  out[@"order"] = order;
  NSCursor *cursor = NSCursor.currentSystemCursor;
  out[@"cursor"] = @{ @"image": fingerprint(cursor.image), @"hotspot": @[ @(cursor.hotSpot.x), @(cursor.hotSpot.y) ] };
  NSMutableArray *screens = [NSMutableArray array];
  for (NSScreen *s in NSScreen.screens) {
    [screens addObject:@{ @"frame": flip(s.frame), @"visible": flip(s.visibleFrame), @"scale": @(s.backingScaleFactor) }];
  }
  out[@"screens"] = screens;
  return out;
}

static void logNote(NSNotification *n) {
  if (!gLog) return;
  NSMutableDictionary *d = [@{ @"seq": @(++gSeq), @"t": @(nowMs()), @"event": n.name } mutableCopy];
  if ([n.object isKindOfClass:[NSWindow class]]) {
    NSWindow *w = n.object;
    d[@"window"] = w.title ?: @"";
    d[@"systemClass"] = systemName(w);
    d[@"frame"] = flip(w.frame);
  } else if ([n.object isKindOfClass:[NSMenu class]]) {
    d[@"menu"] = [(NSMenu *)n.object title] ?: @"";
  }
  NSData *line = json(d);
  fwrite(line.bytes, 1, line.length, gLog);
  fputc('\n', gLog);
  fflush(gLog);
}

static void serve(int fd) {
  for (;;) {
    int client = accept(fd, NULL, NULL);
    if (client < 0) return;
    char buf[64];
    while (read(client, buf, sizeof buf) > 0) {
      __block NSData *reply = nil;
      dispatch_semaphore_t done = dispatch_semaphore_create(0);
      dispatch_async(dispatch_get_main_queue(), ^{
        // AppKit empties the pool of the main thread with the next event only. Until then the list of
        // windows would keep a window that closes right after this.
        @autoreleasepool {
          @try { reply = json(snapshot()); }
          @catch (NSException *e) { reply = json(@{ @"error": e.description ?: @"exception" }); }
        }
        dispatch_semaphore_signal(done);
      });
      if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC)) != 0)
        reply = json(@{ @"error": @"main thread did not answer in 5s" });
      NSMutableData *line = [reply mutableCopy];
      [line appendBytes:"\n" length:1];
      const char *p = line.bytes;
      for (size_t left = line.length; left > 0;) {
        ssize_t n = write(client, p, left);
        if (n <= 0) break;
        p += n;
        left -= n;
      }
    }
    close(client);
  }
}

__attribute__((constructor)) static void start(void) {
  const char *path = getenv("PARITY_PROBE_SOCKET"), *log = getenv("PARITY_PROBE_LOG");
  if (!path || !log) return;
  unsetenv("DYLD_INSERT_LIBRARIES");  // child processes are not under test
  gLog = fopen(log, "a");
  NSArray *names = @[
    NSWindowDidBecomeKeyNotification, NSWindowDidResignKeyNotification, NSWindowDidBecomeMainNotification,
    NSWindowDidResignMainNotification, NSWindowDidMoveNotification, NSWindowDidResizeNotification,
    NSWindowWillStartLiveResizeNotification, NSWindowDidEndLiveResizeNotification, NSWindowWillMiniaturizeNotification,
    NSWindowDidMiniaturizeNotification, NSWindowDidDeminiaturizeNotification, NSWindowWillEnterFullScreenNotification,
    NSWindowDidEnterFullScreenNotification, NSWindowWillExitFullScreenNotification, NSWindowDidExitFullScreenNotification,
    NSWindowWillCloseNotification, NSWindowDidChangeBackingPropertiesNotification,
    NSApplicationDidFinishLaunchingNotification, NSApplicationDidBecomeActiveNotification,
    NSApplicationDidResignActiveNotification, NSApplicationDidHideNotification, NSApplicationDidUnhideNotification,
    NSApplicationWillTerminateNotification, NSMenuDidBeginTrackingNotification, NSMenuDidEndTrackingNotification,
  ];
  for (NSString *name in names) {
    [NSNotificationCenter.defaultCenter addObserverForName:name object:nil queue:nil
      usingBlock:^(NSNotification *n) { logNote(n); }];
  }
  int fd = socket(AF_UNIX, SOCK_STREAM, 0);
  struct sockaddr_un addr = { .sun_family = AF_UNIX };
  strlcpy(addr.sun_path, path, sizeof addr.sun_path);
  unlink(path);
  if (fd < 0 || bind(fd, (struct sockaddr *)&addr, sizeof addr) != 0 || listen(fd, 1) != 0) {
    fprintf(stderr, "parity probe: cannot listen on %s: %s\n", path, strerror(errno));
    return;
  }
  dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), ^{ serve(fd); });
}
