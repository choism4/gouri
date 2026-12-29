//go:build darwin && !ios

package tauripluginbiometric

import (
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
	"testing"
)

// Exercise the native object and reply block without asking the user to
// authenticate or querying their biometric enrollment.
func TestLocalAuthentication(t *testing.T) {
	objc.AutoreleasePool(func() {
		ctx := laClass().Send(objc.Sel("new"))
		if ctx == 0 {
			t.Fatal("LAContext unavailable")
		}
		defer objc.Release(ctx)
		for _, sel := range []string{"evaluatePolicy:localizedReason:reply:", "canEvaluatePolicy:error:", "biometryType", "setTouchIDAuthenticationAllowableReuseDuration:", "setLocalizedCancelTitle:", "setLocalizedFallbackTitle:"} {
			if !objc.RespondsToSelector(ctx, objc.Sel(sel)) {
				t.Fatalf("LAContext missing %s", sel)
			}
		}
		cancel, blank := "취소", ""
		opts := AuthOptions{CancelTitle: &cancel, FallbackTitle: &blank}
		if configure(ctx, opts) != biometricsOnly || ctx.Send(objc.Sel("localizedFallbackTitle")) == 0 || objc.GoString(ctx.Send(objc.Sel("localizedCancelTitle"))) != cancel {
			t.Error("biometrics only")
		}
		opts.AllowDeviceCredential = true
		if configure(ctx, opts) != deviceOwner || ctx.Send(objc.Sel("localizedFallbackTitle")) != 0 {
			t.Error("restore default fallback")
		}
		if got := objc.SendFloat64(ctx, objc.Sel("touchIDAuthenticationAllowableReuseDuration")); got != 0 {
			t.Errorf("reuse duration = %v", got)
		}
		for _, tc := range []struct {
			success bool
			problem pureobjc.ID
			want    *failure
		}{
			{true, 0, nil},
			{false, 0, &failure{Message: "Unknown error", Code: "authenticationFailed"}},
			{false, objc.NSError("LocalAuthentication", -2, "Canceled"), &failure{Message: "Canceled", Code: "userCancel"}},
			{false, objc.NSError("LocalAuthentication", -17, "Other"), &failure{Message: "Other"}},
		} {
			reply, ch := authenticationReply()
			reply.Invoke(tc.success, tc.problem)
			reply.Release()
			if got := <-ch; (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		}
	})
}

func TestBiometryValues(t *testing.T) {
	for kind, want := range map[int]uint8{0: 0, 1: 1, 2: 2, 4: 0} {
		if convertBiometryType(kind) != want {
			t.Error(kind)
		}
	}
	for n, code := range []string{"authenticationFailed", "userCancel", "userFallback", "systemCancel", "passcodeNotSet", "biometryNotAvailable", "biometryNotEnrolled", "biometryLockout", "appCancel", "invalidContext"} {
		if mapLAErrorCode(-1-n) != code {
			t.Error(code)
		}
	}
	if mapLAErrorCode(-1004) != "notInteractive" || mapLAErrorCode(-11) != "" {
		t.Error("unexpected LAError mapping")
	}
}
