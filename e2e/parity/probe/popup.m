#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>
__attribute__((constructor)) static void start(void) {
  unsetenv("DYLD_INSERT_LIBRARIES");
  static int count;
  for (NSString *name in @[NSWindowDidBecomeKeyNotification,NSWindowWillCloseNotification]) {
    [NSNotificationCenter.defaultCenter addObserverForName:name object:nil queue:nil usingBlock:^(NSNotification *n) {
      NSWindow *w=n.object;
      if (![w.contentView isKindOfClass:WKWebView.class]) return;
      fprintf(stderr,"popup %s %ld\n",n.name.UTF8String,(long)w.windowNumber);
      if ([name isEqual:NSWindowDidBecomeKeyNotification] && ++count==1 && atoi(getenv("POPUP_CASE"))==4) {
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW,1200*NSEC_PER_MSEC),dispatch_get_main_queue(),^{ [w performClose:nil]; });
      }
    }];
  }
}
