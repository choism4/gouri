package desktopadapter

import (
	"fmt"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/pkg/ipc"
)

func dynamicTestPolicy(t *testing.T) (*policySlot, *ipc.Router, *ipc.IPCPolicy) {
	t.Helper()
	p, err := ipc.ParseTauriCapabilitiesFS(fstest.MapFS{"main.json": {Data: []byte(`{"identifier":"home","windows":["main"],"permissions":["core:window:allow-title"]}`)}}, ".")
	if err != nil {
		t.Fatal(err)
	}
	p.DisableIPCWindows = []string{"blocked"}
	a, _ := newSecurityTestApp(t, p, Settings{GOOS: "linux"})
	a.opts.IPC = func(b *tauri.Builder, c *tauri.Context, get func(string) (IPCAccess, error)) (*tauri.Builder, error) {
		return b, nil
	}
	a.phase = running
	authority, err := BuildRuntimeAuthority(p, "linux")
	if err != nil {
		t.Fatal(err)
	}
	router := ipc.NewRouter()
	router.SetPolicy(p)
	c := &tauri.Context{Authority: authority}
	if _, err = ConnectIPC(IPCOptions{Policy: p, CapabilityRouter: router})(nil, c, Application{}); err != nil {
		t.Fatal(err)
	}
	b := NewBindings(BindingOptions{})
	if _, err = b.Connect(nil, c, Application{}); err != nil {
		t.Fatal(err)
	}
	slot := c.DocumentPolicy.(*policySlot)
	a.ipc, a.authority = slot, authority
	slot.owner.Store(a)
	return slot, router, p
}

func TestRuntimeCapabilityPublication(t *testing.T) {
	slot, router, original := dynamicTestPolicy(t)
	a := slot.owner.Load()
	independent := ipc.NewRouter()
	independent.SetPolicy(original)
	const command = "plugin:window|set_title"
	const origin = "gouri://localhost"
	check := func(w string, want bool) {
		t.Helper()
		for _, p := range []*ipc.IPCPolicy{a.policy(), slot.current.Load().Policy, router.Policy(), slot.bindings.commands.Policy()} {
			if err := p.AuthorizeNative(w, origin, origin+"/", command); (err == nil) != want {
				t.Fatalf("%s: allow=%t, %v", w, want, err)
			}
		}
		entries := a.authority.ResolveAccess(command, w, w, port.LocalOrigin())
		if (entries != nil) != want {
			t.Fatalf("native lookup %s=%v", w, entries)
		}
	}
	check("main", false)
	file, err := port.RawRuntimeCapability(`{"identifier":"write","windows":["main"],"permissions":["core:window:allow-set-title"]}`).Build()
	if err != nil {
		t.Fatal(err)
	}
	if err = slot.AddCapability(file); err != nil {
		t.Fatal(err)
	}
	check("main", true)
	check("other", false)
	for _, p := range []*ipc.IPCPolicy{original, independent.Policy()} {
		if err = p.AuthorizeNative("main", origin, origin+"/", command); err == nil {
			t.Error("changed an independent policy")
		}
	}
	if err = router.Policy().AuthorizeNative("main", "https://example.org", "https://example.org/", command); err == nil {
		t.Fatal("unexpected remote permission")
	}
	if !a.policy().IsNativeWindowDisabled("blocked") {
		t.Fatal("lost disabled window")
	}
	prior := a.policy()
	invalid, err := port.RawRuntimeCapability(`[{"identifier":"extra","windows":["other"],"permissions":["core:window:allow-set-title"]},{"identifier":"invalid","permissions":["core:window:does-not-exist"]}]`).Build()
	if err != nil {
		t.Fatal(err)
	}
	if err = slot.AddCapability(invalid); err == nil || a.policy() != prior {
		t.Fatalf("invalid batch changed policy: %v", err)
	}
	check("other", false)
	if err = a.replacePolicy(original); err != nil {
		t.Fatal(err)
	}
	check("main", false)
	a.phase = stopping
	if err = slot.AddCapability(file); err == nil {
		t.Fatal("changed a stopped app")
	}
}

func TestRuntimeCapabilityConcurrentAdds(t *testing.T) {
	slot, router, _ := dynamicTestPolicy(t)
	a := slot.owner.Load()
	const n = 12
	var wg sync.WaitGroup
	for i := range n {
		key := fmt.Sprintf("reader-%d", i)
		b, err := port.NewCapabilityBuilder(key).Window(key).Platform(acl.TargetLinux).Permission("core:window:allow-inner-size")
		if err != nil {
			t.Fatal(err)
		}
		file, err := b.Build()
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := slot.AddCapability(file); err != nil {
				t.Error(err)
			}
			a.authority.HasAppManifest()
			_ = router.Policy().AuthorizeNative("main", "gouri://localhost", "gouri://localhost/", "plugin:window|title")
			a.authority.ResolveAccess("plugin:window|inner_size", key, key, port.LocalOrigin())
		}()
	}
	wg.Wait()
	if got := len(a.policy().Rules); got != n+1 {
		t.Fatalf("%d rules after %d additions", got, n)
	}
	for i := range n {
		key := fmt.Sprintf("reader-%d", i)
		if err := router.Policy().AuthorizeNative(key, "gouri://localhost", "gouri://localhost/", "plugin:window|inner_size"); err != nil {
			t.Error(err)
		}
	}
}
