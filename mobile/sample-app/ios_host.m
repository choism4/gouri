//go:build ios && cgo

// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Typed non-ARC Objective-C companion for the iOS Baseline sample app.
// Adapted from mobile/native_ios.m and mobile/loop_ios.m.
#import <UIKit/UIKit.h>
#import <objc/runtime.h>
#import <objc/message.h>
#import "ios_host.h"

extern void gouri_event(int, uintptr_t, uintptr_t, uintptr_t);
#define EVENT(k, a, b, c) gouri_event(k, (uintptr_t)(a), (uintptr_t)(b), (uintptr_t)(c))

int gouri_main_thread(void) { return [NSThread isMainThread]; }
uintptr_t gouri_shared_app(void) { return (uintptr_t)[UIApplication sharedApplication]; }
int gouri_ui_main(int argc, uintptr_t argv, uintptr_t principal, uintptr_t delegate) {
    return UIApplicationMain(argc, (char **)argv, (NSString *)principal, (NSString *)delegate);
}
uintptr_t gouri_string_alloc(void) { return (uintptr_t)[NSString alloc]; }
uintptr_t gouri_string_init(uintptr_t obj, const char *s) {
    return (uintptr_t)[(NSString *)obj initWithUTF8String:s];
}
uintptr_t gouri_string_append(uintptr_t obj, uintptr_t other) {
    return (uintptr_t)[(NSString *)obj stringByAppendingString:(NSString *)other];
}
const char *gouri_utf8(uintptr_t obj) { return [(NSString *)obj UTF8String]; }
void gouri_version(long *major, long *minor, long *patch) {
    NSOperatingSystemVersion v = [[NSProcessInfo processInfo] operatingSystemVersion];
    *major = v.majorVersion;
    *minor = v.minorVersion;
    *patch = v.patchVersion;
}
uintptr_t gouri_default_mode(void) { return (uintptr_t)kCFRunLoopDefaultMode; }
uintptr_t gouri_common_modes(void) { return (uintptr_t)kCFRunLoopCommonModes; }

static Box box(CGRect r) { return (Box){r.origin.x, r.origin.y, r.size.width, r.size.height}; }
static CGRect rect(Box b) { return CGRectMake(b.x, b.y, b.w, b.h); }
static Box insets(UIEdgeInsets i) { return (Box){i.top, i.left, i.bottom, i.right}; }

static void begin(CFRunLoopObserverRef o, CFRunLoopActivity a, void *p) {
    if (a == kCFRunLoopAfterWaiting)
        EVENT(BeginTurn, 0, 0, 0);
}
static void mainEnd(CFRunLoopObserverRef o, CFRunLoopActivity a, void *p) {
    if (a == kCFRunLoopBeforeWaiting)
        EVENT(MainEnd, 0, 0, 0);
}
static void end(CFRunLoopObserverRef o, CFRunLoopActivity a, void *p) {
    if (a == kCFRunLoopBeforeWaiting)
        EVENT(EndTurn, 0, 0, 0);
}
static void timer(CFRunLoopTimerRef t, void *p) {}
static void perform(void *p) {}
uintptr_t gouri_callback(int i) {
    switch (i) {
    case 0:
        return (uintptr_t)begin;
    case 1:
        return (uintptr_t)mainEnd;
    case 2:
        return (uintptr_t)end;
    case 3:
        return (uintptr_t)timer;
    case 4:
        return (uintptr_t)perform;
    default:
        return UIDevice.currentDevice.userInterfaceIdiom;
    }
}
void gouri_invalidate(uintptr_t observer) {
    CFRunLoopObserverInvalidate((CFRunLoopObserverRef)observer);
}

@interface SampleUIWindow : UIWindow
@end
@implementation SampleUIWindow
- (void)becomeKeyWindow {
    [self retain];
    EVENT(Key, self, 1, 0);
    [super becomeKeyWindow];
    [self release];
}
- (void)resignKeyWindow {
    [self retain];
    EVENT(Key, self, 0, 0);
    [super resignKeyWindow];
    [self release];
}
@end

