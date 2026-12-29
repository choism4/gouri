package tauricmd

import fsfile "github.com/choism4/gouri/internal/port/tauripluginfs/filepath"

// FilePath matches a tauri_plugin_fs::FilePath argument. Use AsPath to
// distinguish a path from a URL, or IntoPath to convert file URLs too.
type FilePath = fsfile.FilePath

// SafeFilePath matches tauri_plugin_fs::SafeFilePath. Native paths
// cannot contain parent components. Check the app's allowed scope
// before using a path supplied by a caller.
type SafeFilePath = fsfile.SafeFilePath

// LocalFilePath wraps a native filename without parsing it as a URL.
func LocalFilePath(name string) FilePath { return fsfile.Local(name) }

// ParseFilePath interprets a string as FilePath::from_str would.
func ParseFilePath(s string) FilePath { return fsfile.Parse(s) }

// ParseSafeFilePath uses the filesystem plugin's SafeFilePath visitor.
func ParseSafeFilePath(s string) (SafeFilePath, error) { return fsfile.ParseSafe(s) }
