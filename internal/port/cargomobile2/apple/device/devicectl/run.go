// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/device/devicectl/run.rs.
// All external commands go through util.Runner (never invokes xcrun, brew, or
// idevicesyslog directly).

package devicectl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/deps"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/handlebars"
)

// RunErrorKind tags RunError.
type RunErrorKind int

const (
	ErrRunCommandFailed RunErrorKind = iota
	ErrReadFailed
	ErrWriteFailed
	ErrInvalidDevicectlJSON
	ErrMissingInstalledApplication
)

// RunError mirrors cargo_mobile2::apple::device::devicectl::run::RunError.
type RunError struct {
	Kind    RunErrorKind
	Command string
	Path    string
	Cause   error
}

func (e *RunError) Error() string {
	switch e.Kind {
	case ErrRunCommandFailed:
		return fmt.Sprintf("failed to run %s: %v", e.Command, e.Cause)
	case ErrReadFailed:
		return fmt.Sprintf("failed to read %s: %v", e.Path, e.Cause)
	case ErrWriteFailed:
		return fmt.Sprintf("failed to write %s: %v", e.Path, e.Cause)
	case ErrInvalidDevicectlJSON:
		return fmt.Sprintf("`devicectl` returned an invalid JSON: %v", e.Cause)
	case ErrMissingInstalledApplication:
		return "`devicectl` did not return the installed application metadata"
	default:
		return "devicectl run error"
	}
}

func (e *RunError) Unwrap() error { return e.Cause }

func (e *RunError) Report() util.Report {
	switch e.Kind {
	case ErrRunCommandFailed:
		return util.ReportError(fmt.Sprintf("Failed to run %s", e.Command), e.Cause)
	case ErrReadFailed:
		return util.ReportError(fmt.Sprintf("Failed to read %s", e.Path), e.Cause)
	case ErrWriteFailed:
		return util.ReportError(fmt.Sprintf("Failed to write %s", e.Path), e.Cause)
	case ErrInvalidDevicectlJSON:
		return util.ReportError("Failed to read `devicectl` output", e.Cause)
	case ErrMissingInstalledApplication:
		return util.ReportError(
			"Failed to deploy application",
			"`devicectl` did not return the installed application metadata",
		)
	default:
		return util.ReportError("Failed to deploy application", e.Error())
	}
}

type installedApplication struct {
	BundleID string `json:"bundleID"`
}

type installResult struct {
	InstalledApplications []installedApplication `json:"installedApplications"`
}

type installOutput struct {
	Result *installResult `json:"result"`
}

// ParseInstallOutput extracts the first installed application bundle ID from
// devicectl install JSON output, matching serde strictness (requires non-null
// result, installedApplications, and non-null string bundleID; rejects duplicates).
func ParseInstallOutput(data []byte) (string, error) {
	if err := handlebars.ValidateSerdeJSONIgnoreOverflow(data); err != nil {
		return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: err}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: err}
	}
	if dl, ok := tok.(json.Delim); !ok || dl != '{' {
		return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: fmt.Errorf("expected object for devicectl install output")}
	}
	seenRoot := make(map[string]bool)
	hasResult := false
	var apps []string
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: err}
		}
		key, ok := kTok.(string)
		if !ok {
			return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: fmt.Errorf("expected string key")}
		}
		if key != "result" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: err}
			}
			continue
		}
		if seenRoot[key] {
			return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: fmt.Errorf("duplicate field `%s`", key)}
		}
		seenRoot[key] = true
		hasResult = true
		rTok, err := dec.Token()
		if err != nil {
			return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: err}
		}
		if dl, ok := rTok.(json.Delim); !ok || dl != '{' {
			return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: fmt.Errorf("expected object for `result`")}
		}
		seenRes := make(map[string]bool)
		hasApps := false
		for dec.More() {
			rkTok, err := dec.Token()
			if err != nil {
				return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: err}
			}
			rKey, ok := rkTok.(string)
			if !ok {
				return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: fmt.Errorf("expected string key in `result`")}
			}
			if rKey != "installedApplications" {
				var skip json.RawMessage
				if err := dec.Decode(&skip); err != nil {
					return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: err}
				}
				continue
			}
			if seenRes[rKey] {
				return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: fmt.Errorf("duplicate field `%s`", rKey)}
			}
			seenRes[rKey] = true
			hasApps = true
			aTok, err := dec.Token()
			if err != nil {
				return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: err}
			}
			if dl, ok := aTok.(json.Delim); !ok || dl != '[' {
				return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: fmt.Errorf("expected array for `installedApplications`")}
			}
			for dec.More() {
				bundleID, err := decodeStrictInstalledApp(dec)
				if err != nil {
					return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: err}
				}
				apps = append(apps, bundleID)
			}
			endArr, err := dec.Token()
			if err != nil {
				return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: err}
			}
			if dl, ok := endArr.(json.Delim); !ok || dl != ']' {
				return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: fmt.Errorf("expected end of `installedApplications` array")}
			}
		}
		endRes, err := dec.Token()
		if err != nil {
			return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: err}
		}
		if dl, ok := endRes.(json.Delim); !ok || dl != '}' {
			return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: fmt.Errorf("expected end of `result` object")}
		}
		if !hasApps {
			return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: fmt.Errorf("missing field `installedApplications`")}
		}
	}
	endObj, err := dec.Token()
	if err != nil {
		return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: err}
	}
	if dl, ok := endObj.(json.Delim); !ok || dl != '}' {
		return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: fmt.Errorf("expected end of object")}
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: fmt.Errorf("trailing data after JSON object")}
	}
	if !hasResult {
		return "", &RunError{Kind: ErrInvalidDevicectlJSON, Cause: fmt.Errorf("missing field `result`")}
	}
	if len(apps) == 0 {
		return "", &RunError{Kind: ErrMissingInstalledApplication}
	}
	return apps[0], nil
}

