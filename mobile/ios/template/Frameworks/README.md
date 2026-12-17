# Frameworks

`libgouri.a` (the Go core, `-buildmode=c-archive` from `mobile/ios/gocore`)
goes here. It is a build artifact and is not checked in.

Build it on macOS with Xcode:

```sh
mobile/ios/scripts/build-go-core.sh device path/to/this/Frameworks
```

The Xcode project links `Frameworks/libgouri.a` and will fail to link until
this file exists. That failure is expected before the first Go build.
