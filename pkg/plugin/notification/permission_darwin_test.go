//go:build darwin

package notification

import (
	"context"
	"errors"
	"testing"
)

type fakeAuthorizer struct {
	status        unAuthorizationStatus
	statusErr     error
	grant         bool
	requestErr    error
	requests      int
	statusAfterRQ *unAuthorizationStatus
}

func (f *fakeAuthorizer) AuthorizationStatus(context.Context) (unAuthorizationStatus, error) {
	return f.status, f.statusErr
}

func (f *fakeAuthorizer) RequestAuthorization(context.Context) (bool, error) {
	f.requests++
	if f.statusAfterRQ != nil {
		f.status = *f.statusAfterRQ
	}
	return f.grant, f.requestErr
}

func backendWith(a notificationAuthorizer) *darwinBackend {
	return &darwinBackend{authorizer: func() notificationAuthorizer { return a }}
}

// In a bundled app the permission state comes from UNUserNotificationCenter
// (getNotificationSettings) instead of always being granted. Before the fix both
// calls answered granted whatever the user had chosen in System Settings.
func TestDarwinPermissionStateFromAuthorizationStatus(t *testing.T) {
	for _, c := range []struct {
		status  unAuthorizationStatus
		granted bool
		state   PermissionState
	}{
		{unAuthorizationNotDetermined, false, PermissionPrompt},
		{unAuthorizationDenied, false, PermissionDenied},
		{unAuthorizationAuthorized, true, PermissionGranted},
		{unAuthorizationProvisional, true, PermissionGranted},
		{unAuthorizationEphemeral, true, PermissionGranted},
	} {
		b := backendWith(&fakeAuthorizer{status: c.status})
		granted, err := b.IsPermissionGranted(context.Background())
		if err != nil || granted != c.granted {
			t.Errorf("status %d: IsPermissionGranted = (%v, %v), want %v", c.status, granted, err, c.granted)
		}
		if got := permissionStateFor(c.status); got != c.state {
			t.Errorf("status %d: permissionStateFor = %q, want %q", c.status, got, c.state)
		}
	}
}

// RequestPermission prompts only while the user has not decided, and otherwise
// reports the decision without prompting again, as the system itself does.
func TestDarwinRequestPermissionPromptsOnlyWhenUndecided(t *testing.T) {
	granted := unAuthorizationAuthorized
	a := &fakeAuthorizer{status: unAuthorizationNotDetermined, grant: true, statusAfterRQ: &granted}
	if state, err := backendWith(a).RequestPermission(context.Background()); err != nil || state != PermissionGranted || a.requests != 1 {
		t.Fatalf("undecided, user allows: (%q, %v) after %d requests, want granted after 1", state, err, a.requests)
	}

	denied := unAuthorizationDenied
	a = &fakeAuthorizer{status: unAuthorizationNotDetermined, grant: false, statusAfterRQ: &denied}
	if state, err := backendWith(a).RequestPermission(context.Background()); err != nil || state != PermissionDenied {
		t.Fatalf("undecided, user denies: (%q, %v), want denied", state, err)
	}

	// The prompt was dismissed without a decision: still undecided.
	a = &fakeAuthorizer{status: unAuthorizationNotDetermined, grant: false}
	if state, err := backendWith(a).RequestPermission(context.Background()); err != nil || state != PermissionPrompt {
		t.Fatalf("undecided, no answer: (%q, %v), want prompt", state, err)
	}

	a = &fakeAuthorizer{status: unAuthorizationDenied}
	if state, err := backendWith(a).RequestPermission(context.Background()); err != nil || state != PermissionDenied || a.requests != 0 {
		t.Fatalf("denied: (%q, %v) after %d requests, want denied without a prompt", state, err, a.requests)
	}

	boom := errors.New("UNErrorDomain 1")
	a = &fakeAuthorizer{status: unAuthorizationNotDetermined, requestErr: boom}
	if _, err := backendWith(a).RequestPermission(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("request error = %v, want %v", err, boom)
	}
	a = &fakeAuthorizer{statusErr: boom}
	if _, err := backendWith(a).IsPermissionGranted(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("status error = %v, want %v", err, boom)
	}
}

// Without UNUserNotificationCenter (an unbundled process, where it throws, or a
// missing framework) the state stays granted, exactly as upstream on desktop.
func TestDarwinPermissionFallsBackToGrantedWithoutNotificationCenter(t *testing.T) {
	b := &darwinBackend{authorizer: func() notificationAuthorizer { return nil }}
	if granted, err := b.IsPermissionGranted(context.Background()); err != nil || !granted {
		t.Fatalf("IsPermissionGranted = (%v, %v), want granted", granted, err)
	}
	if state, err := b.RequestPermission(context.Background()); err != nil || state != PermissionGranted {
		t.Fatalf("RequestPermission = (%q, %v), want granted", state, err)
	}
	// The real lookup in this unbundled test binary must not touch the center.
	if a := defaultAuthorizer(); a != nil {
		t.Fatalf("defaultAuthorizer() = %T in an unbundled process, want nil", a)
	}
}
