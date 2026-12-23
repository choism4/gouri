// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/plugin/new.rs.

package plugin

import (
	"fmt"
	"io"
	"os"
)

// NewOptions mirrors tauri_cli::plugin::new::Options.
type NewOptions struct {
	PluginName      string
	NoAPI           bool
	NoExample       bool
	Directory       *string
	Author          *string
	Android         bool
	IOS             bool
	Mobile          bool
	IOSFramework    PluginIosFramework
	GithubWorkflows bool
	Tauri           bool
	TauriPath       *string

	// Injectable execution context and I/O hooks.
	Cwd         string
	PromptInput PromptInputFunc
	Out         io.Writer
	Log         func(string)
}

func (o NewOptions) toInitOptions() InitOptions {
	name := o.PluginName
	dir := ""
	if o.Directory != nil {
		dir = *o.Directory
	}
	return InitOptions{
		PluginName:      &name,
		NoAPI:           o.NoAPI,
		NoExample:       o.NoExample,
		Directory:       dir,
		Author:          o.Author,
		Android:         o.Android,
		IOS:             o.IOS,
		Mobile:          o.Mobile,
		IOSFramework:    o.IOSFramework,
		GithubWorkflows: o.GithubWorkflows,
		Tauri:           o.Tauri,
		TauriPath:       o.TauriPath,
		PromptInput:     o.PromptInput,
		Out:             o.Out,
		Log:             o.Log,
	}
}

// New mirrors tauri_cli::plugin::new::command.
func New(options NewOptions) (InitResult, error) {
	cwd := options.Cwd
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return InitResult{}, fmt.Errorf("failed to get current directory: %w", err)
		}
	}
	var rawTarget string
	if options.Directory != nil {
		rawTarget = joinPath(cwd, *options.Directory)
	} else {
		rawTarget = joinPath(cwd, "tauri-plugin-"+options.PluginName)
	}
	target, err := resolvePathThroughOS(rawTarget)
	if err != nil {
		return InitResult{}, fmt.Errorf("failed to resolve crate directory %s: %w", rawTarget, err)
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return InitResult{}, fmt.Errorf("failed to create crate directory %s: %w", target, err)
	}
	options.Directory = &target
	return Init(options.toInitOptions())
}

// joinPath mirrors Rust's Path::join without cleaning intermediate components
// (so symlinks in middle segments resolve identically to upstream).
func joinPath(base, rel string) string {
	return rustPathJoin(base, rel)
}
