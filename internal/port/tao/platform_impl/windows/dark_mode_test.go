package windows

import (
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
)

type themeFake struct {
	fakeUser32
	build    uint32
	light    uint32 // AppsUseLightTheme
	noKey    bool
	undoc    bool // ShouldAppsUseDarkMode
	contrast uint32
	noHC     bool
	onDef    func()
}

func (f *themeFake) GetWindowsBuildVersion() uint32           { return f.build }
func (f *themeFake) UxthemeAllowDarkModeForApp(v bool)        { f.log("AllowDarkModeForApp(%v)", v) }
func (f *themeFake) UxthemeSetPreferredAppMode(m int32)       { f.log("SetPreferredAppMode(%d)", m) }
func (f *themeFake) UxthemeRefreshImmersiveColorPolicyState() { f.log("Refresh") }
func (f *themeFake) UxthemeAllowDarkModeForWindow(h HWND, v bool) {
	f.log("AllowDarkModeForWindow(%#x,%v)", h, v)
}
func (f *themeFake) UxthemeShouldAppsUseDarkMode() bool { return f.undoc }
func (f *themeFake) DwmSetWindowAttributeBool(h HWND, a uint32, v bool) {
	f.log("Dwm(%#x,%d,%v)", h, a, v)
}
func (f *themeFake) RegGetCurrentUserDWORD(key, value string) (uint32, bool) {
	if key != `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize` || value != "AppsUseLightTheme" {
		return 0, false
	}
	return f.light, !f.noKey
}
func (f *themeFake) GetHighContrastFlags() (uint32, bool) { return f.contrast, !f.noHC }
func (f *themeFake) DefWindowProc(h HWND, msg uint32, w, _ uintptr) uintptr {
	f.log("DefWindowProc(%#x,%#x,%d)", h, msg, w)
	if f.onDef != nil {
		f.onDef()
	}
	return 0
}

func installThemeFake(t *testing.T, f *themeFake) *themeFake {
	old := sys
	sys = f
	winVersionOnce, winVersionBuild = sync.Once{}, 0
	t.Cleanup(func() { sys = old; winVersionOnce, winVersionBuild = sync.Once{}, 0 })
	return f
}

func TestAllowDarkMode(t *testing.T) {
	for _, tc := range []struct {
		build     uint32
		dark      bool
		app, wind []string
	}{
		{17762, true, nil, nil},
		{17763, true, []string{"AllowDarkModeForApp(true)", "Refresh"}, []string{"AllowDarkModeForWindow(0x5,true)"}},
		{18361, false, []string{"AllowDarkModeForApp(false)", "Refresh"}, []string{"AllowDarkModeForWindow(0x5,false)"}},
		{18362, true, []string{"SetPreferredAppMode(1)", "Refresh"}, []string{"AllowDarkModeForWindow(0x5,true)"}},
		{22621, false, []string{"SetPreferredAppMode(0)", "Refresh"}, []string{"AllowDarkModeForWindow(0x5,false)"}},
	} {
		f := installThemeFake(t, &themeFake{build: tc.build})
		AllowDarkModeForApp(tc.dark)
		wantCalls(t, "app", f.take(), tc.app...)
		AllowDarkModeForWindow(5, tc.dark)
		wantCalls(t, "window", f.take(), tc.wind...)
	}
}

func TestTryWindowTheme(t *testing.T) {
	light, dark := tao.ThemeLight, tao.ThemeDark
	for name, tc := range map[string]struct {
		f         themeFake
		preferred *tao.Theme
		want      tao.Theme
	}{
		"old Windows":              {themeFake{build: 17762}, &dark, light},
		"asked for dark":           {themeFake{build: 22621, light: 1}, &dark, dark},
		"asked for light":          {themeFake{build: 22621}, &light, light},
		"apps are dark":            {themeFake{build: 22621}, nil, dark},
		"apps are light":           {themeFake{build: 22621, light: 1, undoc: true}, nil, light},
		"no key, dark":             {themeFake{build: 22621, noKey: true, undoc: true}, nil, dark},
		"no key, light":            {themeFake{build: 22621, noKey: true}, nil, light},
		"high contrast":            {themeFake{build: 22621, contrast: 1}, nil, light},
		"high contrast off":        {themeFake{build: 22621, contrast: 2}, nil, dark},
		"high contrast unreadable": {themeFake{build: 22621, contrast: 1, noHC: true}, nil, dark},
		"high contrast, but asked": {themeFake{build: 22621, contrast: 1}, &dark, dark},
	} {
		t.Run(name, func(t *testing.T) {
			f := installThemeFake(t, &tc.f)
			if got := TryWindowTheme(5, tc.preferred, false); got != tc.want {
				t.Errorf("theme %v, want %v", got, tc.want)
			}
			if calls := f.take(); (len(calls) == 1) != (f.build >= 17763) {
				t.Errorf("calls %v", calls)
			}
		})
	}
}

func TestTitleBar(t *testing.T) {
	dark := tao.ThemeDark
	for _, tc := range []struct {
		build  uint32
		active HWND
		want   []string
	}{
		{18985, 0, []string{"Dwm(0x5,19,true)", "DefWindowProc(0x5,0x86,1)", "DefWindowProc(0x5,0x86,0)"}},
		{18986, 5, []string{"Dwm(0x5,20,true)", "DefWindowProc(0x5,0x86,0)", "DefWindowProc(0x5,0x86,1)"}},
	} {
		f := installThemeFake(t, &themeFake{build: tc.build})
		f.active = tc.active
		TryWindowTheme(5, &dark, true)
		wantCalls(t, "calls", f.take(), tc.want...)
		// A handler closes the window before, or during the first redraw.
		for n := 0; n <= 1; n++ {
			open := n > 0
			f.onDef = func() { open = false }
			tryWindowTheme(5, &dark, true, func() bool { return open })
			wantCalls(t, "closed", f.take(), tc.want[:n+1]...)
		}
	}
}