@interface SampleUIViewController : UIViewController {
  @public
    BOOL statusHidden, homeHidden;
  @public
    UIInterfaceOrientationMask orientations;
  @public
    UIRectEdge edges;
}
@end
@implementation SampleUIViewController
- (BOOL)shouldAutorotate { return YES; }
- (BOOL)prefersStatusBarHidden { return statusHidden; }
- (BOOL)prefersHomeIndicatorAutoHidden { return homeHidden; }
- (UIInterfaceOrientationMask)supportedInterfaceOrientations { return orientations; }
- (UIRectEdge)preferredScreenEdgesDeferringSystemGestures { return edges; }
- (void)setPrefersStatusBarHidden:(BOOL)value {
    statusHidden = value;
    [self setNeedsStatusBarAppearanceUpdate];
}
- (void)setSupportedInterfaceOrientations:(UIInterfaceOrientationMask)value {
    orientations = value;
    [UIViewController attemptRotationToDeviceOrientation];
}
- (void)setPrefersHomeIndicatorAutoHidden:(BOOL)value {
    homeHidden = value;
    if (@available(iOS 11, *))
        [self setNeedsUpdateOfHomeIndicatorAutoHidden];
}
- (void)setPreferredScreenEdgesDeferringSystemGestures:(UIRectEdge)value {
    edges = value;
    if (@available(iOS 11, *))
        [self setNeedsUpdateOfScreenEdgesDeferringSystemGestures];
}
@end

static void property(uintptr_t controller, int key, unsigned long value) {
    SampleUIViewController *c = (SampleUIViewController *)controller;
    switch (key) {
    case 0: [c setPrefersStatusBarHidden:value]; break;
    case 1: [c setSupportedInterfaceOrientations:value]; break;
    case 2: [c setPrefersHomeIndicatorAutoHidden:value]; break;
    case 3: [c setPreferredScreenEdgesDeferringSystemGestures:value]; break;
    }
}

static Class parentView(UIView *v) {
    Class c = object_getClass(v);
    while (c && strncmp(class_getName(c), "SampleUIView_", 13) != 0)
        c = class_getSuperclass(c);
    return class_getSuperclass(c);
}
static void draw(UIView *v, SEL sel, CGRect r) {
    [v retain];
    EVENT(Draw, v.window, 0, 0);
    struct objc_super s = {v, parentView(v)};
    ((void (*)(struct objc_super *, SEL, CGRect))objc_msgSendSuper)(&s, sel, r);
    [v release];
}
static void layout(UIView *v, SEL sel) {
    [v retain];
    struct objc_super s = {v, parentView(v)};
    ((void (*)(struct objc_super *, SEL))objc_msgSendSuper)(&s, sel);
    if (v.window)
        EVENT(Layout, v.window, 0, 0);
    [v release];
}
static void scaleView(UIView *v, SEL sel, CGFloat f) {
    [v retain];
    struct objc_super s = {v, parentView(v)};
    ((void (*)(struct objc_super *, SEL, CGFloat))objc_msgSendSuper)(&s, sel, f);
    if (v.window)
        EVENT(ScaleChanged, v.window, 0, 0);
    [v release];
}
static void touches(UIView *v, SEL sel, NSSet *set, UIEvent *event) {
    EVENT(Touches, v.window, set, v);
}
static void install(Class cls, SEL sel, IMP fn) {
    Method method = class_getInstanceMethod(UIView.class, sel);
    class_addMethod(cls, sel, fn, method_getTypeEncoding(method));
}
static UIView *newView(Class root, CGRect frame) {
    if (!root)
        root = UIView.class;
    if (![root isSubclassOfClass:UIView.class])
        return nil;
    static char key;
    static unsigned long count;
    Class cls = objc_getAssociatedObject(root, &key);
    if (!cls) {
        NSString *name = [NSString stringWithFormat:@"SampleUIView_%lu", count++];
        cls = objc_allocateClassPair(root, name.UTF8String, 0);
        if (!cls)
            return nil;
        install(cls, @selector(drawRect:), (IMP)draw);
        install(cls, @selector(layoutSubviews), (IMP)layout);
        install(cls, @selector(setContentScaleFactor:), (IMP)scaleView);
        install(cls, @selector(touchesBegan:withEvent:), (IMP)touches);
        install(cls, @selector(touchesMoved:withEvent:), (IMP)touches);
        install(cls, @selector(touchesEnded:withEvent:), (IMP)touches);
        install(cls, @selector(touchesCancelled:withEvent:), (IMP)touches);
        objc_registerClassPair(cls);
        objc_setAssociatedObject(root, &key, cls, OBJC_ASSOCIATION_ASSIGN);
    }
    UIView *v = [[cls alloc] initWithFrame:frame];
    v.multipleTouchEnabled = YES;
    return v;
}
static BOOL isGPU(UIView *view) {
    Class cls = [[view class] layerClass];
    return [cls isSubclassOfClass:NSClassFromString(@"CAMetalLayer")] ||
           [cls isSubclassOfClass:NSClassFromString(@"CAEAGLLayer")];
}
TouchData gouri_touch(uintptr_t idValue, uintptr_t view) {
    UITouch *t = (UITouch *)idValue;
    CGPoint location = [t locationInView:nil];
    TouchData d = {idValue, t.phase, t.type, ((UIView *)view).traitCollection.forceTouchCapability,
                   location.x, location.y};
    if (d.capability == UIForceTouchCapabilityAvailable) {
        d.force = t.force;
        d.maximum = t.maximumPossibleForce;
        if (t.type == UITouchTypePencil)
            d.altitude = t.altitudeAngle;
    }
    return d;
}
static void activate(uintptr_t requesting, uintptr_t scene, int modern) {
    UISceneActivationRequestOptions *opts = nil;
    if (!scene) {
        opts = [[[UISceneActivationRequestOptions alloc] init] autorelease];
        opts.requestingScene = (UIScene *)requesting;
    }
    void (^failure)(NSError *) = ^(NSError *error) {
      EVENT(ActivationError, error.description, 0, 0);
    };
    if (@available(iOS 17, *)) {
        if (modern) {
            UISceneSessionActivationRequest *req = [UISceneSessionActivationRequest request];
            req.options = opts;
            [UIApplication.sharedApplication activateSceneSessionForRequest:req errorHandler:failure];
            return;
        }
    }
    [UIApplication.sharedApplication requestSceneSessionActivation:((UIScene *)scene).session
                                                      userActivity:nil
                                                           options:opts
                                                      errorHandler:failure];
}

