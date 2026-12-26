// Package desktopapp is the application of the platform packages: pkg/runtime/darwin, pkg/runtime/windows and
// pkg/runtime/linux give its types to the public. It puts the options and the setters of those packages on
// internal/desktopadapter, which translates to the port of Tauri.
//
// pkg/protocol attaches its router to an App and desktopapp serves with a router, so the platform packages hand the
// part that serves in, see Serve.
package desktopapp
