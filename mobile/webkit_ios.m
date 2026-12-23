// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Typed non-ARC mobile WebKit bridge.

#import <WebKit/WebKit.h>
#import "webkit_ios.h"
#import <objc/message.h>
extern uintptr_t wkEvent(int, uintptr_t, uintptr_t, uintptr_t);
extern void wkResult(uintptr_t, uintptr_t);
extern void wkDispose(uintptr_t);
#define EV(n, a, b, c) wkEvent(n, (uintptr_t)(a), (uintptr_t)(b), (uintptr_t)(c))

// The last native block copy owns the integer handle even if WebKit cancels it.
@interface GouriCompletion : NSObject {
  @public
    uintptr_t token;
}
@end
@implementation GouriCompletion
- (void)dealloc {
    wkDispose(token);
    [super dealloc];
}
@end
static GouriCompletion *completion(uintptr_t token) {
    GouriCompletion *owner = [[[GouriCompletion alloc] init] autorelease];
    owner->token = token;
    return owner;
}
void wkQueue(uintptr_t token) {
    @autoreleasepool {
        GouriCompletion *owner = completion(token);
        dispatch_async(dispatch_get_main_queue(), ^{
          @autoreleasepool {
              wkResult(owner->token, 0);
          }
        });
    }
}
#define CLEANUP                                                                                        \
    -(void)dealloc {                                                                                   \
        EV(0, self, 0, 0);                                                                             \
        [super dealloc];                                                                               \
    }
@interface GouriWebView : WKWebView
@end
@implementation GouriWebView
CLEANUP
- (UIView *)inputAccessoryView {
    [self retain];
    uintptr_t result = EV(1, self, 0, 0);
    UIView *view = result == UINTPTR_MAX ? [[[super inputAccessoryView] retain] autorelease]
                                         : [(UIView *)result autorelease];
    [self release];
    return view;
}
- (BOOL)performKeyEquivalent:(UIEvent *)event {
    if (EV(2, self, 0, 0) || ![WKWebView instancesRespondToSelector:_cmd])
        return NO;
    struct objc_super s = {self, WKWebView.class};
    return ((BOOL(*)(struct objc_super *, SEL, id))objc_msgSendSuper)(&s, _cmd, event);
}
@end
@interface GouriWebParent : UIView
@end
@implementation GouriWebParent
CLEANUP
@end
static long handlers;
long wkLiveHandlers(void) { return handlers; }
@interface GouriScript : NSObject <WKScriptMessageHandler>
@end
@implementation GouriScript
- (instancetype)init {
    self = [super init];
    if (self)
        handlers++;
    return self;
}
- (void)dealloc {
    handlers--;
    EV(0, self, 0, 0);
    [super dealloc];
}
- (void)userContentController:(WKUserContentController *)controller
      didReceiveScriptMessage:(WKScriptMessage *)message {
    EV(3, self, message, 0);
}
@end
@interface GouriTitle : NSObject
@end
@implementation GouriTitle
- (instancetype)init {
    self = [super init];
    if (self)
        handlers++;
    return self;
}
- (void)dealloc {
    handlers--;
    EV(0, self, 0, 0);
    [super dealloc];
}
- (void)observeValueForKeyPath:(NSString *)key
                      ofObject:(id)obj
                        change:(NSDictionary *)change
                       context:(void *)ctx {
    EV(4, self, obj, key);
}
@end
@interface GouriScheme : NSObject <WKURLSchemeHandler>
@end
@implementation GouriScheme
CLEANUP
- (void)webView:(WKWebView *)view startURLSchemeTask:(id<WKURLSchemeTask>)task {
    EV(5, self, view, task);
}
- (void)webView:(WKWebView *)view stopURLSchemeTask:(id<WKURLSchemeTask>)task {
    EV(6, self, task, 0);
}
@end

