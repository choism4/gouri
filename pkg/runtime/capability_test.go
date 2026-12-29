//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

func TestRuntimeCapabilityBuilder(t *testing.T) {
	var malformed *CapabilityBuilder
	if _, err := malformed.nativeCapability(); err == nil {
		t.Fatal("nil builder")
	}
	b := NewCapabilityBuilder("notes").Local(false).Remote("https://example.com/*").Window("main").Windows([]string{"help"}).Webview("thumbnail").Webviews([]string{"editor"}).Platform(PlatformMacOS).Platforms([]CapabilityPlatform{PlatformLinux}).Permission("core:window:allow-title").PermissionScoped("fs:allow-read-text-file", []any{map[string]any{"path": "$APPDATA/notes/**"}}, []any{"draft"})
	builder, err := b.nativeCapability()
	if err != nil {
		t.Fatal(err)
	}
	file, err := builder.Build()
	if err != nil {
		t.Fatal(err)
	}
	cap := file.All()[0]
	b.Window("later").Permission("core:window:allow-inner-size")
	if cap.Local || cap.Remote == nil || len(cap.Remote.URLs) != 1 || len(cap.Windows) != 2 || len(cap.Webviews) != 2 || len(cap.Permissions) != 2 || !cap.Permissions[1].Extended || !cap.IsActive(acl.TargetMacOS) || !cap.IsActive(acl.TargetLinux) || cap.IsActive(acl.TargetWindows) {
		t.Fatalf("capability snapshot: %+v", cap)
	}
	if _, err = b.Permission("bad identifier!").Permission("core:window:allow-title").nativeCapability(); err == nil {
		t.Fatal("lost invalid permission")
	}
	if _, err = NewCapabilityBuilder("invalid").PermissionScoped("fs:allow-read-file", []any{make(chan int)}, nil).nativeCapability(); err == nil {
		t.Fatal("invalid scoped data was accepted")
	}
	if err := AddCapabilityFor(nil, RawCapability("{}")); err == nil {
		t.Fatal("missing owner")
	}
}

func TestRuntimeCapabilityWithoutDocumentPolicy(t *testing.T) {
	authority, err := ipc.NewRuntimeAuthority(map[string]acl.Manifest{}, &acl.Resolved{}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	a, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true, Authority: authority})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	h, err := AppHandleFor(a)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.AddCapability(nil); err == nil {
		t.Fatal("missing definition")
	}
	if err = h.AddCapability(RawCapability("not a capability")); err == nil {
		t.Fatal("invalid definition")
	}
	if err = h.AddCapability(RawCapability("identifier='reader'\nwindows=['main']\npermissions=[]")); err != nil {
		t.Fatal(err)
	}
	if err = AddCapabilityFor(h, NewCapabilityBuilder("inactive").Platforms([]CapabilityPlatform{}).Window("main")); err != nil {
		t.Fatal(err)
	}
}