@interface SampleSceneDelegate : NSObject <UIWindowSceneDelegate>
@end
@implementation SampleSceneDelegate
- (void)scene:(UIScene *)scene willConnectToSession:(UISceneSession *)session options:(UISceneConnectionOptions *)opts {
    EVENT(Connect, scene, opts, 0);
}
- (void)sceneDidDisconnect:(UIScene *)scene { EVENT(Disconnect, scene, 0, 0); }
- (void)sceneDidBecomeActive:(UIScene *)scene { EVENT(Active, scene, 0, 0); }
- (void)sceneWillResignActive:(UIScene *)scene { EVENT(Resign, scene, 0, 0); }
- (void)sceneWillEnterForeground:(UIScene *)scene { EVENT(Foreground, scene, 0, 0); }
- (void)sceneDidEnterBackground:(UIScene *)scene {}
- (void)scene:(UIScene *)scene openURLContexts:(NSSet<UIOpenURLContext *> *)contexts {
    NSMutableArray *urls = [NSMutableArray array];
    for (UIOpenURLContext *ctx in contexts)
        [urls addObject:ctx.URL];
    EVENT(OpenURLs, urls, NSStringFromSelector(_cmd), 0);
}
- (void)scene:(UIScene *)scene continueUserActivity:(NSUserActivity *)activity {
    if (activity.webpageURL)
        EVENT(OpenURLs, @[ activity.webpageURL ], NSStringFromSelector(_cmd), 0);
}
- (NSUserActivity *)stateRestorationActivityForScene:(UIScene *)scene { return nil; }
- (void)scene:(UIScene *)scene restoreInteractionStateWithUserActivity:(NSUserActivity *)activity {}
- (void)scene:(UIScene *)scene willContinueUserActivityWithType:(NSString *)type {}
- (void)scene:(UIScene *)scene didFailToContinueUserActivityWithType:(NSString *)type error:(NSError *)error {}
- (void)scene:(UIScene *)scene didUpdateUserActivity:(NSUserActivity *)activity {}
#if __IPHONE_OS_VERSION_MAX_ALLOWED >= 260000
- (UISceneWindowingControlStyle *)preferredWindowingControlStyleForScene:(UIWindowScene *)scene
    API_AVAILABLE(ios(26.0)) {
    return UISceneWindowingControlStyle.minimalStyle;
}
#endif
@end