uintptr_t wkString(const void *p, long n) {
    return (uintptr_t)[[[NSString alloc] initWithBytes:p length:n
                                              encoding:NSUTF8StringEncoding] autorelease];
}
uintptr_t wkUTF8(uintptr_t s) {
    return (uintptr_t)[(NSString *)s dataUsingEncoding:NSUTF8StringEncoding];
}
void *wkBytes(uintptr_t d) { return (void *)[(NSData *)d bytes]; }
long wkLength(uintptr_t d) { return [(NSData *)d length]; }
uintptr_t wkPool(void) { return (uintptr_t)[NSAutoreleasePool new]; }
void wkDrain(uintptr_t pool) { [(NSAutoreleasePool *)pool drain]; }
Box wkFrame(uintptr_t idView) {
    CGRect f = [(UIView *)idView frame];
    return (Box){f.origin.x, f.origin.y, f.size.width, f.size.height};
}
uintptr_t wkInit(uintptr_t view, Box b, uintptr_t config) {
    return (uintptr_t)[(GouriWebView *)view initWithFrame:CGRectMake(b.x, b.y, b.w, b.h)
                                            configuration:(WKWebViewConfiguration *)config];
}
uintptr_t wkDefaultColor(void) { return (uintptr_t)[UIColor.systemBackgroundColor retain]; }
uintptr_t wkColor(double r, double g, double b, double a) {
    return (uintptr_t)[[UIColor colorWithRed:r green:g blue:b alpha:a] retain];
}

