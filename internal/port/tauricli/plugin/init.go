// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/plugin/init.rs.

package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/handlebars"
	"github.com/choism4/gouri/internal/port/heck"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/templates"
)

// TemplateRoot is the path inside templates.Plugin.
const TemplateRoot = "plugin"

// VersionMetadata mirrors tauri_cli::VersionMetadata from metadata-v2.json.
type VersionMetadata struct {
	Tauri       string `json:"tauri"`
	TauriBuild  string `json:"tauri-build"`
	TauriPlugin string `json:"tauri-plugin"`
}

// Verbatim metadata-v2.json from tauri-cli 2.12.6.
const metadataV2JSON = `{
  "cli.js": {
    "version": "2.12.6",
    "node": ">= 10.0.0"
  },
  "tauri": "2.12.7",
  "tauri-build": "2.7.6",
  "tauri-plugin": "2.7.4"
}`

// CratesMetadata mirrors crates_metadata in src/plugin/init.rs.
func CratesMetadata() (VersionMetadata, error) {
	var m VersionMetadata
	if err := json.Unmarshal([]byte(metadataV2JSON), &m); err != nil {
		return VersionMetadata{}, fmt.Errorf("failed to parse Tauri version metadata: %w", err)
	}
	return m, nil
}

// PromptInputFunc supplies interactive prompt answers (never touches stdin in tests).
type PromptInputFunc func(prompt, defaultValue string) (string, error)

// InitOptions mirrors tauri_cli::plugin::init::Options.
type InitOptions struct {
	PluginName      *string
	NoAPI           bool
	NoExample       bool
	Directory       string
	Author          *string
	Android         bool
	IOS             bool
	Mobile          bool
	IOSFramework    PluginIosFramework
	GithubWorkflows bool
	Tauri           bool
	TauriPath       *string

	// Injectable I/O hooks. PromptInput is required when Android or Mobile is
	// set; a nil hook fails with "not a terminal" matching upstream prompts.
	PromptInput PromptInputFunc
	Out         io.Writer
	Log         func(string)
}

func (o *InitOptions) load() {
	if o.Author == nil {
		a := "You"
		if o.Tauri {
			a = "Tauri Programme within The Commons Conservancy"
		}
		o.Author = &a
	}
}

func (o *InitOptions) log(msg string) {
	if o.Log != nil {
		o.Log(msg)
	}
}

// InitResult reports the outcome of New and Init when err is nil.
type InitResult struct {
	// Skipped is true when the target directory was already non-empty and
	// initialization returned without writing any files.
	Skipped bool
	// Directory is the resolved target directory that was inspected or populated.
	Directory string
}

