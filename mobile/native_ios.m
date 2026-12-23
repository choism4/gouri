// Original, non-ARC typed Objective-C boundary. Keep all Objective-C calls here.
#import <UIKit/UIKit.h>

extern void log_stdout(void);
void gouri_log_stdout(void) { log_stdout(); }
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
