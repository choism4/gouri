// Package desktopdialog shows the dialogs of an application with the port of rfd, as children of the window that
// asked. pkg/plugin and pkg/runtime/linux share it.
package desktopdialog

import (
	"bytes"
	"encoding/json"
)

// FileFilter describes an allowed file extension group in a native file dialog.
type FileFilter struct {
	Name       string   `json:"name"`
	Extensions []string `json:"extensions"`
}

// OpenDialogOptions configures plugin:dialog|open, matching @gouri-apps/tauri-compat.
type OpenDialogOptions struct {
	Title                string       `json:"title,omitempty"`
	DefaultPath          string       `json:"defaultPath,omitempty"`
	Directory            bool         `json:"directory,omitempty"`
	Multiple             bool         `json:"multiple,omitempty"`
	Recursive            bool         `json:"recursive,omitempty"`
	CanCreateDirectories *bool        `json:"canCreateDirectories,omitempty"`
	Filters              []FileFilter `json:"filters,omitempty"`
}

// SaveDialogOptions configures plugin:dialog|save, matching @gouri-apps/tauri-compat.
type SaveDialogOptions struct {
	Title                string       `json:"title,omitempty"`
	DefaultPath          string       `json:"defaultPath,omitempty"`
	CanCreateDirectories *bool        `json:"canCreateDirectories,omitempty"`
	Filters              []FileFilter `json:"filters,omitempty"`
}

// AskDialogOptions configures plugin:dialog|ask and plugin:dialog|confirm.
type AskDialogOptions struct {
	Message     string `json:"message"`
	Title       string `json:"title,omitempty"`
	Kind        string `json:"kind,omitempty"`
	OKLabel     string `json:"okLabel,omitempty"`
	CancelLabel string `json:"cancelLabel,omitempty"`
}

// MessageDialogOptions configures plugin:dialog|message.
type MessageDialogOptions struct {
	Message string          `json:"message"`
	Title   string          `json:"title,omitempty"`
	Kind    string          `json:"kind,omitempty"`
	OKLabel string          `json:"okLabel,omitempty"`
	Buttons json.RawMessage `json:"buttons,omitempty"`
}

// ResolveButtons returns the ordered button labels requested by MessageDialogOptions.
func (o MessageDialogOptions) ResolveButtons() []string {
	trimmed := bytes.TrimSpace(o.Buttons)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if trimmed[0] == '"' {
			var preset string
			if json.Unmarshal(trimmed, &preset) == nil {
				switch preset {
				case "Ok":
					return []string{"Ok"}
				case "OkCancel":
					return []string{"Ok", "Cancel"}
				case "YesNo":
					return []string{"Yes", "No"}
				case "YesNoCancel":
					return []string{"Yes", "No", "Cancel"}
				}
			}
		} else if trimmed[0] == '{' {
			// What @tauri-apps/plugin-dialog makes of custom labels.
			var custom struct {
				One   *string  `json:"OkCustom"`
				Two   []string `json:"OkCancelCustom"`
				Three []string `json:"YesNoCancelCustom"`
			}
			if json.Unmarshal(trimmed, &custom) == nil {
				switch {
				case custom.One != nil:
					return []string{*custom.One}
				case len(custom.Two) == 2:
					return custom.Two
				case len(custom.Three) == 3:
					return custom.Three
				}
			}
			var obj struct {
				OK     string `json:"ok"`
				Yes    string `json:"yes"`
				No     string `json:"no"`
				Cancel string `json:"cancel"`
			}
			if json.Unmarshal(trimmed, &obj) == nil {
				var out []string
				if obj.OK != "" {
					out = append(out, obj.OK)
				}
				if obj.Yes != "" {
					out = append(out, obj.Yes)
				}
				if obj.No != "" {
					out = append(out, obj.No)
				}
				if obj.Cancel != "" {
					out = append(out, obj.Cancel)
				}
				if len(out) > 0 {
					return out
				}
			}
		}
	}
	if o.OKLabel != "" {
		return []string{o.OKLabel}
	}
	return []string{"Ok"}
}