@interface SampleAppDelegate : UIResponder <UIApplicationDelegate>
@end
@implementation SampleAppDelegate
- (BOOL)application:(UIApplication *)app didFinishLaunchingWithOptions:(NSDictionary *)opts {
    [NSNotificationCenter.defaultCenter addObserver:self
                                           selector:@selector(keyboard:)
                                               name:UIKeyboardWillChangeFrameNotification
                                             object:nil];
    EVENT(Launch, 0, 0, 0);
    return YES;
}
- (void)keyboard:(NSNotification *)note {
    EVENT(Keyboard, note.userInfo[UIKeyboardFrameBeginUserInfoKey],
          note.userInfo[UIKeyboardFrameEndUserInfoKey], 0);
}
- (UISceneConfiguration *)application:(UIApplication *)app
    configurationForConnectingSceneSession:(UISceneSession *)session
                                   options:(UISceneConnectionOptions *)options {
    UISceneConfiguration *cfg = [UISceneConfiguration configurationWithName:nil
                                                                sessionRole:session.role];
    cfg.delegateClass = SampleSceneDelegate.class;
    return cfg;
}
- (BOOL)application:(UIApplication *)app openURL:(NSURL *)url options:(NSDictionary *)options {
    EVENT(OpenURLs, @[ url ], NSStringFromSelector(_cmd), 0);
    return YES;
}
- (BOOL)application:(UIApplication *)app
    continueUserActivity:(NSUserActivity *)activity
      restorationHandler:(void (^)(NSArray<id<UIUserActivityRestoring>> *))handler {
    if (!activity.webpageURL)
        return NO;
    EVENT(OpenURLs, @[ activity.webpageURL ], NSStringFromSelector(_cmd), 0);
    return YES;
}
- (void)applicationWillResignActive:(UIApplication *)app { EVENT(Resign, 0, 0, 0); }
- (void)applicationWillEnterForeground:(UIApplication *)app { EVENT(Foreground, 0, 0, 0); }
- (void)applicationWillTerminate:(UIApplication *)app {
    [NSNotificationCenter.defaultCenter removeObserver:self];
    EVENT(Terminate, 0, 0, 0);
}
@end

