//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import "testing"

func TestGeolocationFor(t *testing.T) {
	if _, err := GeolocationFor(build(t)); err == nil {
		t.Fatal("expected missing plugin")
	}
	plugin := Geolocation()
	app := build(t, plugin)
	geo, err := GeolocationFor(app)
	if err != nil || geo == nil {
		t.Fatal(err)
	}
	h, err := applicationHandle(app)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []Manager{h, h.GetWebview("main"), h.GetWebviewWindow("main")} {
		if g, err := GeolocationFor(v); err != nil || g != geo {
			t.Fatal("different service", err)
		}
	}
	if g, err := GeolocationFor(build(t, plugin)); err != nil || g == geo {
		t.Fatal("shared across applications", err)
	}
	p, err := geo.RequestPermissions([]LocationPermission{Location, CoarseLocation})
	if err != nil || p.Location != PermissionPrompt || p.CoarseLocation != PermissionPrompt {
		t.Fatal(p, err)
	}
	if pos, err := geo.GetCurrentPosition(nil); err != nil || pos != (LocationPosition{}) {
		t.Fatal(pos, err)
	}
}
