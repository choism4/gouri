// Writes down what the system tells whoever reads the body of a request: the same library is loaded into
// Tauri and into the Go port, and neither is changed.
#import <Foundation/Foundation.h>
#import <objc/runtime.h>

static NSMutableSet *seen;
static int reads, questions;
static long total;

#define SWAP(cls, sel, type, args, call, ...) \
  do { Method m = class_getInstanceMethod(cls, @selector(sel)); \
    type (*old)args = (void *)method_getImplementation(m); \
    IMP new = imp_implementationWithBlock(__VA_ARGS__); \
    if (!class_addMethod(cls, @selector(sel), new, method_getTypeEncoding(m))) method_setImplementation(class_getInstanceMethod(cls, @selector(sel)), new); \
  } while (0)

static void hookStream(Class c) {
  if ([seen containsObject:NSStringFromClass(c)]) return;
  [seen addObject:NSStringFromClass(c)];
  SWAP(c, open, void, (id, SEL), 0, ^(NSStream *s) {
    reads = questions = 0; total = 0;
    old(s, @selector(open));
    fprintf(stderr, "TRACE   open: status %lu, error %s\n", (unsigned long)s.streamStatus, s.streamError.description.UTF8String ?: "none");
  });
  SWAP(c, hasBytesAvailable, BOOL, (id, SEL), 0, ^BOOL(NSInputStream *s) {
    BOOL yes = old(s, @selector(hasBytesAvailable));
    if (questions++ < 3 || !yes) fprintf(stderr, "TRACE   hasBytesAvailable %d: %d, status %lu\n", questions, yes, (unsigned long)s.streamStatus);
    return yes;
  });
  SWAP(c, read:maxLength:, NSInteger, (id, SEL, uint8_t *, NSUInteger), 0, ^NSInteger(NSInputStream *s, uint8_t *b, NSUInteger n) {
    NSInteger got = old(s, @selector(read:maxLength:), b, n);
    if (got > 0) total += got;
    if (reads++ < 3 || got <= 0) fprintf(stderr, "TRACE   read %d of at most %lu: %ld, status %lu\n", reads, (unsigned long)n, (long)got, (unsigned long)s.streamStatus);
    return got;
  });
  SWAP(c, close, void, (id, SEL), 0, ^(NSStream *s) {
    fprintf(stderr, "TRACE   close: %d reads, %ld bytes, status %lu\n", reads, total, (unsigned long)s.streamStatus);
    old(s, @selector(close));
  });
}

__attribute__((constructor)) static void start(void) {
  seen = [NSMutableSet new];
  Class c = NSURLRequest.class;
  SWAP(c, HTTPBody, NSData *, (id, SEL), 0, ^NSData *(NSURLRequest *r) {
    NSData *d = old(r, @selector(HTTPBody));
    if ([r.URL.path isEqual:@"/echo"]) fprintf(stderr, "TRACE %s\nTRACE   HTTPBody: %s\n", r.URL.query.UTF8String, d ? [NSString stringWithFormat:@"%lu bytes", (unsigned long)d.length].UTF8String : "nil");
    return d;
  });
  SWAP(c, HTTPBodyStream, NSInputStream *, (id, SEL), 0, ^NSInputStream *(NSURLRequest *r) {
    NSInputStream *s = old(r, @selector(HTTPBodyStream));
    if ([r.URL.path isEqual:@"/echo"]) {
      fprintf(stderr, "TRACE   HTTPBodyStream: %s\n", s ? object_getClassName(s) : "nil");
      if (s) hookStream(object_getClass(s));
    }
    return s;
  });
}
