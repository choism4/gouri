package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/choism4/gouri/pkg/migrate"
)

// RunMigrate executes the `gouri migrate` subcommand.
func RunMigrate(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)

	outDir := fs.String("out", "", "Output directory for generated Gouri files (defaults to <project-root>/gouri-backend)")
	pkgName := fs.String("pkg", "main", "Go package name for generated backend files")
	jsonOut := fs.Bool("json", false, "Emit structured JSON migration report to stdout")
	includeTests := fs.Bool("include-tests", false, "Include #[cfg(test)] blocks and test-only Rust files")
	compatDir := fs.String("compat-dir", "", "Destination directory for extracted @gouri-apps/tauri-compat (defaults to <project-root>/.gouri/tauri-compat or <out>/.gouri/tauri-compat)")
	noCompat := fs.Bool("no-compat", false, "Disable extraction of embedded @gouri-apps/tauri-compat")
	initMod := fs.Bool("init-mod", true, "Generate <out>/go.mod if it does not already exist")
	noInitMod := fs.Bool("no-init-mod", false, "Disable automatic <out>/go.mod generation")
	emitMain := fs.Bool("emit-main", true, "Generate bootable <out>/main.go (defaults to true when --pkg main)")
	noMain := fs.Bool("no-main", false, "Disable automatic <out>/main.go generation")
	gouriReplace := fs.String("gouri-replace", "", "Local path to gouri repository for replace directive in go.mod (overrides GOURI_REPO_PATH and built-in default)")
	installSkill := fs.Bool("install-skill", false, "Install the built-in tauri-to-gouri coding-agent skill into ~/.claude/skills and ~/.agents/skills")

	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: gouri migrate <path-to-src-tauri-or-project-root> [--out <dir>] [--pkg <name>] [--emit-main|--no-main] [--compat-dir <dir>] [--no-compat] [--init-mod|--no-init-mod] [--gouri-replace <path>] [--include-tests] [--install-skill] [--json]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Defaults emit a bootable package main backend at <project-root>/gouri-backend (next: `gouri dev --dir ./gouri-backend` or `gouri build --dir ./gouri-backend`).")
		fs.PrintDefaults()
	}

	reordered := reorderFlagsFirst(args, map[string]bool{
		"out":           true,
		"pkg":           true,
		"compat-dir":    true,
		"gouri-replace": true,
	})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	positional := fs.Args()
	if len(positional) == 0 {
		fs.Usage()
		return fmt.Errorf("missing target path (expected Tauri project root or src-tauri directory)")
	}
	if len(positional) > 1 {
		return fmt.Errorf("unexpected extra arguments: %s", strings.Join(positional[1:], " "))
	}

	replacePath, err := resolveGouriRepoReplace(*gouriReplace)
	if err != nil {
		return err
	}

	pkgSet := false
	emitMainSet := false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "pkg":
			pkgSet = true
		case "emit-main":
			emitMainSet = true
		}
	})

	resolvedPkg := *pkgName
	var emitMainOpt *bool
	if *noMain {
		v := false
		emitMainOpt = &v
	} else if emitMainSet {
		v := *emitMain
		emitMainOpt = &v
		if v && !pkgSet {
			resolvedPkg = "main"
		}
	}

	shouldInitMod := *initMod && !*noInitMod
	report, err := migrate.Run(migrate.Options{
		SourcePath:       positional[0],
		OutputDir:        *outDir,
		PackageName:      resolvedPkg,
		IncludeTests:     *includeTests,
		CompatDir:        *compatDir,
		NoCompat:         *noCompat,
		InitMod:          &shouldInitMod,
		GouriRepoReplace: replacePath,
		EmitMain:         emitMainOpt,
	})
	if err != nil {
		return err
	}

	if *installSkill {
		if _, err := migrate.InstallSkill(migrate.SkillInstallOptions{}); err != nil {
			return fmt.Errorf("install skill: %w", err)
		}
		installed := migrate.IsSkillInstalled("")
		report.SkillInstalled = len(installed) > 0
		report.SkillInstalledPaths = installed
	}

	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}

	printMigrateSummary(stdout, report)
	maybePrintStarHint(stdout, *jsonOut)
	return nil
}

func resolveGouriRepoReplace(flagVal string) (string, error) {
	if trimmed := strings.TrimSpace(flagVal); trimmed != "" {
		if resolved := migrate.ResolveGouriRepoReplace(trimmed); resolved != "" {
			return resolved, nil
		}
		return "", fmt.Errorf("--gouri-replace path %q does not exist or is not a directory", trimmed)
	}
	if envVal := strings.TrimSpace(os.Getenv("GOURI_REPO_PATH")); envVal != "" {
		return migrate.ResolveGouriRepoReplace(envVal), nil
	}
	return migrate.ResolveGouriRepoReplace(defaultGouriRepo), nil
}

