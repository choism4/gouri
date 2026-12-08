package updater

import "testing"

// Vectors from tauri-plugin-updater's it_escapes_correctly_for_nsis.
func TestEscapeNSISArgMatchesTauri(t *testing.T) {
	cases := map[string]string{
		"something":                    "something",
		"--flag":                       "--flag",
		"--empty=":                     "--empty=",
		"--arg=value":                  "--arg=value",
		"some space":                   `"some space"`,
		"--arg value":                  `"--arg value"`,
		"--arg=unwrapped space":        `"--arg=unwrapped space"`,
		`--arg="wrapped"`:              `--arg=\"wrapped\"`,
		`--arg="wrapped space"`:        `"--arg=\"wrapped space\""`,
		`--arg=midword"wrapped space"`: `"--arg=midword\"wrapped space\""`,
		"":                             `""`,
		`C:\dir with space\`:           `"C:\dir with space\\"`,
		"/flag":                        `"/flag"`,
	}
	for in, want := range cases {
		if got := escapeNSISArg(in); got != want {
			t.Errorf("escapeNSISArg(%q) = %q, want %q", in, got, want)
		}
	}
}

// Vectors from tauri-plugin-updater's it_escapes_correctly_for_msi.
func TestEscapeMSIPropertyMatchesTauri(t *testing.T) {
	cases := map[string]string{
		"something":                    "something",
		"--flag":                       "--flag",
		"--empty=":                     "--empty=",
		"--arg=value":                  "--arg=value",
		"some space":                   `""some space""`,
		"--arg value":                  `""--arg value""`,
		"--arg=unwrapped space":        `--arg=""unwrapped space""`,
		`--arg="wrapped"`:              `--arg=""""""wrapped""""""`,
		`--arg="wrapped space"`:        `--arg=""""""wrapped space""""""`,
		`--arg=midword"wrapped space"`: `--arg=""midword""""wrapped space""""""`,
		"":                             `""""`,
	}
	for in, want := range cases {
		if got := escapeMSIProperty(in); got != want {
			t.Errorf("escapeMSIProperty(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInstallerParametersMatchTauri(t *testing.T) {
	args := []string{"--flag", "some space"}
	for _, tc := range []struct {
		name string
		got  string
		want string
	}{
		{"nsis passive", nsisParameters("", true, args, nil), `/P /UPDATE /R /ARGS --flag "some space"`},
		{"nsis quiet", nsisParameters(WindowsInstallQuiet, true, nil, []string{"/D=x"}), `/S /UPDATE /R /ARGS /D=x`},
		{"nsis basicUi", nsisParameters(WindowsInstallBasicUI, true, args, nil), `/UPDATE /ARGS --flag "some space"`},
		{"nsis no restart", nsisParameters(WindowsInstallPassive, false, args, nil), `/P /UPDATE`},
		{"msi passive", msiParameters(`C:\t\a.msi`, "", true, args, nil), `/i "C:\t\a.msi" /passive /promptrestart AUTOLAUNCHAPP=True LAUNCHAPPARGS="--flag ""some space"""`},
		{"msi quiet", msiParameters(`a.msi`, WindowsInstallQuiet, false, args, []string{"X=1"}), `/i "a.msi" /quiet /promptrestart X=1`},
		{"msi basicUi", msiParameters(`a.msi`, WindowsInstallBasicUI, true, nil, nil), `/i "a.msi" /qb+ /promptrestart AUTOLAUNCHAPP=True LAUNCHAPPARGS=""`},
	} {
		if tc.got != tc.want {
			t.Errorf("%s:\n got  %s\n want %s", tc.name, tc.got, tc.want)
		}
	}
	if err := WindowsInstallMode("silent").validate(); err == nil {
		t.Error(`installMode "silent" accepted`)
	}
}

func TestSniffArtifact(t *testing.T) {
	cases := map[string]artifactKind{
		"MZ\x90\x00":                           artifactExe,
		"\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1rest": artifactMSI,
		"PK\x03\x04":                           artifactZip,
		"\x1f\x8b\x08":                         artifactGzip,
		"\x7fELF\x02\x01":                      artifactELF,
		"!<arch>\ndebian-binary   ":            artifactDeb,
		"!<arch>\nother":                       artifactUnknown,
		"\xED\xAB\xEE\xDB\x03":                 artifactRPM,
		"#!/bin/sh":                            artifactUnknown,
		"":                                     artifactUnknown,
	}
	for in, want := range cases {
		if got := sniffBytes([]byte(in)); got != want {
			t.Errorf("sniffBytes(%q) = %v, want %v", in, got, want)
		}
	}
}
