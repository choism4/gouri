package core

import (
	"strings"
	"testing"
)

func TestParseConfigMobileDefaultsAndValidation(t *testing.T) {
	base := `"productName":"Demo","identifier":"io.example.demo"`

	t.Run("absent mobile stays nil", func(t *testing.T) {
		cfg, err := ParseConfig([]byte("{" + base + "}"))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Mobile != nil {
			t.Fatalf("Mobile = %+v, want nil", cfg.Mobile)
		}
	})

	t.Run("empty platform sections get defaults", func(t *testing.T) {
		cfg, err := ParseConfig([]byte("{" + base + `,"mobile":{"ios":{},"android":{}}}`))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Mobile.IOS.MinimumVersion != DefaultIOSMinimumVersion {
			t.Errorf("minimumVersion = %q, want %q", cfg.Mobile.IOS.MinimumVersion, DefaultIOSMinimumVersion)
		}
		if cfg.Mobile.Android.MinSDK != DefaultAndroidMinSDK || cfg.Mobile.Android.TargetSDK != DefaultAndroidTargetSDK {
			t.Errorf("sdk = %d/%d, want %d/%d", cfg.Mobile.Android.MinSDK, cfg.Mobile.Android.TargetSDK, DefaultAndroidMinSDK, DefaultAndroidTargetSDK)
		}
	})

	t.Run("explicit values are kept", func(t *testing.T) {
		cfg, err := ParseConfig([]byte("{" + base + `,"mobile":{"ios":{"minimumVersion":"16.4","developmentTeam":"ABCDE12345"},"android":{"minSdk":26,"targetSdk":34}}}`))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Mobile.IOS.MinimumVersion != "16.4" || cfg.Mobile.IOS.DevelopmentTeam != "ABCDE12345" {
			t.Errorf("ios = %+v", cfg.Mobile.IOS)
		}
		if cfg.Mobile.Android.MinSDK != 26 || cfg.Mobile.Android.TargetSDK != 34 {
			t.Errorf("android = %+v", cfg.Mobile.Android)
		}
	})

	for name, mobile := range map[string]string{
		"no platform":         `{}`,
		"bad minimumVersion":  `{"ios":{"minimumVersion":"fifteen"}}`,
		"bad developmentTeam": `{"ios":{"developmentTeam":"TEAM-1"}}`,
		"target below min":    `{"android":{"minSdk":30,"targetSdk":29}}`,
		"negative minSdk":     `{"android":{"minSdk":-1}}`,
		"unknown mobile key":  `{"windows":{}}`,
		"unknown ios key":     `{"ios":{"bundleId":"io.example.demo"}}`,
		"unknown android key": `{"android":{"compileSdk":35}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseConfig([]byte("{" + base + `,"mobile":` + mobile + "}"))
			if err == nil {
				t.Fatalf("expected error for mobile=%s", mobile)
			}
			if !strings.Contains(err.Error(), "mobile") {
				t.Fatalf("error should mention mobile, got: %v", err)
			}
		})
	}
}