func decodeStrictInstalledApp(dec *json.Decoder) (string, error) {
	tok, err := dec.Token()
	if err != nil {
		return "", err
	}
	if dl, ok := tok.(json.Delim); !ok || dl != '{' {
		return "", fmt.Errorf("expected object for installed application")
	}
	seen := make(map[string]bool)
	var bundleID string
	hasBundleID := false
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return "", err
		}
		key, ok := kTok.(string)
		if !ok {
			return "", fmt.Errorf("expected string key")
		}
		if key == "bundleID" {
			if seen[key] {
				return "", fmt.Errorf("duplicate field `%s`", key)
			}
			seen[key] = true
			vTok, err := dec.Token()
			if err != nil {
				return "", err
			}
			s, ok := vTok.(string)
			if !ok {
				return "", fmt.Errorf("expected string for `bundleID`")
			}
			bundleID = s
			hasBundleID = true
		} else {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return "", err
			}
		}
	}
	endObj, err := dec.Token()
	if err != nil {
		return "", err
	}
	if dl, ok := endObj.(json.Delim); !ok || dl != '}' {
		return "", fmt.Errorf("expected end of installed application object")
	}
	if !hasBundleID {
		return "", fmt.Errorf("missing field `bundleID`")
	}
	return bundleID, nil
}

// Run mirrors devicectl::run using runner and os.TempDir(), waiting for completion.
func Run(runner util.Runner, goos string, cfg *config.Config, env *cm.Env, nonInteractive bool, id string, paired bool, noiseLevel cm.NoiseLevel, out io.Writer) error {
	h, err := RunWithTempDirHandle(runner, goos, cfg, env, nonInteractive, id, paired, noiseLevel, os.TempDir(), out)
	if err != nil {
		return err
	}
	if h != nil {
		if _, err := h.Wait(); err != nil {
			return &RunError{Kind: ErrRunCommandFailed, Command: "devicectl", Cause: err}
		}
	}
	return nil
}

// RunHandle mirrors devicectl::run returning the live handle of the final process.
func RunHandle(runner util.Runner, goos string, cfg *config.Config, env *cm.Env, nonInteractive bool, id string, paired bool, noiseLevel cm.NoiseLevel, out io.Writer) (*util.Handle, error) {
	return RunWithTempDirHandle(runner, goos, cfg, env, nonInteractive, id, paired, noiseLevel, os.TempDir(), out)
}

// RunWithTempDir mirrors devicectl::run using an explicit temp directory and waiting for completion.
func RunWithTempDir(runner util.Runner, goos string, cfg *config.Config, env *cm.Env, nonInteractive bool, id string, paired bool, noiseLevel cm.NoiseLevel, tempDir string, out io.Writer) error {
	h, err := RunWithTempDirHandle(runner, goos, cfg, env, nonInteractive, id, paired, noiseLevel, tempDir, out)
	if err != nil {
		return err
	}
	if h != nil {
		if _, err := h.Wait(); err != nil {
			return &RunError{Kind: ErrRunCommandFailed, Command: "devicectl", Cause: err}
		}
	}
	return nil
}

