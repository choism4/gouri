// A dylib that writes down, with times, how a key travels through AppKit, the
// text input system and WebKit. It calls the original of every method it wraps.
//
//   clang -fobjc-arc -dynamiclib -framework AppKit -framework WebKit -framework Carbon -o trace.dylib trace.m
//   DYLD_INSERT_LIBRARIES=trace.dylib REPEAT_TRACE=<file> <app>
//
// With REPEAT_STACKS=1 it also writes who called, which takes milliseconds.
#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>
#import <WebKit/WebKit.h>
#import <objc/message.h>
#import <objc/runtime.h>
#import <pthread.h>

static FILE *out;

static void say(NSString *format, ...) NS_FORMAT_FUNCTION(1, 2);
static void say(NSString *format, ...) {
  if (!out) return;
  va_list args;
  va_start(args, format);
  NSString *text = [[NSString alloc] initWithFormat:format arguments:args];
  va_end(args);
  struct timespec t;
  clock_gettime(CLOCK_REALTIME, &t);
  fprintf(out, "%lld.%03ld %s %s\n", (long long)t.tv_sec * 1000 + t.tv_nsec / 1000000, t.tv_nsec / 1000 % 1000,
          pthread_main_np() ? "main " : "other", text.UTF8String);
  fflush(out);
}

static NSString *stack(void) {
  static int wanted = -1;
  if (wanted < 0) wanted = getenv("REPEAT_STACKS") != NULL;
  if (!wanted) return @"";
  NSMutableArray *names = [NSMutableArray array];
  NSArray *all = NSThread.callStackSymbols;
  for (NSUInteger i = 3; i < all.count && i < 16; i++) {
    NSArray *w = [[all[i] componentsSeparatedByCharactersInSet:NSCharacterSet.whitespaceCharacterSet]
        filteredArrayUsingPredicate:[NSPredicate predicateWithFormat:@"length > 0"]];
    if (w.count > 3) [names addObject:[[w subarrayWithRange:NSMakeRange(3, MIN(w.count - 3, (NSUInteger)2))] componentsJoinedByString:@" "]];
  }
  return [names componentsJoinedByString:@" < "];
}

static NSString *sourceID(TISInputSourceRef s) {
  if (!s) return @"none";
  NSString *name = (__bridge NSString *)TISGetInputSourceProperty(s, kTISPropertyInputSourceID);
  NSString *copy = [name copy] ?: @"?";
  CFRelease(s);
  return [copy componentsSeparatedByString:@"."].lastObject;
}
static NSString *sources(void) {
  return [NSString stringWithFormat:@"source=%@ layout=%@", sourceID(TISCopyCurrentKeyboardInputSource()),
                                    sourceID(TISCopyCurrentKeyboardLayoutInputSource())];
}
static NSString *key(NSEvent *e) {
  if (e.type != NSEventTypeKeyDown && e.type != NSEventTypeKeyUp) return [NSString stringWithFormat:@"type=%lu", (unsigned long)e.type];
  return [NSString stringWithFormat:@"%@ code=%d chars=%@ event=%p", e.type == NSEventTypeKeyDown ? @"DOWN" : @"up", e.keyCode, e.characters, e];
}

static IMP wrap(Class c, SEL sel, id block) {
  Method m = class_getInstanceMethod(c, sel);
  if (!m) { say(@"no method %@ %@", c, NSStringFromSelector(sel)); return NULL; }
  IMP old = method_getImplementation(m);
  IMP now = imp_implementationWithBlock(block);
  if (!class_addMethod(c, sel, now, method_getTypeEncoding(m))) method_setImplementation(class_getInstanceMethod(c, sel), now);
  return old;
}

#define VOID1(cls, name, text) do { \
    SEL sel = NSSelectorFromString(name); __block IMP old = NULL; \
    old = wrap(cls, sel, ^(id self, id a) { say text; ((void (*)(id, SEL, id))old)(self, sel, a); }); } while (0)
#define VOID0(cls, name, text) do { \
    SEL sel = NSSelectorFromString(name); __block IMP old = NULL; \
    old = wrap(cls, sel, ^(id self) { say text; ((void (*)(id, SEL))old)(self, sel); }); } while (0)

