//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"encoding/json"
	"github.com/choism4/gouri/internal/port/tauripluginos"
	"regexp"
	"runtime"
	"testing"
)

func TestOSManagerValues(t *testing.T) {
	script := tauripluginos.Init().InitializationScript.Script
	for key, got := range map[string]string{"platform": OSPlatform(), "os_type": string(OSType()), "family": OSFamily(), "arch": OSArch(), "version": OSVersion(), "exe_extension": OSExeExtension()} {
		m := regexp.MustCompile(`(?m)^    ` + key + `: (".*?"),?$`).FindStringSubmatch(script)
		var want string
		if len(m) != 2 || json.Unmarshal([]byte(m[1]), &want) != nil || want != got {
			t.Errorf("desktop %s %q differs from page %q", key, got, want)
		}
	}
	if OSType() != map[string]OperatingSystem{"darwin": OSMacOS, "windows": OSWindows, "linux": OSLinux}[runtime.GOOS] {
		t.Error("unexpected OS type")
	}
	if OSHostname() == "" {
		t.Error("no host name")
	}
	if runtime.GOOS == "linux" {
		t.Setenv("LANGUAGE", "ko_KR.UTF-8:en_US")
		a := OSLocale()
		if a == nil || *a != "ko-KR" {
			t.Fatal("LANGUAGE value not mapped")
		}
		*a = "other"
		if b := OSLocale(); b == nil || *b != "ko-KR" {
			t.Fatal("locale snapshot changed")
		}
		for _, k := range []string{"LANGUAGE", "LC_ALL", "LC_MESSAGES", "LANG"} {
			t.Setenv(k, "")
		}
		if OSLocale() != nil {
			t.Fatal("expected None without locale variables")
		}
	}
}
