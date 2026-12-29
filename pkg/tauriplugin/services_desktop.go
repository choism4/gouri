//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"errors"
	"slices"

	"github.com/choism4/gouri/internal/port/tauri/image"
	clip "github.com/choism4/gouri/internal/port/tauripluginclipboardmanager"
	notify "github.com/choism4/gouri/internal/port/tauripluginnotification"
	open "github.com/choism4/gouri/internal/port/tauripluginopener"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
)

// Clipboard is the clipboard shared with @tauri-apps/plugin-clipboard-manager.
// Read from a worker (an async command), since another webview in the app
// may own the clipboard and need the main thread to provide its contents.
type Clipboard struct{ native *clip.Clipboard }

// ClipboardFor is the Go equivalent of ClipboardExt::clipboard.
func ClipboardFor(app Manager) (*Clipboard, error) {
	c, _, err := find[*clip.Clipboard](app, "clipboard-manager")
	if err != nil {
		return nil, err
	}
	return &Clipboard{c}, nil
}

// WriteText sets plain text.
func (c *Clipboard) WriteText(text string) error { return c.native.WriteText(text) }

// WriteSecret sets text using the platform's clipboard privacy marker.
func (c *Clipboard) WriteSecret(text string) error { return c.native.WriteSecret(text) }

// WriteHTML sets HTML with an optional plain text alternative.
func (c *Clipboard) WriteHTML(html string, alternative *string) error {
	return c.native.WriteHTML(html, alternative)
}

// ReadText returns the available plain text.
func (c *Clipboard) ReadText() (string, error) { return c.native.ReadText() }

// WriteImage accepts the image returned by tauricmd.JSImage.Resolve.
func (c *Clipboard) WriteImage(img tauricmd.Image) error {
	if img.Width == 0 || img.Height == 0 || len(img.RGBA)%4 != 0 || uint64(img.Width)*uint64(img.Height) != uint64(len(img.RGBA)/4) {
		return errors.New("clipboard image dimensions do not match the RGBA buffer")
	}
	native := image.New(img.RGBA, img.Width, img.Height)
	return c.native.WriteImage(&native)
}

// ReadImage returns owned image data in the format of the source plugin.
// Versions 2.0.0 and 2.0.1 returned a PNG stream in the RGBA field.
func (c *Clipboard) ReadImage() (tauricmd.Image, error) {
	img, err := c.native.ReadImage()
	if err != nil {
		return tauricmd.Image{}, err
	}
	return tauricmd.Image{RGBA: slices.Clone(img.RGBA()), Width: img.Width(), Height: img.Height()}, nil
}

// Clear removes the clipboard contents.
func (c *Clipboard) Clear() error { return c.native.Clear() }

// FileOpener is the trusted backend side of the registered opener plugin.
// Validate page input before passing it to these methods.
type FileOpener struct{ native *open.Opener }

// OpenerFor is the Go equivalent of OpenerExt::opener.
func OpenerFor(app Manager) (*FileOpener, error) {
	o, _, err := find[*open.Opener](app, "opener")
	if err != nil {
		return nil, err
	}
	return &FileOpener{o}, nil
}

// OpenURL opens a URL in the selected program or the default browser.
func (o *FileOpener) OpenURL(url string, with *string) error { return o.native.OpenURL(url, with) }

// OpenPath opens a file with the selected program or the default handler.
func (o *FileOpener) OpenPath(path string, with *string) error { return o.native.OpenPath(path, with) }

// RevealItemInDir selects one item in the system file manager.
func (o *FileOpener) RevealItemInDir(path string) error { return open.RevealItemInDir(path) }

// RevealItemsInDir reveals one or more paths in the system file manager.
func (o *FileOpener) RevealItemsInDir(paths []string) error { return open.RevealItemsInDir(paths) }

// These are the objects used by the desktop notification plugin.
type (
	NotificationService         = notify.Notification
	NotificationBuilder         = notify.NotificationBuilder
	NotificationActionType      = notify.ActionType
	NotificationAction          = notify.Action
	NotificationActionPerformed = notify.ActionPerformed
	ActiveNotification          = notify.ActiveNotification
	NotificationAttachment      = notify.Attachment
	NotificationAttachmentURL   = notify.AttachmentURL
	NotificationPermission      = notify.PermissionState
	NotificationSchedule        = notify.Schedule
	ScheduleAt                  = notify.ScheduleAt
	ScheduleByFields            = notify.ScheduleByFields
	ScheduleByEvery             = notify.ScheduleByEvery
	ScheduleInterval            = notify.ScheduleInterval
	ScheduleEvery               = notify.ScheduleEvery
	ScheduleDate                = notify.ScheduleDate
)

const (
	NotificationGranted             = notify.PermissionStateGranted
	NotificationDenied              = notify.PermissionStateDenied
	NotificationPrompt              = notify.PermissionStatePrompt
	NotificationPromptWithRationale = notify.PermissionStatePromptWithRationale
)

// NotificationFor is the Go equivalent of NotificationExt::notification.
// Build notifications with Builder and register native actions with OnAction.
func NotificationFor(app Manager) (*NotificationService, error) {
	n, _, err := find[*notify.Notification](app, "notification")
	return n, err
}
