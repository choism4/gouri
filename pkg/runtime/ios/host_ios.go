//go:build ios

package ios

// Platform is the GOOS this backend targets. Note that GOOS=ios also
// satisfies the "darwin" build constraint, so darwin-tagged files elsewhere
// in the repo are active in iOS builds too; this package avoids importing
// them (see package documentation).
const Platform = "ios"
