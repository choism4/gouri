// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"unsafe"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
	"github.com/choism4/gouri/internal/port/muda"
)

// parseSpec reads an accelerator of testdata/accelerators.txt.
func parseSpec(spec string) (*muda.MenuAccelerator, error) {
	if key, ok := strings.CutPrefix(spec, "key:"); ok {
		a, err := muda.ParseKeyAcceleratorFor(key, muda.TargetOSWindows)
		return &muda.MenuAccelerator{Logical: &a}, err
	}
	a, err := muda.ParseAcceleratorFor(spec, muda.TargetOSWindows)
	return &muda.MenuAccelerator{Physical: &a}, err
}

// TestAcceleratorsMatchUpstream compares with what the unmodified crate gave on Windows with an
// American keyboard: the entry of the accelerator table, the text, and the error. The program in
// testdata/upstream has made the file.
func TestAcceleratorsMatchUpstream(t *testing.T) {
	s := newFakeSys(t)
	specs, err := os.ReadFile("testdata/accelerators.txt")
	must(t, err)
	upstream, err := os.ReadFile("testdata/accelerators-upstream.txt")
	must(t, err)
	want := strings.Split(strings.TrimRight(strings.ReplaceAll(string(upstream), "\r", ""), "\n"), "\n")
	n := 0
	for spec := range strings.Lines(string(specs)) {
		spec = strings.TrimRight(spec, "\r\n")
		got := spec + ": "
		accelerator, err := parseSpec(spec)
		var accel ACCEL
		if err == nil {
			accel, err = toAccel(s, accelerator, 0)
		}
		if err != nil {
			got += fmt.Sprintf("error: %v", err)
		} else {
			text := decodeWide(label("t", accelerator))
			got += fmt.Sprintf(`flags=%x key=%x "%s"`, accel.FVirt, accel.Key, strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\t", `\t`).Replace(text))
		}
		if got != want[n] {
			t.Errorf("%s\n got %s\nwant %s", spec, got, want[n])
		}
		n++
	}
	equal(t, "accelerators", n, len(want))
}

func TestCharacterThatNeedsAltGr(t *testing.T) {
	s := newFakeSys(t)
	a := muda.NewKeyAccelerator(kt.ModifiersShift, kt.KeyCharacter{Value: "ł"})
	accel, err := toAccel(s, &muda.MenuAccelerator{Logical: &a}, 5)
	must(t, err)
	equal(t, "ACCEL", accel, ACCEL{FVirt: FVIRTKEY | FSHIFT | FCONTROL | FALT, Key: VK_E, Cmd: 5})
}

func TestDebugModifiers(t *testing.T) {
	equal(t, "one", debugModifiers(kt.ModifiersMeta), "Modifiers(META)")
	equal(t, "two", debugModifiers(kt.ModifiersMeta|kt.ModifiersCapsLock), "Modifiers(CAPS_LOCK | META)")
}

func TestStructSizes(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the numbers are for 64 bits")
	}
	for name, c := range map[string][2]uintptr{
		"ACCEL":                {unsafe.Sizeof(ACCEL{}), 6},
		"MENUITEMINFOW":        {unsafe.Sizeof(MENUITEMINFOW{}), 80},
		"MENUINFO":             {unsafe.Sizeof(MENUINFO{}), 40},
		"MENUBARINFO":          {unsafe.Sizeof(MENUBARINFO{}), 48},
		"BITMAPINFOHEADER":     {unsafe.Sizeof(BITMAPINFOHEADER{}), 40},
		"BITMAPINFO":           {unsafe.Sizeof(BITMAPINFO{}), 44},
		"DRAWITEMSTRUCT":       {unsafe.Sizeof(DRAWITEMSTRUCT{}), 64},
		"HIGHCONTRASTA":        {unsafe.Sizeof(HIGHCONTRASTA{}), 16},
		"UAHMENU":              {unsafe.Sizeof(UAHMENU{}), 24},
		"UAHMENUITEMMETRICS":   {unsafe.Sizeof(UAHMENUITEMMETRICS{}), 48},
		"UAHMENUPOPUPMETRICS":  {unsafe.Sizeof(UAHMENUPOPUPMETRICS{}), 20},
		"UAHMENUITEM":          {unsafe.Sizeof(UAHMENUITEM{}), 72},
		"UAHDRAWMENUITEM":      {unsafe.Sizeof(UAHDRAWMENUITEM{}), 160},
		"MENUITEMINFOW text":   {unsafe.Offsetof(MENUITEMINFOW{}.DwTypeData), 56},
		"MENUITEMINFOW bitmap": {unsafe.Offsetof(MENUITEMINFOW{}.HbmpItem), 72},
		"MENUITEMINFOW menu":   {unsafe.Offsetof(MENUITEMINFOW{}.HSubMenu), 24},
		"MENUBARINFO menu":     {unsafe.Offsetof(MENUBARINFO{}.HMenu), 24},
		"DRAWITEMSTRUCT rect":  {unsafe.Offsetof(DRAWITEMSTRUCT{}.RcItem), 40},
		"UAHDRAWMENUITEM um":   {unsafe.Offsetof(UAHDRAWMENUITEM{}.Um), 64},
		"UAHDRAWMENUITEM umi":  {unsafe.Offsetof(UAHDRAWMENUITEM{}.Umi), 88},
	} {
		equal(t, name, c[0], c[1])
	}
}
