package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// MobileInitReport describes what `gouri mobile init` scaffolded.
type MobileInitReport struct {
	Dir           string   `json:"dir"`
	Platforms     []string `json:"platforms"`
	ConfigPath    string   `json:"configPath"`
	ConfigUpdated bool     `json:"configUpdated"`
	FilesWritten  []string `json:"filesWritten"`
}

// mobilePlatforms is the canonical platform order used in reports and config.
var mobilePlatforms = []string{"ios", "android"}

// RunMobile executes the `gouri mobile` subcommand.
func RunMobile(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printMobileUsage(stdout)
		return nil
	}
	switch args[0] {
	case "init":
		return runMobileInit(args[1:], stdout, stderr)
	}
	printMobileUsage(stderr)
	return fmt.Errorf("unknown mobile subcommand %q", args[0])
}

func printMobileUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  gouri mobile init [ios|android|both] [--dir <path>] [--force] [--json]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Scaffold mobile targets under mobile/ios and/or mobile/android in a Gouri")
	fmt.Fprintln(w, "project (a directory containing gouri.conf.json) and record them in the")
	fmt.Fprintln(w, "\"mobile\" section of gouri.conf.json. The platform defaults to both.")
	fmt.Fprintln(w, "Existing scaffolds or config sections abort the command unless --force")
	fmt.Fprintln(w, "is passed; --force overwrites scaffold files but keeps existing")
	fmt.Fprintln(w, "mobile.* config values.")
}

// parseMobilePlatforms resolves the optional platform argument to the list of
// platforms to scaffold, in canonical order.
func parseMobilePlatforms(arg string) ([]string, error) {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "", "both", "all":
		return append([]string(nil), mobilePlatforms...), nil
	case "ios":
		return []string{"ios"}, nil
	case "android":
		return []string{"android"}, nil
	default:
		return nil, fmt.Errorf("unknown mobile platform %q (valid: ios, android, both)", arg)
	}
}