func printMigrateSummary(w io.Writer, r migrate.Report) {
	fmt.Fprintf(w, "Gouri migration complete\n")
	fmt.Fprintf(w, "  Source:      %s\n", r.SrcTauriDir)
	fmt.Fprintf(w, "  Output:      %s\n", r.OutputDir)
	fmt.Fprintf(w, "  Package:     %s\n", r.PackageName)
	if slices.Contains(r.FilesWritten, filepath.Join(r.OutputDir, migrate.ProjectLinkName)) {
		fmt.Fprintln(w, "  Config:      gouri dev and gouri build read the original Tauri config and permissions on each build.")
	}
	if r.CompatDir != "" {
		fmt.Fprintf(w, "  Compat shim: %s\n", r.CompatDir)
	}
	if r.GoModPath != "" {
		fmt.Fprintf(w, "  go.mod:      %s\n", r.GoModPath+keptNote(r, r.GoModPath))
	}
	if r.MainGoPath != "" {
		fmt.Fprintf(w, "  main.go:     %s\n", r.MainGoPath+keptNote(r, r.MainGoPath))
	}
	if r.GouriRepoReplace != "" {
		fmt.Fprintf(w, "  Gouri repo:  %s\n", r.GouriRepoReplace)
	}
	fmt.Fprintf(w, "  Structs:     %d\n", len(r.Structs))
	fmt.Fprintf(w, "  Commands:    %d\n", len(r.Commands))
	fmt.Fprintf(w, "  Permissions: %d\n", len(r.Capabilities))

	if len(r.Capabilities) > 0 {
		fmt.Fprintln(w, "  Capability mappings (static, subject to registration and scope):")
		for _, c := range r.Capabilities {
			status := c.GouriPlugin
			if !c.Supported {
				status = "UNMAPPED (" + c.Note + ")"
			}
			fmt.Fprintf(w, "    - %s -> %s\n", c.Permission, status)
		}
	}

	if len(r.TauriPlugins) > 0 {
		fmt.Fprintf(w, "  Translated plugins of Tauri in main.go: %s\n", strings.Join(r.TauriPlugins, ", "))
		if modules := migrate.TranslatedPluginModules(r.TauriPlugins); len(modules) > 0 {
			fmt.Fprintf(w, "    Keep these npm packages, without an alias to tauri-compat: %s\n", strings.Join(modules, ", "))
		}
	}

	if len(r.Plugins) > 0 {
		fmt.Fprintf(w, "  Other plugins in main.go, for pages with tauri-compat: %s\n", strings.Join(r.Plugins, ", "))
	}

	if len(r.Warnings) > 0 {
		fmt.Fprintln(w, "  Warnings:")
		for _, warn := range r.Warnings {
			fmt.Fprintf(w, "    - %s\n", warn)
		}
	}

	fmt.Fprintln(w, "  Files written:")
	for _, f := range r.FilesWritten {
		fmt.Fprintf(w, "    - %s\n", f)
	}
	if len(r.FilesKept) > 0 {
		fmt.Fprintln(w, "  Files kept (they existed before and were not changed):")
		for _, f := range r.FilesKept {
			fmt.Fprintf(w, "    - %s\n", f)
		}
		if slices.Contains(r.FilesKept, r.GoModPath) {
			fmt.Fprintf(w, "    go.mod keeps its Gouri version. To raise it, run in the output folder: go get %s@%s\n", gouriModulePath, migrate.ProjectModuleVersion())
		}
		if slices.Contains(r.FilesKept, r.MainGoPath) {
			fmt.Fprintln(w, "    main.go does not get what new versions generate. For a new one, move it away, run gouri migrate again and bring your own changes back.")
		}
	}
	if r.MainGoPath != "" {
		dirHint := formatNextStepDir(r.SourcePath, r.OutputDir)
		fmt.Fprintln(w, "  Next steps:")
		fmt.Fprintf(w, "    - gouri dev --dir %s\n", dirHint)
		fmt.Fprintf(w, "    - gouri build --dir %s\n", dirHint)
	}

	sourceHint := r.SourcePath
	if strings.TrimSpace(sourceHint) == "" {
		sourceHint = "."
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  End-to-end migration (tauri-to-gouri coding-agent skill):")
	fmt.Fprintln(w, "    gouri migrate generated the deterministic scaffold in the output directory.")
	fmt.Fprintln(w, "    Keep the original @tauri-apps/api imports, translated plugin packages and frontend build settings.")
	fmt.Fprintln(w, "    Port the command bodies to Go and compare both backends using the same frontend and data.")
	if len(r.SkillInstalledPaths) > 0 {
		fmt.Fprintf(w, "    Skill installed: %s\n", strings.Join(r.SkillInstalledPaths, ", "))
		fmt.Fprintf(w, "    Run in your agent: /tauri-to-gouri %s\n", sourceHint)
	} else {
		fmt.Fprintln(w, "    1. Install the skill:   gouri skill install")
		fmt.Fprintf(w, "    2. Run in your agent:   /tauri-to-gouri %s\n", sourceHint)
	}
}

// keptNote marks a file that existed before the migration.
func keptNote(r migrate.Report, path string) string {
	if slices.Contains(r.FilesKept, path) {
		return " (kept, not changed)"
	}
	return ""
}

func formatNextStepDir(sourcePath, outputDir string) string {
	if sourcePath != "" && outputDir != "" {
		if rel, err := filepath.Rel(sourcePath, outputDir); err == nil && rel != "" && !strings.HasPrefix(rel, "..") {
			if rel == "." {
				return "."
			}
			return "./" + filepath.ToSlash(rel)
		}
	}
	if outputDir != "" {
		return outputDir
	}
	return "./gouri-backend"
}

// reorderFlagsFirst moves known flags before positional arguments so callers can pass
// `gouri migrate <path> --out <dir> --json` or `gouri migrate --out <dir> <path>`.
func reorderFlagsFirst(args []string, valueFlags map[string]bool) []string {
	var flagsPart []string
	var posPart []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			posPart = append(posPart, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && len(arg) > 1 {
			flagsPart = append(flagsPart, arg)
			name := strings.TrimLeft(arg, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				continue
			}
			if valueFlags[name] && i+1 < len(args) {
				i++
				flagsPart = append(flagsPart, args[i])
			}
			continue
		}
		posPart = append(posPart, arg)
	}

	return append(flagsPart, posPart...)
}