// Init mirrors tauri_cli::plugin::init::command.
//
// Atomicity is per file: writes use no-replace hard links from temporary files,
// so existing files are never overwritten, but earlier writes are not rolled
// back if a later write fails or the process is killed mid-run. If a previous
// run leaves a partial directory behind, a retry sees a non-empty directory,
// returns InitResult{Skipped: true, Directory: ...} with nil error, logs that
// it was skipped, and leaves missing files (such as permissions/default.toml)
// unwritten. To recover from an incomplete tree, remove the partial directory
// and rerun Init or New.
func Init(options InitOptions) (InitResult, error) {
	options.load()

	templateTargetPath, err := resolvePathThroughOS(options.Directory)
	if err != nil {
		return InitResult{}, fmt.Errorf("failed to resolve target directory %s: %w", options.Directory, err)
	}

	var pluginName string
	if options.PluginName == nil {
		inferred, err := InferPluginName(templateTargetPath)
		if err != nil {
			return InitResult{}, err
		}
		pluginName = inferred
	} else {
		pluginName = *options.PluginName
	}

	metadata, err := CratesMetadata()
	if err != nil {
		return InitResult{}, err
	}

	entries, err := os.ReadDir(templateTargetPath)
	if err != nil {
		return InitResult{}, fmt.Errorf("failed to read target directory %s: %w", templateTargetPath, err)
	}
	if len(entries) > 0 {
		msg := fmt.Sprintf("Plugin dir (%q) not empty; skipped.", templateTargetPath)
		options.log(msg)
		if options.Out != nil {
			_, _ = fmt.Fprintln(options.Out, msg)
		}
		return InitResult{Skipped: true, Directory: templateTargetPath}, nil
	}

	var tauriDep, tauriExampleDep, tauriBuildDep, tauriPluginDep string
	if options.TauriPath != nil {
		tp := *options.TauriPath
		tauriDep = fmt.Sprintf("{  path = %s }", rustDebugQuote(resolveTauriPath(tp, "crates/tauri")))
		tauriExampleDep = fmt.Sprintf("{  path = %s }", rustDebugQuote(resolveTauriPath(tp, "crates/tauri")))
		tauriBuildDep = fmt.Sprintf("{  path = %s, default-features = false }", rustDebugQuote(resolveTauriPath(tp, "crates/tauri-build")))
		tauriPluginDep = fmt.Sprintf("{  path = %s, features = [\"build\"] }", rustDebugQuote(resolveTauriPath(tp, "crates/tauri-plugin")))
	} else {
		tauriDep = fmt.Sprintf("{ version = %q }", metadata.Tauri)
		tauriExampleDep = fmt.Sprintf("{ version = %q }", metadata.Tauri)
		tauriBuildDep = fmt.Sprintf("{ version = %q, default-features = false }", metadata.TauriBuild)
		tauriPluginDep = fmt.Sprintf("{ version = %q, features = [\"build\"] }", metadata.TauriPlugin)
	}

	hbs := handlebars.New()
	hbs.RegisterEscapeFn(handlebars.NoEscape)

	data := helpers.NewJsonMap()
	PluginNameData(data, pluginName)
	data.Insert("tauri_dep", tauriDep)
	data.Insert("tauri_example_dep", tauriExampleDep)
	data.Insert("tauri_build_dep", tauriBuildDep)
	data.Insert("tauri_plugin_dep", tauriPluginDep)
	data.Insert("author", *options.Author)

	if options.Tauri {
		rawLicense := "// Copyright 2019-2024 Tauri Programme within The Commons Conservancy\n" +
			"             // SPDX-License-Identifier: Apache-2.0\n" +
			"             // SPDX-License-Identifier: MIT\n\n"
		rawLicense = strings.ReplaceAll(rawLicense, "  ", "")
		rawLicense = strings.ReplaceAll(rawLicense, " //", "//")
		data.Insert("license_header", rawLicense)
	}

	var pluginID string
	if options.Android || options.Mobile {
		id, err := PromptAndroidPackageID(pluginName, options.PromptInput)
		if err != nil {
			return InitResult{}, err
		}
		pluginID = id
		data.Insert("android_package_id", pluginID)
	}

	iosFramework := options.IOSFramework
	kebabName := heck.ToKebabCase(pluginName)
	androidPkgPath := strings.ReplaceAll(pluginID, ".", "/")

	pluginFS, err := fs.Sub(templates.Plugin, TemplateRoot)
	if err != nil {
		return InitResult{}, fmt.Errorf("failed to open embedded plugin templates: %w", err)
	}

	var pending []*pendingFile
	err = helpers.RenderWithGenerator(hbs, data.Inner(), pluginFS, ".", templateTargetPath, func(relPath string) (io.WriteCloser, error) {
		relPath = path.Clean(relPath)
		parts := strings.Split(relPath, "/")
		if len(parts) == 0 {
			return nil, nil
		}
		root := parts[0]
		rest := parts[1:]

		switch root {
		case "__example-api":
			if options.NoAPI || options.NoExample {
				return nil, nil
			}
			relPath = path.Join(append([]string{"examples"}, rest...)...)
		case "__example-basic":
			if options.NoAPI && !options.NoExample {
				relPath = path.Join(append([]string{"examples"}, rest...)...)
			} else {
				return nil, nil
			}
		case ".github":
			if !options.GithubWorkflows {
				return nil, nil
			}
			// internal/port/handlebars intentionally omits raw blocks ({{{{raw}}}}).
			// Unwrap full-file raw blocks verbatim without touching templates or handlebars.
			rawBytes, err := fs.ReadFile(pluginFS, relPath)
			if err != nil {
				return nil, err
			}
			if unwrapped, ok := unwrapRawBlock(rawBytes); ok {
				dest := filepath.Join(templateTargetPath, filepath.FromSlash(relPath))
				pf := &pendingFile{dest: dest, perm: 0o644, skipIfExists: true}
				_, _ = pf.Write(unwrapped)
				pending = append(pending, pf)
				return nil, nil
			}
		case "android":
			if !options.Android && !options.Mobile {
				return nil, nil
			}
			dest, perm, ok := resolveAndroidOutPath(relPath, templateTargetPath, androidPkgPath)
			if !ok {
				return nil, nil
			}
			pf := &pendingFile{dest: dest, perm: perm, skipIfExists: true}
			pending = append(pending, pf)
			return pf, nil
		case "ios-spm", "ios-xcode":
			if !options.IOS && !options.Mobile {
				return nil, nil
			}
			if root == "ios-spm" && iosFramework != PluginIosFrameworkSpm {
				return nil, nil
			}
			if root == "ios-xcode" && iosFramework != PluginIosFrameworkXcode {
				return nil, nil
			}
			if len(rest) == 0 {
				return nil, nil
			}
			folderName := strings.ReplaceAll(rest[0], "{{ plugin_name }}", kebabName)
			newParts := append([]string{"ios", folderName}, rest[1:]...)
			relPath = path.Join(newParts...)
		case "guest-js", "rollup.config.js", "tsconfig.json", "package.json":
			if options.NoAPI {
				return nil, nil
			}
		}

		dest := filepath.Join(templateTargetPath, filepath.FromSlash(relPath))
		pf := &pendingFile{dest: dest, perm: 0o644, skipIfExists: true}
		pending = append(pending, pf)
		return pf, nil
	})
	if err != nil {
		return InitResult{}, fmt.Errorf("failed to render plugin template: %w", err)
	}

	if err := commitPendingFiles(pending); err != nil {
		return InitResult{}, fmt.Errorf("failed to render plugin template: %w", err)
	}

	permissionsDir := filepath.Join(templateTargetPath, "permissions")
	if err := os.Mkdir(permissionsDir, 0o755); err != nil {
		return InitResult{}, fmt.Errorf("failed to create `permissions` directory %s: %w", permissionsDir, err)
	}
	defaultPermissions := "[default]\n" +
		"description = \"Default permissions for the plugin\"\n" +
		"permissions = [\"allow-ping\"]\n"
	defaultPermPath := filepath.Join(permissionsDir, "default.toml")
	if err := writeFileAtomic(defaultPermPath, []byte(defaultPermissions), 0o644, true); err != nil {
		return InitResult{}, fmt.Errorf("failed to write default permissions file %s: %w", defaultPermPath, err)
	}
	return InitResult{Skipped: false, Directory: templateTargetPath}, nil
}