func runMobileInit(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("mobile init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "Project directory containing gouri.conf.json")
	force := fs.Bool("force", false, "Overwrite existing scaffold files (existing mobile.* config values are kept)")
	jsonOut := fs.Bool("json", false, "Emit structured JSON summary to stdout")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: gouri mobile init [ios|android|both] [--dir <path>] [--force] [--json]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(reorderFlagsFirst(args, map[string]bool{"dir": true})); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 1 {
		return fmt.Errorf("unexpected extra arguments: %s", strings.Join(fs.Args()[1:], " "))
	}
	platformArg := ""
	if fs.NArg() == 1 {
		platformArg = fs.Arg(0)
	}
	platforms, err := parseMobilePlatforms(platformArg)
	if err != nil {
		fs.Usage()
		return err
	}

	absDir, err := filepath.Abs(strings.TrimSpace(*dir))
	if err != nil {
		return fmt.Errorf("resolve project dir: %w", err)
	}
	report, err := scaffoldMobile(absDir, platforms, *force)
	if err != nil {
		return err
	}

	if *jsonOut {
		return encodeJSON(stdout, report)
	}
	fmt.Fprintf(stdout, "Initialized Gouri mobile target(s): %s\n", strings.Join(report.Platforms, ", "))
	fmt.Fprintf(stdout, "  Directory: %s\n", report.Dir)
	if report.ConfigUpdated {
		fmt.Fprintf(stdout, "  Config:    %s (mobile section updated)\n", report.ConfigPath)
	} else {
		fmt.Fprintf(stdout, "  Config:    %s (mobile section already up to date)\n", report.ConfigPath)
	}
	fmt.Fprintln(stdout, "  Files:")
	for _, f := range report.FilesWritten {
		fmt.Fprintf(stdout, "    - %s\n", f)
	}
	fmt.Fprintln(stdout, "  Note: scaffolded files are stubs until the platform templates land.")
	maybePrintStarHint(stdout, *jsonOut)
	return nil
}

// scaffoldMobile writes the scaffold for platforms into the project at dir and
// merges the mobile section into its gouri.conf.json. Without force it aborts
// before writing anything when a requested platform is already scaffolded or
// already declared in the config. On any write failure it rolls back the
// files it created or overwrote.
func scaffoldMobile(dir string, platforms []string, force bool) (MobileInitReport, error) {
	report := MobileInitReport{Dir: dir, Platforms: platforms}

	info, err := os.Stat(dir)
	if err != nil {
		return report, fmt.Errorf("project directory %q: %w", dir, err)
	}
	if !info.IsDir() {
		return report, fmt.Errorf("project directory %q is not a directory", dir)
	}

	configPath := filepath.Join(dir, core.ConfigFileName)
	report.ConfigPath = configPath
	configData, err := os.ReadFile(configPath)
	if errors.Is(err, fs.ErrNotExist) {
		return report, fmt.Errorf("no %s in %s; run `gouri init` first or pass --dir <project>", core.ConfigFileName, dir)
	}
	if err != nil {
		return report, fmt.Errorf("read %s: %w", configPath, err)
	}
	cfg, err := core.ParseConfig(configData)
	if err != nil {
		return report, fmt.Errorf("%s: %w", configPath, err)
	}

	data := mobileTemplateData{
		ProductName:    cfg.ProductName,
		Identifier:     cfg.Identifier,
		Version:        cfg.Version,
		AndroidPackage: strings.ReplaceAll(cfg.Identifier, "-", "_"),
	}
	data.AndroidPackagePath = strings.ReplaceAll(data.AndroidPackage, ".", "/")

	// Plan every file up front so conflicts abort before anything is written.
	type plannedFile struct {
		absPath string
		body    string
	}
	var planned []plannedFile
	var conflicts []string
	for _, platform := range platforms {
		platformDir := filepath.Join(dir, "mobile", platform)
		if st, err := os.Stat(platformDir); err == nil && !st.IsDir() {
			conflicts = append(conflicts, platformDir+" exists and is not a directory")
		}
		if mobileConfigHas(cfg.Mobile, platform) {
			conflicts = append(conflicts, fmt.Sprintf("%s already declares mobile.%s", configPath, platform))
		}
		for _, tmpl := range mobileTemplates[platform] {
			rel := renderMobileTemplate(tmpl.RelPath, data)
			absPath := filepath.Join(dir, filepath.FromSlash(rel))
			if _, err := os.Stat(absPath); err == nil {
				conflicts = append(conflicts, absPath+" already exists")
			}
			planned = append(planned, plannedFile{absPath: absPath, body: renderMobileTemplate(tmpl.Body, data)})
		}
	}
	if len(conflicts) > 0 && !force {
		sort.Strings(conflicts)
		return report, fmt.Errorf("mobile init aborted, nothing written:\n  - %s\npass --force to overwrite scaffold files (existing mobile.* config values are kept)", strings.Join(conflicts, "\n  - "))
	}
	// A non-directory in the way cannot be fixed by --force.
	for _, platform := range platforms {
		platformDir := filepath.Join(dir, "mobile", platform)
		if st, err := os.Stat(platformDir); err == nil && !st.IsDir() {
			return report, fmt.Errorf("mobile init aborted, nothing written: %s exists and is not a directory", platformDir)
		}
	}

	// Merge the config in memory first and validate the result, so a bad
	// merge never leaves scaffold files behind.
	mergedMobile := mergeMobileConfig(cfg.Mobile, platforms)
	mergedConfig, configChanged, err := mergeMobileConfigJSON(configData, mergedMobile)
	if err != nil {
		return report, fmt.Errorf("merge mobile section into %s: %w", configPath, err)
	}
	if _, err := core.ParseConfig(mergedConfig); err != nil {
		return report, fmt.Errorf("merged %s would be invalid: %w", configPath, err)
	}
	report.ConfigUpdated = configChanged

	// Write scaffold files, remembering how to undo each one.
	type undoStep struct {
		path    string
		backup  []byte // nil means the file did not exist before
		existed bool
	}
	var undo []undoStep
	rollback := func() {
		for i := len(undo) - 1; i >= 0; i-- {
			step := undo[i]
			if step.existed {
				_ = os.WriteFile(step.path, step.backup, 0o644)
			} else {
				_ = os.Remove(step.path)
			}
		}
	}
	for _, file := range planned {
		if err := os.MkdirAll(filepath.Dir(file.absPath), 0o755); err != nil {
			rollback()
			return report, fmt.Errorf("create %s: %w", filepath.Dir(file.absPath), err)
		}
		step := undoStep{path: file.absPath}
		if existing, err := os.ReadFile(file.absPath); err == nil {
			step.existed = true
			step.backup = existing
		} else if !errors.Is(err, fs.ErrNotExist) {
			rollback()
			return report, fmt.Errorf("read %s: %w", file.absPath, err)
		}
		flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
		if !force {
			flags = os.O_WRONLY | os.O_CREATE | os.O_EXCL
		}
		f, err := os.OpenFile(file.absPath, flags, 0o644)
		if err != nil {
			rollback()
			return report, fmt.Errorf("write %s: %w", file.absPath, err)
		}
		_, writeErr := f.WriteString(file.body)
		closeErr := f.Close()
		if writeErr != nil || closeErr != nil {
			// The file may be partially written; record it so rollback
			// restores or removes it.
			undo = append(undo, step)
			rollback()
			if writeErr != nil {
				return report, fmt.Errorf("write %s: %w", file.absPath, writeErr)
			}
			return report, fmt.Errorf("write %s: %w", file.absPath, closeErr)
		}
		undo = append(undo, step)
		report.FilesWritten = append(report.FilesWritten, file.absPath)
	}

	// Config goes last: until it lands, the project does not claim the
	// mobile targets exist.
	if configChanged {
		if err := os.WriteFile(configPath, mergedConfig, 0o644); err != nil {
			rollback()
			return report, fmt.Errorf("write %s: %w", configPath, err)
		}
	}
	return report, nil
}

func mobileConfigHas(m *core.MobileConfig, platform string) bool {
	if m == nil {
		return false
	}
	switch platform {
	case "ios":
		return m.IOS != nil
	case "android":
		return m.Android != nil
	}
	return false
}

// mergeMobileConfig returns existing with default sections added for any
// requested platform it does not declare yet. Existing values are kept.
func mergeMobileConfig(existing *core.MobileConfig, platforms []string) *core.MobileConfig {
	merged := &core.MobileConfig{}
	if existing != nil {
		if existing.IOS != nil {
			ios := *existing.IOS
			merged.IOS = &ios
		}
		if existing.Android != nil {
			android := *existing.Android
			merged.Android = &android
		}
	}
	for _, platform := range platforms {
		switch platform {
		case "ios":
			if merged.IOS == nil {
				merged.IOS = &core.IOSMobileConfig{MinimumVersion: core.DefaultIOSMinimumVersion}
			}
		case "android":
			if merged.Android == nil {
				merged.Android = &core.AndroidMobileConfig{
					MinSDK:    core.DefaultAndroidMinSDK,
					TargetSDK: core.DefaultAndroidTargetSDK,
				}
			}
		}
	}
	return merged
}

// mergeMobileConfigJSON returns configData with its top-level "mobile" value
// replaced by mobile (or inserted when absent), preserving the rest of the
// file byte-for-byte so hand formatting and key order survive. changed is
// false when the file already carries exactly this mobile section.
func mergeMobileConfigJSON(configData []byte, mobile *core.MobileConfig) (merged []byte, changed bool, err error) {
	mobileJSON, err := json.MarshalIndent(mobile, "  ", "  ")
	if err != nil {
		return nil, false, err
	}

	start, end, found, err := topLevelValueSpan(configData, "mobile")
	if err != nil {
		return nil, false, err
	}
	if found {
		if bytes.Equal(bytes.TrimSpace(configData[start:end]), bytes.TrimSpace(mobileJSON)) {
			return configData, false, nil
		}
		out := make([]byte, 0, len(configData)+len(mobileJSON))
		out = append(out, configData[:start]...)
		out = append(out, mobileJSON...)
		out = append(out, configData[end:]...)
		return out, true, nil
	}

	trimmed := bytes.TrimRight(configData, " \t\r\n")
	if len(trimmed) == 0 || trimmed[len(trimmed)-1] != '}' {
		return nil, false, errors.New("config is not a JSON object")
	}
	head := bytes.TrimRight(trimmed[:len(trimmed)-1], " \t\r\n")
	var out bytes.Buffer
	out.Write(head)
	if len(head) == 0 || head[len(head)-1] != '{' {
		out.WriteByte(',')
	}
	out.WriteString("\n  \"mobile\": ")
	out.Write(mobileJSON)
	out.WriteString("\n}\n")
	return out.Bytes(), true, nil
}

// topLevelValueSpan returns the byte span of the value of key in the root
// JSON object of data, or found=false when the key is absent.
func topLevelValueSpan(data []byte, key string) (start, end int, found bool, err error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return 0, 0, false, fmt.Errorf("parse config JSON: %w", err)
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return 0, 0, false, errors.New("config is not a JSON object")
	}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return 0, 0, false, fmt.Errorf("parse config JSON: %w", err)
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return 0, 0, false, fmt.Errorf("parse config JSON: %w", err)
		}
		if keyTok == key {
			end = int(dec.InputOffset())
			start = end - len(raw)
			if start < 0 || !bytes.Equal(data[start:end], raw) {
				return 0, 0, false, errors.New("could not locate mobile section in config JSON")
			}
			return start, end, true, nil
		}
	}
	return 0, 0, false, nil
}

type mobileTemplateData struct {
	ProductName        string
	Identifier         string
	Version            string
	AndroidPackage     string
	AndroidPackagePath string
}

// renderMobileTemplate substitutes the placeholders documented in
// mobile_templates.go. Product name and version are XML-escaped; the
// identifier charset is already restricted by core.ValidateIdentifier.
func renderMobileTemplate(tmpl string, data mobileTemplateData) string {
	replacer := strings.NewReplacer(
		"{{productName}}", html.EscapeString(data.ProductName),
		"{{identifier}}", data.Identifier,
		"{{version}}", html.EscapeString(data.Version),
		"{{androidPackagePath}}", data.AndroidPackagePath,
		"{{androidPackage}}", data.AndroidPackage,
	)
	return replacer.Replace(tmpl)
}
