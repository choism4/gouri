//go:build !ios

package ios

// Platform is the GOOS this backend targets. The host-neutral core compiles
// on any platform for testing; only the Swift/UIKit host and the c-archive
// shim (mobile/ios/gocore) are iOS-specific.
const Platform = "ios"
