package tauripluginbiometric

import (
	"encoding/json"
	"testing"
)

func TestBiometricService(t *testing.T) {
	// Only a simulated implementation is used on every platform.
	native := &probe{}
	service := &Biometric{backend: native}
	if state := service.Status(); !state.IsAvailable || state.BiometryType != BiometryTouchID {
		t.Fatal(state)
	}
	cancel := "Cancel"
	opts := AuthOptions{AllowDeviceCredential: true, CancelTitle: &cancel}
	if problem := service.Authenticate("Example", opts); problem != nil || native.reason != "Example" || native.opts != opts {
		t.Fatal(problem, native)
	}
	native.problem = &failure{Message: "Canceled", Code: "userCancel"}
	for _, ordered := range []bool{false, true} {
		service.preserveOrder = ordered
		problem := service.Authenticate("Example", opts)
		if problem == nil || problem.Error() != "Biometric authentication failed: Canceled" {
			t.Fatal(problem)
		}
		got, err := json.Marshal(problem)
		want := `{"code":"userCancel","message":"Canceled"}`
		if ordered {
			want = `{"message":"Canceled","code":"userCancel"}`
		}
		if err != nil || string(got) != want {
			t.Fatal(string(got), err)
		}
	}
	native.problem = &failure{Message: "Not supported", unavailableDevice: true}
	problem := service.Authenticate("Example", opts)
	raw, err := json.Marshal(problem)
	if err != nil || string(raw) != `{"message":"Not supported"}` || problem.Error() != "Biometric unavailable: Not supported" {
		t.Fatal(problem, err, string(raw))
	}
}

func TestBiometricCommandTypes(t *testing.T) {
	var state Status
	if err := json.Unmarshal([]byte(`{"isAvailable":true,"biometryType":2}`), &state); err != nil || state.BiometryType != BiometryFaceID {
		t.Fatal(state, err)
	}
	for _, tc := range []struct{ v, want string }{
		{"3", "invalid value: 3, expected one of: 0, 1, 2"},
		{"256", "invalid value: integer `256`, expected u8"},
		{"null", "invalid type: null, expected u8"},
	} {
		if err := json.Unmarshal([]byte(tc.v), &state.BiometryType); err == nil || err.Error() != tc.want || state.BiometryType != BiometryFaceID {
			t.Fatal(tc, err, state)
		}
	}
}