// PluginNameData mirrors plugin_name_data in src/plugin/init.rs.
func PluginNameData(data *helpers.JsonMap, pluginName string) {
	data.Insert("plugin_name_original", pluginName)
	data.Insert("plugin_name", heck.ToKebabCase(pluginName))
	data.Insert("plugin_name_snake_case", heck.ToSnakeCase(pluginName))
	data.Insert("plugin_name_pascal_case", toPascalCase(pluginName))
}

// toPascalCase mirrors heck::ToPascalCase (heck 0.5.0).
// heck.ToTitleCase applies capitalize to each word and separates words with a single ASCII space;
// removing spaces matches heck::ToPascalCase exactly because word boundaries exclude spaces.
func toPascalCase(s string) string {
	return strings.ReplaceAll(heck.ToTitleCase(s), " ", "")
}

// PromptAndroidPackageID mirrors prompt_android_package_id in src/plugin/init.rs.
// If prompt is nil (no interactive terminal or explicit answer hook), it fails
// with "not a terminal" matching upstream prompts::input behavior.
func PromptAndroidPackageID(pluginName string, prompt PromptInputFunc) (string, error) {
	defaultID := "com.plugin." + heck.ToSnakeCase(pluginName)
	if prompt == nil {
		return "", fmt.Errorf("failed to prompt for Android Package ID: not a terminal")
	}
	pluginID, err := prompt("What should be the Android Package ID for your plugin?", defaultID)
	if err != nil {
		return "", err
	}
	if err := ValidateAndroidPackageID(pluginID); err != nil {
		return "", err
	}
	return pluginID, nil
}