uintptr_t wkRetain(uintptr_t a) { return (uintptr_t)([(id)a retain]); }
void wkRelease(uintptr_t a) { [(id)a release]; }
void wkRunLoopAcceptInput(double a) {
    [NSRunLoop.mainRunLoop acceptInputForMode:NSDefaultRunLoopMode
                                   beforeDate:[NSDate dateWithTimeIntervalSinceNow:a]];
}
uintptr_t wkAllocWryWebView(void) { return (uintptr_t)([GouriWebView alloc]); }
uintptr_t wkAllocWryWebViewParent(void) { return (uintptr_t)([GouriWebParent alloc]); }
uintptr_t wkAllocWryWebViewDelegate(void) { return (uintptr_t)([GouriScript alloc]); }
uintptr_t wkAllocDocumentTitleChangedObserver(void) { return (uintptr_t)([GouriTitle alloc]); }
uintptr_t wkAllocURLSchemeHandler(void) { return (uintptr_t)([GouriScheme alloc]); }
uintptr_t wkInitObject(uintptr_t a) { return (uintptr_t)([(id)a init]); }
uintptr_t wkNewConfiguration(void) { return (uintptr_t)([WKWebViewConfiguration new]); }
uintptr_t wkConfigurationWebsiteDataStore(uintptr_t a) {
    return (uintptr_t)([[(WKWebViewConfiguration *)a websiteDataStore] retain]);
}
uintptr_t wkConfigurationUserContentController(uintptr_t a) {
    return (uintptr_t)([[(WKWebViewConfiguration *)a userContentController] retain]);
}
uintptr_t wkConfigurationPreferences(uintptr_t a) {
    return (uintptr_t)([[(WKWebViewConfiguration *)a preferences] retain]);
}
uintptr_t wkScrollView(uintptr_t a) { return (uintptr_t)([[(WKWebView *)a scrollView] retain]); }
uintptr_t wkWebViewConfiguration(uintptr_t a) {
    return (uintptr_t)([[(WKWebView *)a configuration] retain]);
}
uintptr_t wkWebViewURL(uintptr_t a) { return (uintptr_t)([[(WKWebView *)a URL] retain]); }
uintptr_t wkViewWindow(uintptr_t a) { return (uintptr_t)([[(UIView *)a window] retain]); }
uintptr_t wkViewSuperview(uintptr_t a) { return (uintptr_t)([[(UIView *)a superview] retain]); }
uintptr_t wkRequestURL(uintptr_t a) { return (uintptr_t)([[(NSURLRequest *)a URL] retain]); }
uintptr_t wkRequestHTTPBodyStream(uintptr_t a) {
    return (uintptr_t)([[(NSURLRequest *)a HTTPBodyStream] retain]);
}
uintptr_t wkTaskRequest(uintptr_t a) { return (uintptr_t)([[(id<WKURLSchemeTask>)a request] retain]); }
void wkConfigurationSetWebsiteDataStore(uintptr_t a, uintptr_t b) {
    [(WKWebViewConfiguration *)a setWebsiteDataStore:(WKWebsiteDataStore *)b];
}
int wkHandlesURLScheme(uintptr_t a) { return (int)([WKWebView handlesURLScheme:(NSString *)a]); }
uintptr_t wkConfigurationURLSchemeHandler(uintptr_t a, uintptr_t b) {
    return (uintptr_t)(
        [[(WKWebViewConfiguration *)a urlSchemeHandlerForURLScheme:(NSString *)b] retain]);
}
void wkConfigurationSetURLSchemeHandler(uintptr_t a, uintptr_t b, uintptr_t c) {
    [(WKWebViewConfiguration *)a setURLSchemeHandler:(id)b forURLScheme:(NSString *)c];
}
void wkConfigurationDisallowContentJavaScript(uintptr_t a) {
    ((WKWebViewConfiguration *)a).defaultWebpagePreferences.allowsContentJavaScript = NO;
}
void wkConfigurationSetMediaTypesRequiringUserActionForPlayback(uintptr_t a, unsigned long b) {
    ((WKWebViewConfiguration *)a).mediaTypesRequiringUserActionForPlayback = b;
}
void wkPreferencesSetElementFullscreenEnabled(uintptr_t a, int b) {
    if (@available(iOS 15.4, *))
        ((WKPreferences *)a).elementFullscreenEnabled = b;
}
void wkSetLimitsNavigationsToAppBoundDomains(uintptr_t a) {
    ((WKWebViewConfiguration *)a).limitsNavigationsToAppBoundDomains = YES;
}
// Some private keys are absent on particular WebKit builds. An exception
// must not unwind through the Go constructor.
static int setNumber(uintptr_t object, uintptr_t key, NSNumber *value) {
    @try {
        [(id)object setValue:value forKey:(NSString *)key];
        return 1;
    } @catch (NSException *error) {
        return 0;
    }
}
int wkSetBoolForKey(uintptr_t a, uintptr_t b, int c) { return setNumber(a, b, @((BOOL)c)); }
int wkSetIntForKey(uintptr_t a, uintptr_t b, int32_t c) { return setNumber(a, b, @(c)); }
uintptr_t wkDefaultDataStore(void) { return (uintptr_t)([WKWebsiteDataStore.defaultDataStore retain]); }
uintptr_t wkNonPersistentDataStore(void) {
    return (uintptr_t)([WKWebsiteDataStore.nonPersistentDataStore retain]);
}
void wkDataStoreRemoveAllData(uintptr_t a) {
    [(WKWebsiteDataStore *)a removeDataOfTypes:WKWebsiteDataStore.allWebsiteDataTypes
                                 modifiedSince:[NSDate dateWithTimeIntervalSince1970:0]
                             completionHandler:^{
                             }];
}
int wkDataStoreManagesIdentifiers(void) {
    return (int)([WKWebsiteDataStore respondsToSelector:@selector(fetchAllDataStoreIdentifiers:)]);
}
void wkControllerAddUserScriptAtDocumentStart(uintptr_t a, uintptr_t b, int c) {
    [(WKUserContentController *)a
        addUserScript:[[[WKUserScript alloc] initWithSource:(NSString *)b
                                              injectionTime:WKUserScriptInjectionTimeAtDocumentStart
                                           forMainFrameOnly:c] autorelease]];
}
void wkControllerAddScriptMessageHandler(uintptr_t a, uintptr_t b, uintptr_t c) {
    [(WKUserContentController *)a addScriptMessageHandler:(id)b name:(NSString *)c];
}
void wkControllerRemoveScriptMessageHandler(uintptr_t a, uintptr_t b) {
    [(WKUserContentController *)a removeScriptMessageHandlerForName:(NSString *)b];
}
void wkWebViewSetHidden(uintptr_t a, int b) { ((WKWebView *)a).hidden = b; }
int wkWebViewRespondsToSetInspectable(uintptr_t a) {
    return (int)([(id)a respondsToSelector:@selector(setInspectable:)]);
}
void wkWebViewSetInspectable(uintptr_t a, int b) {
    if (@available(iOS 16.4, *))
        ((WKWebView *)a).inspectable = b;
}
void wkWebViewSetNavigationDelegate(uintptr_t a, uintptr_t b) {
    ((WKWebView *)a).navigationDelegate = (id)b;
}
void wkWebViewSetUIDelegate(uintptr_t a, uintptr_t b) { ((WKWebView *)a).UIDelegate = (id)b; }
void wkWebViewSetAllowsLinkPreview(uintptr_t a, int b) { ((WKWebView *)a).allowsLinkPreview = b; }
void wkWebViewSetCustomUserAgent(uintptr_t a, uintptr_t b) {
    ((WKWebView *)a).customUserAgent = (NSString *)b;
}
void wkWebViewSetPageZoom(uintptr_t a, double b) { ((WKWebView *)a).pageZoom = b; }
void wkWebViewLoadRequest(uintptr_t a, uintptr_t b) { [(WKWebView *)a loadRequest:(NSURLRequest *)b]; }
void wkWebViewLoadHTMLString(uintptr_t a, uintptr_t b) {
    [(WKWebView *)a loadHTMLString:(NSString *)b baseURL:nil];
}
void wkWebViewReload(uintptr_t a) { [(WKWebView *)a reload]; }
void wkWebViewGoForward(uintptr_t a) { [(WKWebView *)a goForward]; }
void wkWebViewGoBack(uintptr_t a) { [(WKWebView *)a goBack]; }
int wkWebViewCanGoBack(uintptr_t a) { return (int)([(WKWebView *)a canGoBack]); }
int wkWebViewCanGoForward(uintptr_t a) { return (int)([(WKWebView *)a canGoForward]); }
uintptr_t wkWebViewTitle(uintptr_t a) { return (uintptr_t)([(WKWebView *)a title]); }
void wkWebViewObserveTitle(uintptr_t a, uintptr_t b) {
    [(WKWebView *)a addObserver:(id)b
                     forKeyPath:@"title"
                        options:NSKeyValueObservingOptionNew
                        context:NULL];
}
void wkWebViewRemoveTitleObserver(uintptr_t a, uintptr_t b) {
    [(WKWebView *)a removeObserver:(id)b forKeyPath:@"title"];
}
void wkViewAddSubview(uintptr_t a, uintptr_t b) { [(UIView *)a addSubview:(UIView *)b]; }
void wkViewRemoveFromSuperview(uintptr_t a) { [(UIView *)a removeFromSuperview]; }
void wkViewSetAutoresizingMask(uintptr_t a, unsigned long b) { ((UIView *)a).autoresizingMask = b; }
void wkSetViewBackground(uintptr_t a, uintptr_t b) { ((UIView *)a).backgroundColor = (UIColor *)b; }
void wkSetOpaque(uintptr_t a, int b) { ((UIView *)a).opaque = b; }
void wkSetBounces(uintptr_t a, int b) { ((UIScrollView *)a).bounces = b; }
void wkBecomeFirstResponder(uintptr_t a) { [(UIWindow *)a becomeFirstResponder]; }
uintptr_t wkURLWithString(uintptr_t a) {
    return (uintptr_t)([[NSURL URLWithString:(NSString *)a] retain]);
}
uintptr_t wkURLAbsoluteString(uintptr_t a) { return (uintptr_t)([(NSURL *)a absoluteString]); }
uintptr_t wkRequestWithURL(uintptr_t a) {
    return (uintptr_t)([[NSMutableURLRequest requestWithURL:(NSURL *)a] retain]);
}
void wkRequestAddHeader(uintptr_t a, uintptr_t b, uintptr_t c) {
    [(NSMutableURLRequest *)a addValue:(NSString *)c forHTTPHeaderField:(NSString *)b];
}
uintptr_t wkRequestHTTPMethod(uintptr_t a) { return (uintptr_t)([(NSURLRequest *)a HTTPMethod]); }
void wkStreamOpen(uintptr_t a) { [(NSInputStream *)a open]; }
void wkStreamClose(uintptr_t a) { [(NSInputStream *)a close]; }
int wkStreamHasBytesAvailable(uintptr_t a) { return (int)([(NSInputStream *)a hasBytesAvailable]); }
uintptr_t wkMessageBody(uintptr_t a) {
    return (uintptr_t)(
        [[(WKScriptMessage *)a body] isKindOfClass:NSString.class] ? [(WKScriptMessage *)a body] : nil);
}
uintptr_t wkMessageFrameURL(uintptr_t a) {
    return (uintptr_t)(((WKScriptMessage *)a).frameInfo.request.URL.absoluteString);
}

