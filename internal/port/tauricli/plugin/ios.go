// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/plugin/ios.rs.

package plugin

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/handlebars"
	"github.com/choism4/gouri/internal/port/heck"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/templates"
)

// IOSInitOptions mirrors tauri_cli::plugin::ios::InitOptions.
type IOSInitOptions struct {
	PluginName   *string
	OutDir       string
	IOSFramework PluginIosFramework

	// Injectable execution context and I/O hooks.
	Cwd string
	Out io.Writer
	Log func(string)
}

// IOSInit mirrors tauri_cli::plugin::ios::command (Commands::Init).
func IOSInit(options IOSInitOptions) error {
	var pluginName string
	if options.PluginName == nil {
		cwd := options.Cwd
		if cwd == "" {
			var err error
			cwd, err = os.Getwd()
			if err != nil {
				return fmt.Errorf("failed to get current directory: %w", err)
			}
		}
		inferred, err := InferPluginName(cwd)
		if err != nil {
			return err
		}
		pluginName = inferred
	} else {
		pluginName = *options.PluginName
	}

	outDir, err := resolveDirectory(options.OutDir, true)
	if err != nil {
		return fmt.Errorf("failed to resolve output directory %s: %w", options.OutDir, err)
	}
	if _, err := os.Lstat(filepath.Join(outDir, "ios")); err == nil {
		return fmt.Errorf("iOS folder already exists")
	} else if !os.IsNotExist(err) {
		return err
	}

	// Upstream ios.rs uses Handlebars::new() with default HTML escaping.
	hbs := handlebars.New()

	data := helpers.NewJsonMap()
	PluginNameData(data, pluginName)

	iosFolderName := "ios-spm"
	if options.IOSFramework == PluginIosFrameworkXcode {
		iosFolderName = "ios-xcode"
	}
	kebabName := heck.ToKebabCase(pluginName)

	pluginFS, err := fs.Sub(templates.Plugin, TemplateRoot)
	if err != nil {
		return fmt.Errorf("failed to open embedded plugin templates: %w", err)
	}

	var pending []*pendingFile
	err = helpers.RenderWithGenerator(hbs, data.Inner(), pluginFS, ".", outDir, func(relPath string) (io.WriteCloser, error) {
		relPath = path.Clean(relPath)
		parts := strings.Split(relPath, "/")
		if len(parts) >= 2 && parts[0] == iosFolderName {
			folderName := strings.ReplaceAll(parts[1], "{{ plugin_name }}", kebabName)
			newParts := append([]string{"ios", folderName}, parts[2:]...)
			dest := filepath.Join(outDir, filepath.FromSlash(path.Join(newParts...)))
			pf := &pendingFile{dest: dest, perm: 0o644, skipIfExists: false}
			pending = append(pending, pf)
			return pf, nil
		}
		return nil, nil
	})
	if err != nil {
		return err
	}
	if err := commitPendingFiles(pending); err != nil {
		return err
	}

	metadata, err := CratesMetadata()
	if err != nil {
		return err
	}
	buildFileBytes, err := fs.ReadFile(pluginFS, "build.rs")
	if err != nil {
		return fmt.Errorf("failed to read embedded build.rs: %w", err)
	}
	buildFile := string(buildFileBytes)
	builderName := heck.ToKebabCase(pluginName)
	bindingName := heck.ToSnakeCase(pluginName)

	cargoTOMLAddition := fmt.Sprintf("\n[build-dependencies]\ntauri-build = %q\n", metadata.TauriBuild)
	initFn := fmt.Sprintf(
		"\n#[cfg(target_os = \"ios\")]\n"+
			"tauri::ios_plugin_binding!(init_plugin_%s);\n\n"+
			"pub fn init<R: Runtime>() -> TauriPlugin<R> {\n"+
			"  Builder::new(%q)\n"+
			"    .setup(|app, api| {\n"+
			"      #[cfg(target_os = \"ios\")]\n"+
			"      api.register_ios_plugin(init_plugin_%s)?;\n"+
			"      Ok(())\n"+
			"    })\n"+
			"    .build()\n"+
			"}\n",
		bindingName, builderName, bindingName,
	)

	if options.Log != nil {
		options.Log("iOS project added")
	}
	if options.Out != nil {
		_, _ = fmt.Fprintf(options.Out, "You must add the following to the Cargo.toml file:\n%s\n", cargoTOMLAddition)
		_, _ = fmt.Fprintf(options.Out, "You must add the following code to the build.rs file:\n\n%s\n", buildFile)
		_, _ = fmt.Fprintf(options.Out, "Your plugin's init function under src/lib.rs must initialize the iOS plugin:\n%s\n", initFn)
	}
	return nil
}
