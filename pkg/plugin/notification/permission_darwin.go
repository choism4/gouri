//go:build darwin && !ios

package notification

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

// unAuthorizationStatus is UNAuthorizationStatus.
type unAuthorizationStatus int64

const (
	unAuthorizationNotDetermined unAuthorizationStatus = 0
	unAuthorizationDenied        unAuthorizationStatus = 1
	unAuthorizationAuthorized    unAuthorizationStatus = 2
	unAuthorizationProvisional   unAuthorizationStatus = 3
	unAuthorizationEphemeral     unAuthorizationStatus = 4
)

// permissionStateFor maps UNAuthorizationStatus to the PermissionState values of
// tauri-plugin-notification: provisional and ephemeral authorizations deliver
// notifications, so they count as granted.
func permissionStateFor(s unAuthorizationStatus) PermissionState {
	switch s {
	case unAuthorizationAuthorized, unAuthorizationProvisional, unAuthorizationEphemeral:
		return PermissionGranted
	case unAuthorizationDenied:
		return PermissionDenied
	default:
		return PermissionPrompt
	}
}

// notificationAuthorizer is the UNUserNotificationCenter authorization API, kept
// behind an interface so the state mapping is tested without touching the system.
type notificationAuthorizer interface {
	// AuthorizationStatus is getNotificationSettingsWithCompletionHandler:'s
	// authorizationStatus.
	AuthorizationStatus(ctx context.Context) (unAuthorizationStatus, error)
	// RequestAuthorization is requestAuthorizationWithOptions:completionHandler:
	// for alerts, sounds and badges; it shows the system prompt when undecided.
	RequestAuthorization(ctx context.Context) (granted bool, err error)
}

const userNotificationsFramework = "/System/Library/Frameworks/UserNotifications.framework/UserNotifications"

var (
	unLoadOnce sync.Once
	unLoaded   bool
)

// defaultAuthorizer returns the UNUserNotificationCenter client, or nil when this is
// not a bundled app (the center throws there) or the framework cannot be loaded.
func defaultAuthorizer() notificationAuthorizer {
	if !isBundledAppProcess() {
		return nil
	}
	unLoadOnce.Do(func() {
		if _, err := purego.Dlopen(userNotificationsFramework, purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
			return
		}
		unLoaded = objc.Class("UNUserNotificationCenter") != 0
	})
	if !unLoaded {
		return nil
	}
	return unCenterAuthorizer{}
}

type unCenterAuthorizer struct{}

// unAuthorizationOptions is UNAuthorizationOptionBadge|Sound|Alert.
const unAuthorizationOptions = 1<<0 | 1<<1 | 1<<2

func currentCenter() pureobjc.ID {
	return pureobjc.ID(objc.Class("UNUserNotificationCenter")).Send(objc.Sel("currentNotificationCenter"))
}

func (unCenterAuthorizer) AuthorizationStatus(ctx context.Context) (unAuthorizationStatus, error) {
	done := make(chan unAuthorizationStatus, 1)
	block := pureobjc.NewBlock(func(_ pureobjc.Block, settings pureobjc.ID) {
		var status unAuthorizationStatus
		if settings != 0 {
			status = unAuthorizationStatus(settings.Send(objc.Sel("authorizationStatus")))
		}
		done <- status
	})
	// The center copies the block, so this reference can go once the call is made.
	defer block.Release()
	var started bool
	objc.AutoreleasePool(func() {
		center := currentCenter()
		if center == 0 {
			return
		}
		center.Send(objc.Sel("getNotificationSettingsWithCompletionHandler:"), block)
		started = true
	})
	if !started {
		return unAuthorizationNotDetermined, errors.New("notification: UNUserNotificationCenter is unavailable")
	}
	return waitFor(ctx, done)
}

func (unCenterAuthorizer) RequestAuthorization(ctx context.Context) (bool, error) {
	type result struct {
		granted bool
		err     string
	}
	done := make(chan result, 1)
	block := pureobjc.NewBlock(func(_ pureobjc.Block, granted uintptr, nsErr pureobjc.ID) {
		r := result{granted: granted&0xff != 0}
		if nsErr != 0 {
			r.err = objc.GoString(nsErr.Send(objc.Sel("localizedDescription")))
			if r.err == "" {
				r.err = "authorization request failed"
			}
		}
		done <- r
	})
	// The center copies the block, so this reference can go once the call is made.
	defer block.Release()
	var started bool
	objc.AutoreleasePool(func() {
		center := currentCenter()
		if center == 0 {
			return
		}
		center.Send(objc.Sel("requestAuthorizationWithOptions:completionHandler:"), uintptr(unAuthorizationOptions), block)
		started = true
	})
	if !started {
		return false, errors.New("notification: UNUserNotificationCenter is unavailable")
	}
	r, err := waitFor(ctx, done)
	if err != nil {
		return false, err
	}
	if r.err != "" {
		return false, fmt.Errorf("notification: request authorization: %s", r.err)
	}
	return r.granted, nil
}

// waitFor waits for a completion handler's result. The prompt waits for the user, so
// only ctx bounds it.
func waitFor[T any](ctx context.Context, done <-chan T) (T, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case v := <-done:
		return v, nil
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}