// javaKeywords mirrors JAVA_KEYWORDS in src/plugin/init.rs.
var javaKeywords = map[string]struct{}{
	"abstract": {}, "assert": {}, "boolean": {}, "break": {}, "byte": {},
	"case": {}, "catch": {}, "char": {}, "class": {}, "const": {},
	"continue": {}, "default": {}, "do": {}, "double": {}, "else": {},
	"enum": {}, "extends": {}, "false": {}, "final": {}, "finally": {},
	"float": {}, "for": {}, "goto": {}, "if": {}, "implements": {},
	"import": {}, "instanceof": {}, "int": {}, "interface": {}, "long": {},
	"native": {}, "new": {}, "null": {}, "package": {}, "private": {},
	"protected": {}, "public": {}, "return": {}, "short": {}, "static": {},
	"strictfp": {}, "super": {}, "switch": {}, "synchronized": {}, "this": {},
	"throw": {}, "throws": {}, "transient": {}, "true": {}, "try": {},
	"void": {}, "volatile": {}, "while": {}, "_": {},
}

// ValidateAndroidPackageID mirrors validate_android_package_id in src/plugin/init.rs.
func ValidateAndroidPackageID(packageID string) error {
	for _, segment := range strings.Split(packageID, ".") {
		valid := false
		if len(segment) > 0 {
			c0 := segment[0]
			if isASCIIAlpha(c0) || c0 == '_' {
				valid = true
				for i := 1; i < len(segment); i++ {
					c := segment[i]
					if !isASCIIAlpha(c) && !isASCIIDigit(c) && c != '_' {
						valid = false
						break
					}
				}
			}
		}
		if valid {
			if _, isKW := javaKeywords[segment]; isKW {
				valid = false
			}
		}
		if !valid {
			return fmt.Errorf(
				"invalid Android package ID `%s`: `%s` is not a valid Java identifier; each dot-separated segment must start with a letter or `_` and contain only letters, digits and `_`",
				packageID, segment,
			)
		}
	}
	return nil
}

func isASCIIAlpha(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isASCIIDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

// resolvePathThroughOS resolves p through the operating system before any
// lexical cleaning so intermediate symlinks followed by ".." (such as
// "bridge/../out9") map to the same directory the OS kernel opens. If p does
// not yet exist, it walks back one trailing component at a time until an
// existing prefix can be resolved with filepath.EvalSymlinks, then reattaches
// the missing suffix components without collapsing "..".
func resolvePathThroughOS(p string) (string, error) {
	if p == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		p = wd
	}
	var tail []string
	cur := p
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = rustPathJoin(resolved, tail[i])
			}
			return resolved, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent, name, ok := splitLastComponentNoClean(cur)
		if !ok {
			return "", err
		}
		tail = append(tail, name)
		cur = parent
	}
}

