// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-cli 2.12.6, src/interface/mod.rs.
// Shapes only: Go project build, restart, and file watching (the counterpart
// to src/interface/rust.rs) are intentionally not implemented here.

package tauricli

import "context"

// ExitReason mirrors crate::interface::ExitReason.
type ExitReason uint8

const (
	// ExitReasonTriggeredKill indicates the process was killed manually.
	ExitReasonTriggeredKill ExitReason = iota
	// ExitReasonCompilationFailed indicates app compilation failed.
	ExitReasonCompilationFailed
	// ExitReasonNormalExit indicates a regular process exit.
	ExitReasonNormalExit
)

func (r ExitReason) String() string {
	switch r {
	case ExitReasonTriggeredKill:
		return "TriggeredKill"
	case ExitReasonCompilationFailed:
		return "CompilationFailed"
	case ExitReasonNormalExit:
		return "NormalExit"
	default:
		return "Unknown"
	}
}

// InterfaceOptions mirrors crate::interface::Options (re-exported from rust::Options).
type InterfaceOptions struct {
	Runner                 string
	Debug                  bool
	Target                 string
	Features               []string
	Args                   []string
	Config                 []string
	NoWatch                bool
	SkipStapling           bool
	AdditionalWatchFolders []string
}

// MobileOptions mirrors crate::interface::MobileOptions.
type MobileOptions struct {
	Debug                  bool
	Features               []string
	Args                   []string
	Config                 []string
	NoWatch                bool
	AdditionalWatchFolders []string
}

// WatcherOptions mirrors crate::interface::WatcherOptions.
type WatcherOptions struct {
	Config                 []string
	AdditionalWatchFolders []string
}

// DevProcess mirrors crate::interface::DevProcess.
type DevProcess interface {
	Kill() error
	Wait() (exitCode int, err error)
	ManuallyKilledProcess() bool
}

// AppSettings mirrors crate::interface::AppSettings.
type AppSettings interface {
	AppName() string
	LibName() string
	// TargetTriple returns the resolved target triple (--target, project config, or host triple).
	TargetTriple() string
	OutDir(opts InterfaceOptions, projectDir string) (string, error)
	AppBinaryPath(opts InterfaceOptions, projectDir string) (string, error)
}

// AppInterface mirrors crate::interface::AppInterface (type shape only).
type AppInterface interface {
	AppSettings() AppSettings
	Env() map[string]string
	BuildOptions(args *[]string, features *[]string, mobile bool)
	Build(opts InterfaceOptions, dirs Dirs) (string, error)
	MobileDev(ctx context.Context, cfg any, opts MobileOptions, dirs Dirs, run func(MobileOptions, any) (DevProcess, error)) error
	Watch(ctx context.Context, cfg any, opts WatcherOptions, dirs Dirs, run func(any) (DevProcess, error)) error
}
