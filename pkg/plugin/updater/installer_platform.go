package updater

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
)

// WindowsInstallMode selects how the Windows installer UI behaves during an update,
// like tauri-plugin-updater's plugins.updater.windows.installMode.
type WindowsInstallMode string

const (
	// WindowsInstallPassive shows only a progress bar (NSIS /P, msiexec /passive). Default.
	WindowsInstallPassive WindowsInstallMode = "passive"
	// WindowsInstallBasicUI shows the basic installer UI and needs user interaction.
	WindowsInstallBasicUI WindowsInstallMode = "basicUi"
	// WindowsInstallQuiet shows nothing (NSIS /S, msiexec /quiet); MSI then needs an
	// already-elevated app or a per-user install.
	WindowsInstallQuiet WindowsInstallMode = "quiet"
)

// WindowsConfig matches tauri-plugin-updater's plugins.updater.windows.
type WindowsConfig struct {
	InstallMode WindowsInstallMode `json:"installMode,omitempty"`
	// InstallerArgs are appended to the NSIS or msiexec command line.
	InstallerArgs []string `json:"installerArgs,omitempty"`
}

// WithWindowsConfig sets the Windows install mode and extra installer arguments.
func WithWindowsConfig(cfg WindowsConfig) Option {
	return func(p *Plugin) {
		p.windows = cfg
	}
}

func (m WindowsInstallMode) validate() error {
	switch m {
	case "", WindowsInstallPassive, WindowsInstallBasicUI, WindowsInstallQuiet:
		return nil
	}
	return fmt.Errorf("unknown Windows installMode %q (want passive, basicUi or quiet)", string(m))
}

func (m WindowsInstallMode) msiexecArgs() []string {
	switch m {
	case WindowsInstallBasicUI:
		return []string{"/qb+"}
	case WindowsInstallQuiet:
		return []string{"/quiet"}
	default:
		return []string{"/passive"}
	}
}

func (m WindowsInstallMode) nsisArgs() []string {
	switch m {
	case WindowsInstallBasicUI:
		return nil
	case WindowsInstallQuiet:
		return []string{"/S"}
	default:
		return []string{"/P"}
	}
}

func (m WindowsInstallMode) nsisRestartArgs() []string {
	if m == WindowsInstallBasicUI {
		return nil
	}
	return []string{"/R"}
}

// nsisParameters builds the NSIS installer command line exactly as
// tauri-plugin-updater's updater_parameters does.
func nsisParameters(mode WindowsInstallMode, restart bool, currentArgs, installerArgs []string) string {
	args := append([]string{}, mode.nsisArgs()...)
	args = append(args, "/UPDATE")
	if restart {
		args = append(args, mode.nsisRestartArgs()...)
		args = append(args, "/ARGS")
		for _, a := range currentArgs {
			args = append(args, escapeNSISArg(a))
		}
	}
	args = append(args, installerArgs...)
	return strings.Join(args, " ")
}

// msiParameters builds the msiexec command line exactly as tauri-plugin-updater does.
func msiParameters(msiPath string, mode WindowsInstallMode, restart bool, currentArgs, installerArgs []string) string {
	args := []string{"/i", `"` + msiPath + `"`}
	args = append(args, mode.msiexecArgs()...)
	args = append(args, "/promptrestart")
	args = append(args, installerArgs...)
	if restart {
		escaped := make([]string, len(currentArgs))
		for i, a := range currentArgs {
			escaped[i] = escapeMSIProperty(a)
		}
		args = append(args, "AUTOLAUNCHAPP=True", `LAUNCHAPPARGS="`+strings.Join(escaped, " ")+`"`)
	}
	return strings.Join(args, " ")
}

// escapeNSISArg is tauri-plugin-updater's escape_nsis_current_exe_arg: Windows argv
// quoting, additionally quoting arguments containing "/" so NSIS does not read them as
// its own switches.
func escapeNSISArg(arg string) string {
	quote := arg == "" || strings.ContainsAny(arg, " \t/")
	var b strings.Builder
	if quote {
		b.WriteByte('"')
	}
	backslashes := 0
	for _, r := range arg {
		if r == '\\' {
			backslashes++
		} else {
			if r == '"' {
				b.WriteString(strings.Repeat(`\`, backslashes+1))
			}
			backslashes = 0
		}
		b.WriteRune(r)
	}
	if quote {
		b.WriteString(strings.Repeat(`\`, backslashes))
		b.WriteByte('"')
	}
	return b.String()
}

// escapeMSIProperty is tauri-plugin-updater's escape_msi_property_arg, for values
// placed inside LAUNCHAPPARGS="...".
func escapeMSIProperty(arg string) string {
	if arg == "" {
		return `""""`
	}
	if !strings.ContainsAny(arg, ` "`) {
		return arg
	}
	arg = strings.ReplaceAll(arg, `"`, `""""`)
	if strings.HasPrefix(arg, "-") {
		if k, v, ok := strings.Cut(arg, "="); ok {
			return k + `=""` + v + `""`
		}
	}
	return `""` + arg + `""`
}

type artifactKind int

const (
	artifactUnknown artifactKind = iota
	artifactExe
	artifactMSI
	artifactZip
	artifactGzip
	artifactELF
	artifactDeb
	artifactRPM
)

func (k artifactKind) String() string {
	return [...]string{"unknown", "exe", "msi", "zip", "gzip", "elf", "deb", "rpm"}[k]
}

// sniffArtifact identifies an update artifact by its magic bytes, the way
// tauri-plugin-updater (via the infer crate) tells installers apart.
func sniffArtifact(path string) (artifactKind, error) {
	f, err := os.Open(path)
	if err != nil {
		return artifactUnknown, err
	}
	defer f.Close()
	head := make([]byte, 21)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return artifactUnknown, err
	}
	return sniffBytes(head[:n]), nil
}

func sniffBytes(b []byte) artifactKind {
	switch {
	case bytes.HasPrefix(b, []byte("!<arch>\ndebian-binary")):
		return artifactDeb
	case bytes.HasPrefix(b, []byte{0xED, 0xAB, 0xEE, 0xDB}):
		return artifactRPM
	case bytes.HasPrefix(b, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}):
		return artifactMSI
	case bytes.HasPrefix(b, []byte("MZ")):
		return artifactExe
	case bytes.HasPrefix(b, []byte("PK\x03\x04")):
		return artifactZip
	case bytes.HasPrefix(b, []byte{0x1F, 0x8B}):
		return artifactGzip
	case bytes.HasPrefix(b, []byte("\x7fELF")):
		return artifactELF
	}
	return artifactUnknown
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