func splitLastComponentNoClean(p string) (parent, name string, ok bool) {
	isSep := func(c byte) bool {
		return c == '/' || (filepath.Separator == '\\' && c == '\\')
	}
	vol := filepath.VolumeName(p)
	end := len(p)
	for end > len(vol) && isSep(p[end-1]) {
		end--
	}
	if end <= len(vol) {
		return "", "", false
	}
	sepIdx := -1
	for i := end - 1; i >= len(vol); i-- {
		if isSep(p[i]) {
			sepIdx = i
			break
		}
	}
	if sepIdx < 0 {
		if vol != "" {
			return vol, p[len(vol):end], true
		}
		return ".", p[:end], true
	}
	name = p[sepIdx+1 : end]
	if name == "" {
		return "", "", false
	}
	pEnd := sepIdx
	for pEnd > len(vol) && isSep(p[pEnd-1]) {
		pEnd--
	}
	if pEnd <= len(vol) {
		parent = p[:sepIdx+1]
	} else {
		parent = p[:pEnd]
	}
	return parent, name, true
}

// resolveTauriPath mirrors crate::helpers::resolve_tauri_path.
// It uses rustPathJoin so intermediate components such as "./rust/../tauri"
// are preserved rather than lexically cleaned (matching Rust Path::join).
func resolveTauriPath(p, crateName string) string {
	return rustPathJoin(rustPathJoin("..", p), crateName)
}

// rustPathJoin joins two path strings using Rust std::path::Path::join rules
// without cleaning "." or ".." components.
func rustPathJoin(base, rel string) string {
	return rustPathJoinForOS(base, rel, filepath.Separator == '\\')
}

func rustPathJoinForOS(base, rel string, isWindows bool) string {
	if isWindows {
		if isWindowsFullAbs(rel) {
			return rel
		}
		if len(rel) > 0 && (rel[0] == '\\' || rel[0] == '/') {
			if hasWindowsDrive(base) {
				return base[:2] + rel
			}
			return rel
		}
		if base == "" {
			return rel
		}
		last := base[len(base)-1]
		if last == '\\' || last == '/' {
			return base + rel
		}
		if len(base) == 2 && hasWindowsDrive(base) {
			return base + rel
		}
		return base + `\` + rel
	}
	if strings.HasPrefix(rel, "/") {
		return rel
	}
	if base == "" {
		return rel
	}
	if strings.HasSuffix(base, "/") {
		return base + rel
	}
	return base + "/" + rel
}

func hasWindowsDrive(p string) bool {
	return len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':'
}

func isWindowsFullAbs(p string) bool {
	if len(p) >= 3 && hasWindowsDrive(p) && (p[2] == '\\' || p[2] == '/') {
		return true
	}
	if len(p) >= 2 && (p[0] == '\\' || p[0] == '/') && (p[1] == '\\' || p[1] == '/') {
		return true
	}
	return false
}

// rustDebugQuote mirrors Rust's `{:?}` formatting for a Path / UTF-8 string.
func rustDebugQuote(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteString(`\n`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u{%x}`, r)
			} else {
				b.WriteString(s[i : i+size])
			}
		}
		i += size
	}
	b.WriteByte('"')
	return b.String()
}

// unwrapRawBlock strips a single outer `{{{{raw}}}}...{{{{/raw}}}}` wrapper
// (matching Handlebars raw block rendering without modifying internal/port/handlebars).
func unwrapRawBlock(data []byte) ([]byte, bool) {
	const openTag = "{{{{raw}}}}"
	const closeTag = "{{{{/raw}}}}"
	s := string(data)
	if !strings.HasPrefix(s, openTag) {
		return nil, false
	}
	inner := s[len(openTag):]
	// Only match a single full-file raw block with no nested raw delimiters.
	endIdx := strings.Index(inner, closeTag)
	if endIdx < 0 {
		return nil, false
	}
	after := inner[endIdx+len(closeTag):]
	if strings.TrimSpace(after) != "" {
		return nil, false
	}
	body := inner[:endIdx]
	// Match Handlebars standalone raw-tag newline stripping after `{{{{raw}}}}`.
	body = strings.TrimPrefix(body, "\r\n")
	if len(body) == len(inner[:endIdx]) {
		body = strings.TrimPrefix(body, "\n")
	}
	return []byte(body), true
}