// RunWithTempDirHandle mirrors devicectl::run returning the live handle of the final process.
// Returns (nil, nil) only if runner does not implement util.Executor.
func RunWithTempDirHandle(runner util.Runner, goos string, cfg *config.Config, env *cm.Env, nonInteractive bool, id string, paired bool, noiseLevel cm.NoiseLevel, tempDir string, out io.Writer) (*util.Handle, error) {
	if !paired {
		if out != nil {
			_, _ = fmt.Fprintln(out, "Pairing with device...")
		}
		pairCmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "xcrun", "devicectl", "manage", "pair", "--device", id).DupStdio()
		if _, err := util.RunCommand(runner, pairCmd); err != nil {
			return nil, &RunError{Kind: ErrRunCommandFailed, Command: fmt.Sprintf("%s %v", pairCmd.Program, pairCmd.Args), Cause: err}
		}
	}

	if out != nil {
		_, _ = fmt.Fprintln(out, "Deploying app to device...")
	}

	appDir := filepath.Join(
		cfg.ExportDir(),
		fmt.Sprintf("%s_iOS.xcarchive", cfg.App().Name()),
		"Products", "Applications",
		fmt.Sprintf("%s.app", cfg.App().StylizedName()),
	)
	// Documented safety departure from upstream: creates a private subdirectory per invocation
	// and cleans it up on return instead of writing a shared fixed `deviceinstall.json` path.
	subDir, err := os.MkdirTemp(tempDir, "gouri-devicectl-*")
	if err != nil {
		return nil, &RunError{Kind: ErrWriteFailed, Path: tempDir, Cause: err}
	}
	defer func() { _ = os.RemoveAll(subDir) }()
	jsonOutputPath := filepath.Join(subDir, "deviceinstall.json")
	if err := os.WriteFile(jsonOutputPath, nil, 0o600); err != nil {
		return nil, &RunError{Kind: ErrWriteFailed, Path: jsonOutputPath, Cause: err}
	}

	installCmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "xcrun", "devicectl", "device", "install", "app", "--device", id, appDir, "--json-output", jsonOutputPath).DupStdio()
	installCmdStr := fmt.Sprintf("%s %v", installCmd.Program, installCmd.Args)
	if _, err := util.RunCommand(runner, installCmd); err != nil {
		return nil, &RunError{Kind: ErrRunCommandFailed, Command: installCmdStr, Cause: err}
	}

	installJSON, err := os.ReadFile(jsonOutputPath)
	if err != nil {
		return nil, &RunError{Kind: ErrReadFailed, Path: jsonOutputPath, Cause: err}
	}
	appID, err := ParseInstallOutput(installJSON)
	if err != nil {
		return nil, err
	}

	launchCmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "xcrun", "devicectl", "device", "process", "launch", "--device", id, appID).DupStdio()
	// Upstream quirk preserved: launcher_cmd errors report `installCmdStr` instead of `launchCmd`.
	exec, hasExec := runner.(util.Executor)
	if nonInteractive {
		if hasExec {
			h, err := exec.Start(launchCmd)
			if err != nil {
				return nil, &RunError{Kind: ErrRunCommandFailed, Command: installCmdStr, Cause: err}
			}
			return h, nil
		}
		if _, err := util.RunCommand(runner, launchCmd); err != nil {
			return nil, &RunError{Kind: ErrRunCommandFailed, Command: installCmdStr, Cause: err}
		}
		return nil, nil
	}

	if hasExec {
		h, err := exec.Start(launchCmd)
		if err != nil {
			return nil, &RunError{Kind: ErrRunCommandFailed, Command: installCmdStr, Cause: err}
		}
		if _, err := h.Wait(); err != nil {
			return nil, &RunError{Kind: ErrRunCommandFailed, Command: installCmdStr, Cause: err}
		}
	} else {
		if _, err := util.RunCommand(runner, launchCmd); err != nil {
			return nil, &RunError{Kind: ErrRunCommandFailed, Command: installCmdStr, Cause: err}
		}
	}

	appName := cfg.App().StylizedName()
	if _, err := deps.LibimobileDevicePackage.Install(runner, goos, false, deps.NewGemCache(runner)); err != nil {
		return nil, &RunError{Kind: ErrRunCommandFailed, Command: "`brew install libimobiledevice`", Cause: err}
	}

	logArgs := []string{"--process", appName}
	if !noiseLevel.Pedantic() {
		logArgs = append(logArgs, "--match", appName+"[")
	}
	logCmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "idevicesyslog", logArgs...).DupStdio()
	if hasExec {
		h, err := exec.Start(logCmd)
		if err != nil {
			return nil, &RunError{Kind: ErrRunCommandFailed, Command: fmt.Sprintf("%s %v", logCmd.Program, logCmd.Args), Cause: err}
		}
		return h, nil
	}
	if _, err := util.RunCommand(runner, logCmd); err != nil {
		return nil, &RunError{Kind: ErrRunCommandFailed, Command: fmt.Sprintf("%s %v", logCmd.Program, logCmd.Args), Cause: err}
	}
	return nil, nil
}
