//go:build darwin && !ios

package notification

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

type darwinBackend struct {
	runOSAScript func(ctx context.Context, script string) error
	// authorizer returns the notification-center client, or nil where none can be
	// used; tests replace it.
	authorizer func() notificationAuthorizer
}

func defaultBackend() Backend {
	return &darwinBackend{
		runOSAScript: execOSAScript,
		authorizer:   defaultAuthorizer,
	}
}

func (b *darwinBackend) Notify(ctx context.Context, opts NotificationOptions) error {
	if isBundledAppProcess() {
		if delivered := deliverNSUserNotification(opts); delivered {
			return nil
		}
	}
	runner := b.runOSAScript
	if runner == nil {
		runner = execOSAScript
	}
	return runner(ctx, BuildAppleScript(opts))
}

// IsPermissionGranted reports the app's notification authorization from
// UNUserNotificationCenter. Where that is unavailable (an unbundled process, in which
// it throws NSInternalInconsistencyException, or no UserNotifications framework) it
// answers true, as tauri-plugin-notification does on every desktop system.
func (b *darwinBackend) IsPermissionGranted(ctx context.Context) (bool, error) {
	a := b.currentAuthorizer()
	if a == nil {
		return true, nil
	}
	status, err := a.AuthorizationStatus(ctx)
	if err != nil {
		return false, err
	}
	return permissionStateFor(status) == PermissionGranted, nil
}

// RequestPermission asks for authorization (the system prompt) while the user has not
// decided, then reports the resulting state; a decided state is returned without
// prompting. Without UNUserNotificationCenter it answers granted, as upstream does.
func (b *darwinBackend) RequestPermission(ctx context.Context) (PermissionState, error) {
	a := b.currentAuthorizer()
	if a == nil {
		return PermissionGranted, nil
	}
	status, err := a.AuthorizationStatus(ctx)
	if err != nil {
		return PermissionDenied, err
	}
	if status != unAuthorizationNotDetermined {
		return permissionStateFor(status), nil
	}
	granted, err := a.RequestAuthorization(ctx)
	if err != nil {
		return PermissionDenied, err
	}
	if granted {
		return PermissionGranted, nil
	}
	if status, err = a.AuthorizationStatus(ctx); err != nil {
		return PermissionDenied, err
	}
	return permissionStateFor(status), nil
}

func (b *darwinBackend) currentAuthorizer() notificationAuthorizer {
	if b.authorizer == nil {
		return nil
	}
	return b.authorizer()
}

func isBundledAppProcess() bool {
	if err := objc.LoadFrameworks(); err != nil {
		return false
	}
	var bundled bool
	objc.AutoreleasePool(func() {
		bundleCls := objc.Class("NSBundle")
		if bundleCls == 0 {
			return
		}
		mainBundle := pureobjc.ID(bundleCls).Send(objc.Sel("mainBundle"))
		if mainBundle == 0 {
			return
		}
		bundleID := strings.TrimSpace(objc.GoString(mainBundle.Send(objc.Sel("bundleIdentifier"))))
		bundlePath := strings.TrimSpace(objc.GoString(mainBundle.Send(objc.Sel("bundlePath"))))
		if bundleID != "" && strings.HasSuffix(strings.ToLower(bundlePath), ".app") {
			bundled = true
		}
	})
	return bundled
}

func deliverNSUserNotification(opts NotificationOptions) bool {
	if err := objc.LoadFrameworks(); err != nil {
		return false
	}
	var delivered bool
	objc.DispatchMainSync(func() {
		centerCls := objc.Class("NSUserNotificationCenter")
		notifCls := objc.Class("NSUserNotification")
		if centerCls == 0 || notifCls == 0 {
			return
		}
		center := pureobjc.ID(centerCls).Send(objc.Sel("defaultUserNotificationCenter"))
		if center == 0 {
			return
		}
		notif := pureobjc.ID(notifCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
		if notif == 0 {
			return
		}
		defer objc.Release(notif)

		notif.Send(objc.Sel("setTitle:"), objc.NSString(opts.Title))
		if opts.Subtitle != "" {
			notif.Send(objc.Sel("setSubtitle:"), objc.NSString(opts.Subtitle))
		}
		if opts.Body != "" {
			notif.Send(objc.Sel("setInformativeText:"), objc.NSString(opts.Body))
		}
		if opts.Sound != "" {
			notif.Send(objc.Sel("setSoundName:"), objc.NSString(opts.Sound))
		}
		center.Send(objc.Sel("deliverNotification:"), notif)
		delivered = true
	})
	return delivered
}

func execOSAScript(ctx context.Context, script string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, "osascript", "-e", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("notification osascript: %w: %s", err, msg)
		}
		return fmt.Errorf("notification osascript: %w", err)
	}
	return nil
}
