//go:build windows || (linux && !android)

package tauripluginbiometric

import (
	"github.com/choism4/gouri/internal/port/plugincommand/plugintest"
	"testing"
)

func TestUnsupportedDesktop(t *testing.T) {
	p := plugintest.Page{Plugin: Init()}
	if got := p.Call(t, "status", nil); got != `{"isAvailable":false,"biometryType":0,"error":"Biometric authentication is not supported on this platform","errorCode":"biometryNotAvailable"}` {
		t.Fatal(got)
	}
	if e := (desktop{}).authenticate("Test", AuthOptions{AllowDeviceCredential: true}); e == nil || e.Code != "biometryNotAvailable" || e.Message != unsupported {
		t.Fatalf("%+v", e)
	}
}