static void registerDelegates(void) {
#if __IPHONE_OS_VERSION_MAX_ALLOWED < 260000
    EVENT(OldSDK, 0, 0, 0);
#endif
    [SampleSceneDelegate class];
    [SampleAppDelegate class];
}
Box gouri_keyboard(uintptr_t value) { return box([(NSValue *)value CGRectValue]); }
uintptr_t gouri_list(int kind, uintptr_t value) {
    switch (kind) {
    case 0: return (uintptr_t)(value ? ((UIWindowScene *)value).windows : UIApplication.sharedApplication.windows);
    case 1: return (uintptr_t)UIApplication.sharedApplication.connectedScenes.allObjects;
    case 2: return (uintptr_t)UIScreen.screens;
    case 3: return (uintptr_t)((UIScreen *)value).availableModes;
    case 4: return (uintptr_t)[[(NSSet *)value objectEnumerator] allObjects];
    default: return value;
    }
}
uintptr_t gouri_at(uintptr_t a, long i) { return (uintptr_t)[(NSArray *)a objectAtIndex:i]; }
long gouri_count(uintptr_t a) { return [(NSArray *)a count]; }
const char *gouri_url(uintptr_t a) { return ((NSURL *)a).absoluteString.UTF8String; }
void gouri_Retain(uintptr_t a) { [((id)a) retain]; }
void gouri_Release(uintptr_t a) { [((id)a) release]; }
long gouri_RetainCount(uintptr_t a) { return [((id)a) retainCount]; }
int gouri_IsWindowScene(uintptr_t a) { return [((id)a) isKindOfClass:UIWindowScene.class]; }
const char *gouri_SceneID(uintptr_t a) { return [[[(UIScene *)a session] persistentIdentifier] UTF8String]; }
uintptr_t gouri_Scene(uintptr_t a) { return (uintptr_t)((UIWindow *)a).windowScene; }
int gouri_Active(uintptr_t a) { return [(UIScene *)a activationState] == UISceneActivationStateForegroundActive; }
int gouri_MultipleScenes(void) { return UIApplication.sharedApplication.supportsMultipleScenes; }
int gouri_SceneManifest(void) { return [NSBundle.mainBundle.infoDictionary objectForKey:@"UIApplicationSceneManifest"] != nil; }
void gouri_DestroySession(uintptr_t a) {
    [UIApplication.sharedApplication requestSceneSessionDestruction:((UIScene *)a).session options:nil errorHandler:nil];
}
void gouri_SetScene(uintptr_t a, uintptr_t b) { ((UIWindow *)a).windowScene = (UIWindowScene *)b; }
uintptr_t gouri_NewView(uintptr_t a, Box b) { return (uintptr_t)newView((Class)a, rect(b)); }
int gouri_GPU(uintptr_t a) { return isGPU(((UIView *)a)); }
uintptr_t gouri_NewController(void) { return (uintptr_t)[[SampleUIViewController alloc] init]; }
uintptr_t gouri_NewWindow(Box a) { return (uintptr_t)[[SampleUIWindow alloc] initWithFrame:rect(a)]; }
void gouri_SetView(uintptr_t a, uintptr_t b) { [(UIViewController *)a setView:(UIView *)b]; }
void gouri_SetRoot(uintptr_t a, uintptr_t b) { ((UIWindow *)a).rootViewController = (UIViewController *)b; }
void gouri_SetScreen(uintptr_t a, uintptr_t b) { ((UIWindow *)a).screen = (UIScreen *)b; }
uintptr_t gouri_Screen(uintptr_t a) { return (uintptr_t)((UIWindow *)a).screen; }
void gouri_MakeKey(uintptr_t a) { [((UIWindow *)a) makeKeyAndVisible]; }
void gouri_SetHidden(uintptr_t a, int b) { ((UIWindow *)a).hidden = b; }
int gouri_Hidden(uintptr_t a) { return ((UIWindow *)a).hidden; }
void gouri_Display(uintptr_t a) { [((UIView *)a) setNeedsDisplay]; }
void gouri_SetScale(uintptr_t a, double b) { ((UIView *)a).contentScaleFactor = b; }
double gouri_Scale(uintptr_t a) { return ((UIView *)a).contentScaleFactor; }
double gouri_ScreenScale(uintptr_t a) { return ((UIScreen *)a).scale; }
Box gouri_Bounds(uintptr_t a) { return box([((id)a) bounds]); }
Box gouri_Frame(uintptr_t a) { return box(((UIView *)a).frame); }
void gouri_SetFrame(uintptr_t a, Box b) { ((UIView *)a).frame = rect(b); }
void gouri_SetBounds(uintptr_t a, Box b) { ((UIWindow *)a).bounds = rect(b); }
Box gouri_Convert(uintptr_t a, uintptr_t b, Box c, int d) {
    return box(d ? [((UIView *)a) convertRect:rect(c) fromCoordinateSpace:((UIScreen *)b).coordinateSpace]
                 : [((UIView *)a) convertRect:rect(c) toCoordinateSpace:((UIScreen *)b).coordinateSpace]);
}
Box gouri_Insets(uintptr_t a) { return insets(((UIWindow *)a).safeAreaInsets); }
Box gouri_StatusFrame(void) { return box(UIApplication.sharedApplication.statusBarFrame); }
void gouri_SetBadge(int32_t a) { UIApplication.sharedApplication.applicationIconBadgeNumber = a; }
uintptr_t gouri_MainScreen(void) { return (uintptr_t)UIScreen.mainScreen; }
uintptr_t gouri_Mirrored(uintptr_t a) { return (uintptr_t)((UIScreen *)a).mirroredScreen; }
Box gouri_NativeBounds(uintptr_t a) { return box(((UIScreen *)a).nativeBounds); }
double gouri_NativeScale(uintptr_t a) { return ((UIScreen *)a).nativeScale; }
uintptr_t gouri_Preferred(uintptr_t a) { return (uintptr_t)((UIScreen *)a).preferredMode; }
Box gouri_ModeSize(uintptr_t a) { return box((CGRect){CGPointZero, ((UIScreenMode *)a).size}); }
long gouri_FPS(uintptr_t a) { return ((UIScreen *)a).maximumFramesPerSecond; }
void gouri_SetMode(uintptr_t a, uintptr_t b) { ((UIScreen *)a).currentMode = (UIScreenMode *)b; }
void gouri_DisableOverscan(uintptr_t a) { ((UIScreen *)a).overscanCompensation = UIScreenOverscanCompensationNone; }
void gouri_Activate(uintptr_t a, uintptr_t b, int c) { activate(a, b, c); }
void gouri_SetProperty(uintptr_t a, int b, unsigned long c) { property(a, b, c); }
void gouri_RegisterDelegates(void) { registerDelegates(); }
