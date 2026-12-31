package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// DoctorCheck describes one environment diagnostic check.
type DoctorCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // "ok", "warn", "fail"
	Detail  string `json:"detail"`
	Hint    string `json:"hint,omitempty"`
	Version string `json:"version,omitempty"`
}

// DoctorReport is the structured output of `gouri doctor`.
type DoctorReport struct {
	OS         string        `json:"os"`
	Arch       string        `json:"arch"`
	CLIVersion string        `json:"cliVersion"`
	OK         bool          `json:"ok"`
	Checks     []DoctorCheck `json:"checks"`
}

// RunDoctor executes the `gouri doctor` subcommand.
func RunDoctor(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)

	jsonOut := fs.Bool("json", false, "Emit structured JSON diagnostics to stdout")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: gouri doctor [--json]")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if len(fs.Args()) > 0 {
		return fmt.Errorf("unexpected extra arguments: %s", strings.Join(fs.Args(), " "))
	}

	report := collectDoctorReport()
	if *jsonOut {
		if err := encodeJSON(stdout, report); err != nil {
			return err
		}
		if !report.OK {
			return exitCodeError{code: 1, err: errors.New("doctor reported one or more failing checks")}
		}
		return nil
	}

	fmt.Fprintf(stdout, "Gouri Doctor (%s, %s/%s)\n\n", report.CLIVersion, report.OS, report.Arch)
	for _, c := range report.Checks {
		badge := "[OK]"
		switch c.Status {
		case "warn":
			badge = "[WARN]"
		case "fail":
			badge = "[FAIL]"
		}
		fmt.Fprintf(stdout, "  %-6s %-22s %s\n", badge, c.Name, c.Detail)
		if c.Hint != "" {
			fmt.Fprintf(stdout, "         hint: %s\n", c.Hint)
		}
	}
	fmt.Fprintln(stdout)
	if !report.OK {
		return exitCodeError{code: 1, err: errors.New("doctor reported one or more failing checks")}
	}
	fmt.Fprintln(stdout, "All required checks passed. Zero-Cgo desktop builds are ready.")
	return nil
}

func collectDoctorReport() DoctorReport {
	report := DoctorReport{
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		CLIVersion: cliVersion,
		OK:         true,
	}

	// 1. Go toolchain
	if path, err := exec.LookPath("go"); err != nil {
		report.Checks = append(report.Checks, DoctorCheck{
			Name:   "go",
			Status: "fail",
			Detail: "go binary not found in PATH",
			Hint:   "Install Go 1.25+ from https://go.dev/dl/",
		})
		report.OK = false
	} else {
		ver := firstLineCommand(path, "version")
		report.Checks = append(report.Checks, DoctorCheck{
			Name:    "go",
			Status:  "ok",
			Version: ver,
			Detail:  fmt.Sprintf("%s (%s)", ver, path),
		})
	}

	// 2. Shared GOCACHE
	gocache := firstLineCommand("go", "env", "GOCACHE")
	if gocache == "" || gocache == "off" {
		report.Checks = append(report.Checks, DoctorCheck{
			Name:   "gocache",
			Status: "warn",
			Detail: "GOCACHE is disabled or empty; parallel worktree speedups will be reduced",
			Hint:   "Set GOCACHE to a writable directory shared across worktrees",
		})
	} else {
		report.Checks = append(report.Checks, DoctorCheck{
			Name:   "gocache",
			Status: "ok",
			Detail: gocache,
		})
	}

	// 3. Zero-Cgo desktop readiness
	cgoEnv := strings.TrimSpace(os.Getenv("CGO_ENABLED"))
	detail := "desktop builds run with CGO_ENABLED=0 (no C compiler required)"
	if cgoEnv == "1" {
		detail = "CGO_ENABLED=1 in shell env (gouri build/dev automatically forces CGO_ENABLED=0)"
	}
	report.Checks = append(report.Checks, DoctorCheck{
		Name:   "zero-cgo",
		Status: "ok",
		Detail: detail,
	})

	// 4. Platform native WebView & packaging tools
	switch runtime.GOOS {
	case "darwin":
		report.Checks = append(report.Checks, DoctorCheck{
			Name:   "webview",
			Status: "ok",
			Detail: "macOS system WKWebView (AppKit via purego)",
		})
		report.Checks = append(report.Checks, optionalToolCheck("codesign", "codesign", "Optional: required only for signed macOS .app/.dmg release builds"))
		report.Checks = append(report.Checks, optionalToolCheck("hdiutil", "hdiutil", "Optional: required for .dmg packaging"))
		report.Checks = append(report.Checks, optionalToolCheck("xcrun", "xcrun", "Optional: required for Apple notarization (xcrun notarytool)"))
	case "windows":
		report.Checks = append(report.Checks, DoctorCheck{
			Name:   "webview",
			Status: "ok",
			Detail: "Windows WebView2 (pure-Go syscall COM vtables; runtime loaded dynamically)",
		})
		report.Checks = append(report.Checks, optionalToolCheck("nsis", "makensis", "Optional: install NSIS for .exe installers"))
		report.Checks = append(report.Checks, optionalToolCheck("wix", "wix", "Optional: install WiX Toolset for .msi installers"))
	case "linux":
		if _, err := exec.LookPath("pkg-config"); err == nil {
			if out, err := exec.Command("pkg-config", "--modversion", "webkit2gtk-4.1").Output(); err == nil {
				ver := strings.TrimSpace(string(out))
				report.Checks = append(report.Checks, DoctorCheck{
					Name:    "webview",
					Status:  "ok",
					Version: ver,
					Detail:  "WebKitGTK 4.1 (" + ver + ")",
				})
			} else {
				report.Checks = append(report.Checks, DoctorCheck{
					Name:   "webview",
					Status: "warn",
					Detail: "webkit2gtk-4.1 not found via pkg-config",
					Hint:   "Install libwebkit2gtk-4.1-0 (Ubuntu/Debian) or webkit2gtk4.1 (Fedora)",
				})
			}
		} else {
			report.Checks = append(report.Checks, DoctorCheck{
				Name:   "webview",
				Status: "warn",
				Detail: "pkg-config not found; unable to verify libwebkit2gtk-4.1 installation",
				Hint:   "Ensure libwebkit2gtk-4.1-0 is installed on the target system",
			})
		}
		report.Checks = append(report.Checks, optionalToolCheck("dpkg-deb", "dpkg-deb", "Optional: required for .deb packaging"))
		report.Checks = append(report.Checks, optionalToolCheck("appimagetool", "appimagetool", "Optional: required for .AppImage packaging"))
	}

	return report
}

func optionalToolCheck(name, bin, hint string) DoctorCheck {
	if p, err := exec.LookPath(bin); err == nil {
		return DoctorCheck{
			Name:   name,
			Status: "ok",
			Detail: p,
		}
	}
	return DoctorCheck{
		Name:   name,
		Status: "warn",
		Detail: bin + " not found in PATH",
		Hint:   hint,
	}
}

func firstLineCommand(bin string, args ...string) string {
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(line)
}