// What happens to a window that closes, to its webview and to the requests of its page.
static CFAbsoluteTime closed;
static void installClosing(Class window, Class web) {
  {
    SEL sel = @selector(close); __block IMP old = NULL;
    old = wrap(window, sel, ^(NSWindow *self) {
      closed = CFAbsoluteTimeGetCurrent();
      say(@"window close %p %@", self, [self class]);
      ((void (*)(id, SEL))old)(self, sel);
      say(@"window close done %p", self);
    });
    SEL dead = NSSelectorFromString(@"dealloc"); __block IMP oldDead = NULL;
    oldDead = wrap(web, dead, ^(__unsafe_unretained id self) {
      say(@"web dealloc %p", self);
      ((void (*)(__unsafe_unretained id, SEL))oldDead)(self, dead);
    });
    __block IMP oldWindowDead = NULL;
    oldWindowDead = wrap(window, dead, ^(__unsafe_unretained id self) {
      say(@"window dealloc %p", self);
      ((void (*)(__unsafe_unretained id, SEL))oldWindowDead)(self, dead);
    });
  }
  VOID0(web, @"removeFromSuperview", (@"web removeFromSuperview %p < %@", self, stack()));
  VOID0(web, @"viewDidMoveToWindow", (@"web viewDidMoveToWindow %p window=%p", self, [(NSView *)self window]));
  {
    SEL sel = @selector(setURLSchemeHandler:forURLScheme:); __block IMP old = NULL;
    static NSMutableSet *known;
    known = [NSMutableSet set];
    old = wrap(WKWebViewConfiguration.class, sel, ^(id self, id handler, NSString *scheme) {
      Class c = object_getClass(handler);
      if (![known containsObject:c]) {
        [known addObject:c];
        SEL startTask = @selector(webView:startURLSchemeTask:); __block IMP oldStart = NULL;
        oldStart = wrap(c, startTask, ^(id h, id view, id<WKURLSchemeTask> task) {
          say(@"web %p request %@", view, task.request.URL.path);
          ((void (*)(id, SEL, id, id))oldStart)(h, startTask, view, task);
        });
      }
      ((void (*)(id, SEL, id, id))old)(self, sel, handler, scheme);
    });
  }
  // REPEAT_SLOW_CLOSE=<ms> keeps the main thread busy that long in every turn of the run loop for a
  // while after a window has closed.
  const char *slow = getenv("REPEAT_SLOW_CLOSE");
  useconds_t busy = slow ? (useconds_t)atoi(slow) * 1000 : 0;
  CFRunLoopObserverRef o = CFRunLoopObserverCreateWithHandler(NULL, kCFRunLoopAllActivities, true, 0, ^(CFRunLoopObserverRef _, CFRunLoopActivity a) {
    if (busy && a == kCFRunLoopBeforeSources && CFAbsoluteTimeGetCurrent() - closed < 0.3) usleep(busy);
    if (CFAbsoluteTimeGetCurrent() - closed < 0.5) say(@"runloop %s", a == kCFRunLoopEntry ? "entry" : a == kCFRunLoopBeforeTimers ? "timers" : a == kCFRunLoopBeforeSources ? "sources" : a == kCFRunLoopBeforeWaiting ? "WAITS" : a == kCFRunLoopAfterWaiting ? "woke" : "exit");
  });
  CFRunLoopAddObserver(CFRunLoopGetMain(), o, kCFRunLoopCommonModes);
}