static NSUUID *identifier(const void *bytes) {
    return [[[NSUUID alloc] initWithUUIDBytes:bytes] autorelease];
}
uintptr_t wkStore(const void *bytes) {
    if (@available(iOS 17, *))
        return (uintptr_t)[[WKWebsiteDataStore dataStoreForIdentifier:identifier(bytes)] retain];
    return 0;
}
void wkStores(uintptr_t token) {
    GouriCompletion *owner = completion(token);
    if (@available(iOS 17, *))
        [WKWebsiteDataStore fetchAllDataStoreIdentifiers:^(NSArray<NSUUID *> *ids) {
          wkResult(owner->token, (uintptr_t)ids);
        }];
    else
        wkResult(token, 0);
}
void wkUUID(uintptr_t uuid, void *out) { [(NSUUID *)uuid getUUIDBytes:out]; }
void wkDeleteStore(const void *bytes, uintptr_t token) {
    GouriCompletion *owner = completion(token);
    if (@available(iOS 17, *))
        [WKWebsiteDataStore removeDataStoreForIdentifier:identifier(bytes)
                                       completionHandler:^(NSError *error) {
                                         wkResult(owner->token, error != nil);
                                       }];
    else
        wkResult(token, 1);
}
void wkCookies(uintptr_t store, uintptr_t token) {
    GouriCompletion *owner = completion(token);
    [[(WKWebsiteDataStore *)store httpCookieStore] getAllCookies:^(NSArray<NSHTTPCookie *> *values) {
      wkResult(owner->token, (uintptr_t)values);
    }];
}
void wkChangeCookie(uintptr_t store, uintptr_t cookie, int remove, uintptr_t token) {
    GouriCompletion *owner = completion(token);
    WKHTTPCookieStore *cookies = [(WKWebsiteDataStore *)store httpCookieStore];
    void (^done)(void) = ^{
      wkResult(owner->token, 0);
    };
    if (remove)
        [cookies deleteCookie:(NSHTTPCookie *)cookie completionHandler:done];
    else
        [cookies setCookie:(NSHTTPCookie *)cookie completionHandler:done];
}
WKCookieFields wkFields(uintptr_t cookie) {
    NSHTTPCookie *c = (NSHTTPCookie *)cookie;
    return (WKCookieFields){
        (uintptr_t)c.name, (uintptr_t)c.value,          (uintptr_t)c.domain,
        (uintptr_t)c.path, (uintptr_t)c.sameSitePolicy, c.secure,
        c.HTTPOnly,        c.expiresDate != nil,        c.expiresDate.timeIntervalSince1970};
}
uintptr_t wkDict(void) { return (uintptr_t)[NSMutableDictionary dictionary]; }
void wkPut(uintptr_t dict, uintptr_t key, uintptr_t value) {
    [(NSMutableDictionary *)dict setObject:(id)value forKey:(NSString *)key];
}
uintptr_t wkDate(double seconds) { return (uintptr_t)[NSDate dateWithTimeIntervalSince1970:seconds]; }
uintptr_t wkCookie(uintptr_t dict) {
    return (uintptr_t)[[NSHTTPCookie cookieWithProperties:(NSDictionary *)dict] retain];
}
uintptr_t wkKey(uintptr_t name) {
#define KEY(k)                                                                                         \
    if ([(NSString *)name isEqualToString:@ #k])                                                       \
    return (uintptr_t)k
    KEY(NSHTTPCookieName);
    KEY(NSHTTPCookieValue);
    KEY(NSHTTPCookieDomain);
    KEY(NSHTTPCookiePath);
    KEY(NSHTTPCookieSecure);
    KEY(NSHTTPCookieMaximumAge);
    KEY(NSHTTPCookieVersion);
    KEY(NSHTTPCookieExpires);
#undef KEY
    return 0;
}
void wkEval(uintptr_t view, uintptr_t script, uintptr_t token) {
    if (!token) {
        [(WKWebView *)view evaluateJavaScript:(NSString *)script completionHandler:nil];
        return;
    }
    GouriCompletion *owner = completion(token);
    [(WKWebView *)view evaluateJavaScript:(NSString *)script
                        completionHandler:^(id value, NSError *error) {
                          wkResult(owner->token, (uintptr_t)value);
                        }];
}
uintptr_t wkHeaders(uintptr_t request) {
    NSDictionary *h = [(NSURLRequest *)request allHTTPHeaderFields];
    NSMutableArray *result = [NSMutableArray array];
    for (NSString *key in h) {
        [result addObject:key];
        [result addObject:h[key]];
    }
    return (uintptr_t)result;
}
uintptr_t wkBody(uintptr_t request) { return (uintptr_t)[(NSURLRequest *)request HTTPBody]; }
long wkRead(uintptr_t stream, void *buffer, long n) {
    return [(NSInputStream *)stream read:buffer maxLength:n];
}
// WebKit can cancel synchronously. Keep the receiver alive through each send
// and contain Objective-C exceptions before returning through Go.
int wkSend(uintptr_t task, int kind, uintptr_t response, const void *bytes, long n) {
    id<WKURLSchemeTask> t = [(id)task retain];
    @try {
        switch (kind) {
        case 0:
            [t didReceiveResponse:(NSURLResponse *)response];
            break;
        case 1:
            [t didReceiveData:[NSData dataWithBytes:bytes length:n]];
            break;
        case 2:
            [t didFinish];
            break;
        }
        return 1;
    } @catch (NSException *error) {
        return 0;
    } @finally {
        [t release];
    }
}
uintptr_t wkResponse(uintptr_t url, long status, uintptr_t version, uintptr_t headers) {
    return (uintptr_t)[[NSHTTPURLResponse alloc] initWithURL:(NSURL *)url
                                                  statusCode:status
                                                 HTTPVersion:(NSString *)version
                                                headerFields:(NSDictionary *)headers];
}
uintptr_t wkJSON(uintptr_t value) {
    if (!value || ![NSJSONSerialization isValidJSONObject:@[ (id)value ]])
        return 0;
    return (uintptr_t)[NSJSONSerialization dataWithJSONObject:(id)value
                                                      options:NSJSONWritingFragmentsAllowed
                                                        error:NULL];
}
uintptr_t wkVersion(uintptr_t identifier, int *error) {
    NSBundle *bundle = [NSBundle bundleWithIdentifier:(NSString *)identifier];
    id value = bundle.infoDictionary[@"CFBundleVersion"];
    if (!bundle)
        *error = 1;
    else if (!bundle.infoDictionary)
        *error = 2;
    else if (!value)
        *error = 3;
    else if (![value isKindOfClass:NSString.class])
        *error = 4;
    else
        return (uintptr_t)value;
    return 0;
}
