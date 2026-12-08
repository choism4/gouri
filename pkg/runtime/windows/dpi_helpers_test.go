package windows

import (
	"strings"
	"testing"
)

func TestLogicalPhysicalConversionRoundTrips(t *testing.T) {
	cases := []struct {
		logical  int
		dpi      uint32
		physical int
	}{
		{800, 96, 800},
		{800, 0, 800},
		{800, 120, 1000},
		{800, 144, 1200},
		{801, 144, 1202}, // 1201.5 rounds half away from zero
		{600, 192, 1200},
		{-100, 144, -150},
	}
	for _, c := range cases {
		if got := LogicalToPhysical(c.logical, c.dpi); got != c.physical {
			t.Errorf("LogicalToPhysical(%d, %d) = %d, want %d", c.logical, c.dpi, got, c.physical)
		}
		if c.dpi != 0 && c.logical != 801 {
			if got := PhysicalToLogical(c.physical, c.dpi); got != c.logical {
				t.Errorf("PhysicalToLogical(%d, %d) = %d, want %d", c.physical, c.dpi, got, c.logical)
			}
		}
	}
}

func TestParseWMDPIChangedUsesLowWord(t *testing.T) {
	if got := ParseWMDPIChanged(uintptr(144<<16 | 144)); got != 144 {
		t.Fatalf("ParseWMDPIChanged = %d, want 144", got)
	}
}

func TestMakePointsLParamPacksSignedWords(t *testing.T) {
	if got := MakePointsLParam(10, 20); got != uintptr(20<<16|10) {
		t.Fatalf("MakePointsLParam(10,20) = %#x", got)
	}
	// Negative coordinates on monitors left of / above the primary must survive as
	// signed 16-bit values (GET_X_LPARAM sign-extends).
	got := MakePointsLParam(-5, -7)
	if x, y := int16(uint16(got)), int16(uint16(got>>16)); x != -5 || y != -7 {
		t.Fatalf("MakePointsLParam(-5,-7) decodes to (%d,%d)", x, y)
	}
}

func TestDefaultWebView2BrowserArgumentsMatchUpstreamWorkarounds(t *testing.T) {
	for _, want := range []string{"msWebOOUI", "msPdfOOUI", "msSmartScreenProtection", "--autoplay-policy=no-user-gesture-required"} {
		if !strings.Contains(DefaultWebView2BrowserArguments, want) {
			t.Errorf("DefaultWebView2BrowserArguments missing %q: %s", want, DefaultWebView2BrowserArguments)
		}
	}
	if strings.Count(DefaultWebView2BrowserArguments, "--disable-features=") != 1 {
		t.Errorf("Chromium honours only one --disable-features switch: %s", DefaultWebView2BrowserArguments)
	}
}