static void install(void) {
  Class application = NSApplication.class, window = NSWindow.class, context = NSTextInputContext.class, web = WKWebView.class;
  {
    SEL sel = @selector(sendEvent:); __block IMP old = NULL;
    old = wrap(application, sel, ^(id self, NSEvent *e) {
      BOOL isKey = e.type == NSEventTypeKeyDown || e.type == NSEventTypeKeyUp || e.type == NSEventTypeFlagsChanged;
      if (isKey) say(@"app sendEvent %@ late=%.0fms %@", key(e), (NSProcessInfo.processInfo.systemUptime - e.timestamp) * 1000, sources());
      else if (e.type != NSEventTypeMouseMoved) say(@"app sendEvent type=%lu subtype=%d", (unsigned long)e.type, e.type >= NSEventTypeAppKitDefined && e.type <= NSEventTypeApplicationDefined ? e.subtype : -1);
      ((void (*)(id, SEL, id))old)(self, sel, e);
      if (isKey) say(@"app sendEvent done %p", e);
    });
  }
  VOID0(window, @"becomeKeyWindow", (@"window becomeKey %@ < %@", [self class], stack()));
  VOID0(window, @"resignKeyWindow", (@"window resignKey %@ < %@", [self class], stack()));
  {
    SEL sel = @selector(makeFirstResponder:); __block IMP old = NULL;
    old = wrap(window, sel, ^BOOL(NSWindow *self, id r) {
      say(@"window makeFirstResponder %@ was %@ < %@", [r class], [self.firstResponder class], stack());
      return ((BOOL (*)(id, SEL, id))old)(self, sel, r);
    });
  }
  VOID0(context, @"activate", (@"context activate %p client=%@ < %@", self, [[self client] class], stack()));
  VOID0(context, @"deactivate", (@"context deactivate %p client=%@ < %@", self, [[self client] class], stack()));
  VOID0(context, @"discardMarkedText", (@"context discardMarkedText %p < %@", self, stack()));
  {
    SEL sel = NSSelectorFromString(@"handleEventByInputMethod:completionHandler:"); __block IMP old = NULL;
    old = wrap(context, sel, ^(id self, NSEvent *e, void (^done)(BOOL)) {
      say(@"context %p handleEventByInputMethod %@", self, key(e));
      void (^mine)(BOOL) = [^(BOOL handled) {
        say(@"context %p handled=%d %@ %@ < %@", self, handled, key(e), sources(), handled ? @"" : stack());
        done(handled);
      } copy];
      ((void (*)(id, SEL, id, id))old)(self, sel, e, mine);
      say(@"context %p handleEventByInputMethod returned %p", self, e);
    });
  }
  VOID1(web, @"keyDown:", (@"web keyDown %@", key(a)));
  VOID1(web, @"keyUp:", (@"web keyUp %@", key(a)));
  {
    SEL sel = @selector(performKeyEquivalent:); __block IMP old = NULL;
    old = wrap(web, sel, ^BOOL(id self, NSEvent *e) {
      say(@"web performKeyEquivalent %@", key(e));
      return ((BOOL (*)(id, SEL, id))old)(self, sel, e);
    });
    SEL menu = @selector(performKeyEquivalent:); __block IMP oldMenu = NULL;
    oldMenu = wrap(NSMenu.class, menu, ^BOOL(id self, NSEvent *e) {
      say(@"menu performKeyEquivalent %@", key(e));
      return ((BOOL (*)(id, SEL, id))oldMenu)(self, menu, e);
    });
  }
  {
    SEL sel = @selector(insertText:replacementRange:); __block IMP old = NULL;
    old = wrap(web, sel, ^(id self, id text, NSRange r) {
      say(@"web insertText %@ replace={%ld,%ld}", text, (long)(r.location == NSNotFound ? -1 : (long)r.location), (long)r.length);
      ((void (*)(id, SEL, id, NSRange))old)(self, sel, text, r);
    });
    SEL mark = @selector(setMarkedText:selectedRange:replacementRange:); __block IMP oldMark = NULL;
    oldMark = wrap(web, mark, ^(id self, id text, NSRange s, NSRange r) {
      say(@"web setMarkedText %@", text);
      ((void (*)(id, SEL, id, NSRange, NSRange))oldMark)(self, mark, text, s, r);
    });
  }
  VOID0(web, @"unmarkText", (@"web unmarkText"));
  {
    SEL sel = NSSelectorFromString(@"selectedRangeWithCompletionHandler:"); __block IMP old = NULL;
    old = wrap(web, sel, ^(id self, void (^done)(NSRange)) {
      say(@"web selectedRange?");
      void (^mine)(NSRange) = [^(NSRange r) { say(@"web selectedRange={%ld,%ld}", (long)(r.location == NSNotFound ? -1 : (long)r.location), (long)r.length); done(r); } copy];
      ((void (*)(id, SEL, id))old)(self, sel, mine);
    });
  }
  {
    SEL sel = NSSelectorFromString(@"attributedSubstringForProposedRange:completionHandler:"); __block IMP old = NULL;
    old = wrap(web, sel, ^(id self, NSRange p, void (^done)(NSAttributedString *, NSRange)) {
      say(@"web substring {%ld,%ld}?", (long)(p.location == NSNotFound ? -1 : (long)p.location), (long)p.length);
      void (^mine)(NSAttributedString *, NSRange) = [^(NSAttributedString *s, NSRange r) { say(@"web substring=%@", s.string); done(s, r); } copy];
      ((void (*)(id, SEL, NSRange, id))old)(self, sel, p, mine);
    });
  }
  for (NSString *name in @[ @"becomeFirstResponder", @"resignFirstResponder" ]) {
    SEL sel = NSSelectorFromString(name); __block IMP old = NULL;
    old = wrap(web, sel, ^BOOL(id self) {
      BOOL yes = ((BOOL (*)(id, SEL))old)(self, sel);
      say(@"web %@=%d < %@", name, yes, stack());
      return yes;
    });
  }
  installClosing(window, web);
  NSNotificationCenter *center = NSNotificationCenter.defaultCenter;
  for (NSString *name in @[ NSTextInputContextKeyboardSelectionDidChangeNotification, NSWindowWillCloseNotification,
                            NSApplicationDidBecomeActiveNotification, NSApplicationDidResignActiveNotification ])
    [center addObserverForName:name object:nil queue:nil usingBlock:^(NSNotification *n) {
      say(@"note %@ %@ %@", n.name, [n.object class], sources());
    }];
  [NSDistributedNotificationCenter.defaultCenter addObserverForName:(__bridge NSString *)kTISNotifySelectedKeyboardInputSourceChanged
                                                             object:nil queue:nil usingBlock:^(NSNotification *n) { say(@"note TIS changed %@", sources()); }];
}

__attribute__((constructor)) static void start(void) {
  const char *path = getenv("REPEAT_TRACE");
  if (!path || !(out = fopen(path, "a"))) return;
  unsetenv("DYLD_INSERT_LIBRARIES");
  install();
  say(@"loaded");
}