// resolveAndroidOutPath computes the destination path and mode for an android/
// template file (matching generate_android_out_file in src/plugin/init.rs).
// Returns ok=false if the destination file already exists.
func resolveAndroidOutPath(relPath, dest, packagePath string) (outPath string, perm os.FileMode, ok bool) {
	slashPath := path.Clean(relPath)
	ext := path.Ext(slashPath)
	if strings.HasPrefix(slashPath, "src/") && ext == ".kt" {
		parent := path.Dir(slashPath)
		fileName := path.Base(slashPath)
		outPath = filepath.Join(dest, filepath.FromSlash(parent), filepath.FromSlash(packagePath), fileName)
	} else {
		outPath = filepath.Join(dest, filepath.FromSlash(slashPath))
	}
	perm = 0o644
	if filepath.Base(outPath) == "gradlew" {
		perm = 0o755
	}
	if _, err := os.Lstat(outPath); err == nil {
		return "", 0, false
	}
	return outPath, perm, true
}

// pendingFile buffers rendered bytes so template failures never write partial
// files or disturb existing files on disk.
type pendingFile struct {
	dest         string
	perm         os.FileMode
	skipIfExists bool
	buf          bytes.Buffer
}

func (p *pendingFile) Write(b []byte) (int, error) {
	return p.buf.Write(b)
}

func (p *pendingFile) Close() error {
	return nil
}

func commitPendingFiles(files []*pendingFile) error {
	createdDirs := make(map[string]struct{})
	for _, pf := range files {
		parent := filepath.Dir(pf.dest)
		if _, ok := createdDirs[parent]; !ok {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return err
			}
			createdDirs[parent] = struct{}{}
		}
		if err := writeFileAtomic(pf.dest, pf.buf.Bytes(), pf.perm, pf.skipIfExists); err != nil {
			return err
		}
	}
	return nil
}

// removeFile is indirection for os.Remove so temp-file cleanup failure is testable.
var removeFile = os.Remove

// writeFileAtomic writes data to a temp file in the destination directory,
// syncs and closes it, and atomically installs it at dest without overwriting
// an existing file. If skipIfExists is true and dest already exists, it returns
// nil and leaves dest untouched; otherwise it returns the ErrExist error.
func writeFileAtomic(dest string, data []byte, perm os.FileMode, skipIfExists bool) (retErr error) {
	if _, err := os.Lstat(dest); err == nil {
		if skipIfExists {
			return nil
		}
		return &os.PathError{Op: "create", Path: dest, Err: os.ErrExist}
	} else if !os.IsNotExist(err) {
		return err
	}

	dir := filepath.Dir(dest)
	tmp, err := os.CreateTemp(dir, ".gouri-plugin-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			if rmErr := removeFile(tmpPath); rmErr != nil && !os.IsNotExist(rmErr) {
				rmWrap := fmt.Errorf("failed to remove temporary file %s: %w", tmpPath, rmErr)
				if retErr != nil {
					retErr = errors.Join(retErr, rmWrap)
				} else {
					retErr = rmWrap
				}
			}
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	// Hard-link atomically creates dest only if it does not already exist,
	// preventing overwrites even under concurrent creation.
	if err := os.Link(tmpPath, dest); err != nil {
		if errors.Is(err, os.ErrExist) && skipIfExists {
			return nil
		}
		return err
	}
	cleanup = false
	if rmErr := removeFile(tmpPath); rmErr != nil && !os.IsNotExist(rmErr) {
		return fmt.Errorf("failed to remove temporary file %s: %w", tmpPath, rmErr)
	}
	return nil
}
