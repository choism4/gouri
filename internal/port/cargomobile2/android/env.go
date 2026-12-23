// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/env.rs.

package android

import (
	"fmt"
	"log/slog"
	"os"
	"runtime"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/doctor/section"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// EnvErrorKind tags EnvError.
type EnvErrorKind int

const (
	EnvErrCoreEnv EnvErrorKind = iota
	EnvErrAndroidHomeNotSet
	EnvErrAndroidHomeNotADir
	EnvErrNDKEnv
)

// EnvError mirrors cargo_mobile2::android::env::Error.
type EnvError struct {
	Kind EnvErrorKind
	Err  error
}

func (e *EnvError) Error() string {
	switch e.Kind {
	case EnvErrCoreEnv:
		return e.Err.Error()
	case EnvErrAndroidHomeNotSet:
		return fmt.Sprintf("Have you installed the Android SDK? The `ANDROID_HOME` environment variable isn't set, and is required: %v", e.Err)
	case EnvErrAndroidHomeNotADir:
		return "Have you installed the Android SDK? The `ANDROID_HOME` environment variable is set, but doesn't point to an existing directory."
	default:
		return e.Err.Error()
	}
}

func (e *EnvError) Unwrap() error { return e.Err }

func (e *EnvError) Report() util.Report {
	switch e.Kind {
	case EnvErrCoreEnv:
		if r, ok := e.Err.(util.Reportable); ok {
			return r.Report()
		}
	case EnvErrNDKEnv:
		if r, ok := e.Err.(util.Reportable); ok {
			return r.Report()
		}
	}
	return util.ReportError("Failed to initialize Android environment", e)
}

// SDKOrNDKIssue mirrors android::env::Error::sdk_or_ndk_issue.
func (e *EnvError) SDKOrNDKIssue() bool {
	return e.Kind != EnvErrCoreEnv
}

// Env mirrors cargo_mobile2::android::env::Env.
type Env struct {
	Base        *cm.Env
	androidHome string
	NDK         *NDKEnv
	goos        string
	readVer     func(path string) (Revision, error)
}

// NewEnv mirrors android::env::Env::new.
func NewEnv() (*Env, error) {
	base, err := cm.NewEnv()
	if err != nil {
		return nil, &EnvError{Kind: EnvErrCoreEnv, Err: err}
	}
	return FromEnv(base)
}

// FromEnv mirrors android::env::Env::from_env.
func FromEnv(base *cm.Env) (*Env, error) {
	return FromEnvWith(base, os.LookupEnv, defaultIsDir, defaultIsFile, defaultReadVersion, runtime.GOOS, runtime.GOARCH)
}

// FromEnvWith mirrors android::env::Env::from_env with injectable lookup/filesystem/OS.
func FromEnvWith(
	base *cm.Env,
	envLookup func(string) (string, bool),
	isDir func(string) bool,
	isFile func(string) bool,
	readVer func(string) (Revision, error),
	goos, goarch string,
) (*Env, error) {
	if isDir == nil {
		isDir = defaultIsDir
	}
	if readVer == nil {
		readVer = defaultReadVersion
	}

	var androidHome string
	var homeErr error
	if val, ok := envLookup("ANDROID_HOME"); !ok {
		homeErr = &EnvError{Kind: EnvErrAndroidHomeNotSet, Err: fmt.Errorf("environment variable not found")}
	} else if !isDir(val) {
		homeErr = &EnvError{Kind: EnvErrAndroidHomeNotADir}
	} else {
		androidHome = val
	}

	if homeErr != nil {
		if sdkRoot, ok := envLookup("ANDROID_SDK_ROOT"); ok && isDir(sdkRoot) {
			slog.Warn("cargo-mobile2: `ANDROID_HOME` isn't set; falling back to `ANDROID_SDK_ROOT`, which is deprecated")
			androidHome = sdkRoot
			homeErr = nil
		}
	}
	if homeErr != nil {
		return nil, homeErr
	}

	ndkEnv, err := NewNDKEnvFrom(envLookup, isDir, isFile, readVer, goos, goarch)
	if err != nil {
		return nil, &EnvError{Kind: EnvErrNDKEnv, Err: err}
	}

	return &Env{
		Base:        base,
		androidHome: androidHome,
		NDK:         ndkEnv,
		goos:        goos,
		readVer:     readVer,
	}, nil
}

// Path mirrors android::env::Env::path.
func (e *Env) Path() string { return e.Base.Path() }

// AndroidHome mirrors android::env::Env::android_home.
func (e *Env) AndroidHome() string { return e.androidHome }

// PlatformToolsPath mirrors android::env::Env::platform_tools_path.
func (e *Env) PlatformToolsPath() string {
	return util.PrefixPathForOS(e.androidHome, "platform-tools", e.goos)
}

// SDKVersion mirrors android::env::Env::sdk_version.
func (e *Env) SDKVersion() (Revision, error) {
	return e.readVer(util.PrefixPathForOS(e.PlatformToolsPath(), "source.properties", e.goos))
}

// ExplicitEnv implements cargomobile2.ExplicitEnv.
func (e *Env) ExplicitEnv() map[string]string {
	envs := e.Base.ExplicitEnv()
	envs["ANDROID_HOME"] = e.androidHome
	envs["NDK_HOME"] = e.NDK.Home()
	return envs
}

var _ cm.ExplicitEnv = (*Env)(nil)

// DoctorAndroidStatus adapts an Env (or init error) into doctor/section.AndroidStatus.
func DoctorAndroidStatus(env *Env, envErr error) section.AndroidStatus {
	if envErr != nil || env == nil {
		return section.AndroidStatus{EnvErr: envErr}
	}
	status := section.AndroidStatus{
		AndroidHome: env.AndroidHome(),
		NDKHome:     env.NDK.Home(),
	}
	if rev, err := env.SDKVersion(); err != nil {
		status.SDKErr = err
	} else {
		status.SDKVersion = rev.String()
	}
	if rev, err := env.NDK.Version(); err != nil {
		status.NDKErr = err
	} else {
		status.NDKVersion = rev.String()
	}
	return status
}
