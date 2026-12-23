// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/plugin/android.rs.

package plugin

import (
	"errors"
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

// AndroidInitOptions mirrors tauri_cli::plugin::android::InitOptions.
type AndroidInitOptions struct {
	PluginName *string
	OutDir     string

	// Injectable execution context and I/O hooks.
	Cwd         string
	PromptInput PromptInputFunc
	Out         io.Writer
	Log         func(string)
}

// AndroidInit mirrors tauri_cli::plugin::android::command (Commands::Init).
func AndroidInit(options AndroidInitOptions) error {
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

	// Check an existing target before prompting, but don't create a missing
	// one until the user accepts. Creating parents can reveal an existing
	// android folder beyond a previously missing component and "..".
	outDir, err := androidTarget(options.OutDir, false)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	pluginID, err := PromptAndroidPackageID(pluginName, options.PromptInput)
	if err != nil {
		return err
	}
	if missing {
		outDir, err = androidTarget(options.OutDir, true)
		if err != nil {
			return err
		}
	}

	// Upstream android.rs uses Handlebars::new() with default HTML escaping.
	hbs := handlebars.New()

	data := helpers.NewJsonMap()
	PluginNameData(data, pluginName)
	data.Insert("android_package_id", pluginID)

	androidPkgPath := strings.ReplaceAll(pluginID, ".", "/")
	pluginFS, err := fs.Sub(templates.Plugin, TemplateRoot)
	if err != nil {
		return fmt.Errorf("failed to open embedded plugin templates: %w", err)
	}

	var pending []*pendingFile
	err = helpers.RenderWithGenerator(hbs, data.Inner(), pluginFS, ".", outDir, func(relPath string) (io.WriteCloser, error) {
		relPath = path.Clean(relPath)
		parts := strings.Split(relPath, "/")
		if len(parts) > 0 && parts[0] == "android" {
			dest, perm, ok := resolveAndroidOutPath(relPath, outDir, androidPkgPath)
			if !ok {
				return nil, nil
			}
			pf := &pendingFile{dest: dest, perm: perm, skipIfExists: true}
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

	cargoTOMLAddition := fmt.Sprintf("\n[build-dependencies]\ntauri-build = %q\n", metadata.TauriBuild)
	initFn := fmt.Sprintf(
		"\npub fn init<R: Runtime>() -> TauriPlugin<R> {\n"+
			"  Builder::new(%q)\n"+
			"    .setup(|app, api| {\n"+
			"      #[cfg(target_os = \"android\")]\n"+
			"      let handle = api.register_android_plugin(%q, \"ExamplePlugin\")?;\n"+
			"      Ok(())\n"+
			"    })\n"+
			"    .build()\n"+
			"}\n",
		builderName, pluginID,
	)

	if options.Log != nil {
		options.Log("Android project added")
	}
	if options.Out != nil {
		_, _ = fmt.Fprintf(options.Out, "You must add the following to the Cargo.toml file:\n%s\n", cargoTOMLAddition)
		_, _ = fmt.Fprintf(options.Out, "You must add the following code to the build.rs file:\n\n%s\n", buildFile)
		_, _ = fmt.Fprintf(options.Out, "Your plugin's init function under src/lib.rs must initialize the Android plugin:\n%s\n", initFn)
	}
	return nil
}

func androidTarget(path string, create bool) (string, error) {
	dir, err := resolveDirectory(path, create)
	if err != nil {
		return "", fmt.Errorf("failed to resolve output directory %s: %w", path, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "android")); err == nil {
		return "", fmt.Errorf("Android folder already exists")
	} else if !os.IsNotExist(err) {
		return "", err
	}
	return dir, nil
}
