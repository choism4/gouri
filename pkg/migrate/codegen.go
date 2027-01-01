package migrate

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
)

const defaultPackageName = "main"

// ResolveSourcePaths resolves a Tauri project root and its src-tauri directory
// from either a project root path or a direct src-tauri directory path.
func ResolveSourcePaths(sourcePath string) (projectRoot string, srcTauriDir string, err error) {
	if strings.TrimSpace(sourcePath) == "" {
		return "", "", fmt.Errorf("source path is required")
	}

	abs, err := filepath.Abs(sourcePath)
	if err != nil {
		return "", "", fmt.Errorf("resolve source path: %w", err)
	}

	info, err := os.Stat(abs)
	if err != nil {
		return "", "", fmt.Errorf("stat source path %q: %w", abs, err)
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("source path %q is not a directory", abs)
	}

	candidateSrcTauri := filepath.Join(abs, "src-tauri")
	if stInfo, stErr := os.Stat(candidateSrcTauri); stErr == nil && stInfo.IsDir() {
		return abs, candidateSrcTauri, nil
	}

	if hasTauriConfigFile(abs) {
		// The config sits directly in abs. Mirror Tauri's layout detection: a src-tauri
		// directory (or one whose parent holds the frontend package.json) belongs to the
		// parent project; otherwise abs itself is the project root (for example a
		// single-directory app with tauri.conf.json next to index.html).
		parent := filepath.Dir(abs)
		if fileExists(filepath.Join(abs, "package.json")) {
			return abs, abs, nil
		}
		if filepath.Base(abs) == "src-tauri" || fileExists(filepath.Join(parent, "package.json")) {
			return parent, abs, nil
		}
		return abs, abs, nil
	}

	srcDir := filepath.Join(abs, "src")
	if sInfo, sErr := os.Stat(srcDir); sErr == nil && sInfo.IsDir() {
		return filepath.Dir(abs), abs, nil
	}

	return "", "", fmt.Errorf("could not locate src-tauri, tauri.conf.json, tauri.conf.json5, or Tauri.toml in %q", abs)
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// resolveFrontendDir mirrors tauri-cli's frontend dir lookup: the project root when it
// holds package.json, else the shallowest package.json below it (skipping node_modules,
// target, and hidden dirs), else the parent of the Tauri dir.
func resolveFrontendDir(projectRoot, srcTauriDir string) string {
	if fileExists(filepath.Join(projectRoot, "package.json")) {
		return projectRoot
	}
	queue := []string{projectRoot}
	for depth := 0; depth < 3 && len(queue) > 0; depth++ {
		var next []string
		for _, dir := range queue {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				name := e.Name()
				if !e.IsDir() || name == "node_modules" || name == "target" || name == "gouri-backend" || strings.HasPrefix(name, ".") {
					continue
				}
				child := filepath.Join(dir, name)
				if fileExists(filepath.Join(child, "package.json")) {
					return child
				}
				next = append(next, child)
			}
		}
		queue = next
	}
	return filepath.Dir(srcTauriDir)
}

// Run executes the full deterministic Tauri-to-Gouri migration pipeline and writes
// gouri.conf.json, backend_migrated.go, and backend_migrated_test.go to OutputDir.
func Run(opts Options) (Report, error) {
	projectRoot, srcTauriDir, err := ResolveSourcePaths(opts.SourcePath)
	if err != nil {
		return Report{}, err
	}

	outDir := strings.TrimSpace(opts.OutputDir)
	if outDir == "" {
		outDir = filepath.Join(projectRoot, "gouri-backend")
	} else {
		outDir, err = filepath.Abs(outDir)
		if err != nil {
			return Report{}, fmt.Errorf("resolve output dir: %w", err)
		}
	}

	pkgName := strings.TrimSpace(opts.PackageName)
	if pkgName == "" {
		pkgName = defaultPackageName
	}
	if !isValidGoPackageName(pkgName) {
		return Report{}, fmt.Errorf("invalid Go package name %q", pkgName)
	}

	shouldEmitMain := pkgName == "main"
	if opts.EmitMain != nil {
		shouldEmitMain = *opts.EmitMain
	}
	if shouldEmitMain && pkgName != "main" {
		return Report{}, fmt.Errorf("emit-main requires package name \"main\", got %q", pkgName)
	}

	member := loadCargoMember(projectRoot, srcTauriDir)
	confRes, err := translateProjectConfig(ProjectConfigOptions{
		SrcTauriDir: srcTauriDir,
		OutputDir:   outDir,
		FrontendDir: resolveFrontendDir(projectRoot, srcTauriDir),
		ProjectRoot: projectRoot,
	}, member, nil)
	if err != nil {
		return Report{}, err
	}
	cfg, confBytes, cfgWarnings := confRes.Config, confRes.ConfigJSON, confRes.Warnings

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return Report{}, fmt.Errorf("create output dir %q: %w", outDir, err)
	}

	configs, err := configByPlatform(confRes)
	if err != nil {
		return Report{}, fmt.Errorf("read translated configuration: %w", err)
	}
	if err := checkLinkedOutput(outDir, projectRoot, srcTauriDir, confRes, configs); err != nil {
		return Report{}, err
	}

	// Emit gouri.conf.json immediately so config output is never lost if later steps warn.
	confOutPath := filepath.Join(outDir, "gouri.conf.json")
	if err := os.WriteFile(confOutPath, confBytes, 0o644); err != nil {
		return Report{}, fmt.Errorf("write %s: %w", confOutPath, err)
	}
	filesWritten := []string{confOutPath}
	overlayNames := make([]string, 0, len(confRes.PlatformOverlays))
	for name := range confRes.PlatformOverlays {
		overlayNames = append(overlayNames, name)
	}
	sort.Strings(overlayNames)
	for _, name := range overlayNames {
		overlayPath := filepath.Join(outDir, name)
		if err := os.WriteFile(overlayPath, confRes.PlatformOverlays[name], 0o644); err != nil {
			return Report{}, fmt.Errorf("write %s: %w", overlayPath, err)
		}
		filesWritten = append(filesWritten, overlayPath)
	}

	caps, capWarnings, err := scanCapabilities(srcTauriDir, cfg.App.Security, configs)
	if err != nil {
		return Report{}, err
	}

	nativeSignals, _ := DetectNativeEngineSignalsInDir(srcTauriDir)

	scanRes, err := scanRustProjectWithCargo(srcTauriDir, opts.IncludeTests, true, member, projectFeatures(member, configs))
	if err != nil {
		return Report{}, err
	}

	conditions := cargoFeatureConditions(projectRoot, srcTauriDir, member, configs)
	serdeVersion := member.versions["tauri/serde_json"]
	ryu := serdejson.UsesRyu(serdeVersion)
	uuidHint := uuidVisitor(member.versions["uuid"])
	configUUIDHint := uuidVisitor(member.versions["tauri/tauri-utils/uuid"])
	colorHint, classicEffects := windowVisitors(member.versions["tauri/tauri-utils"])
	windowVersion := windowVisitorVersion(member.versions["tauri/tauri-utils"], member.versions["tauri"])
	for i := range scanRes.Commands {
		cmd := &scanRes.Commands[i]
		cmd.uuidHint = uuidHint
		cmd.configUUIDHint = configUUIDHint
		cmd.colorHint = colorHint
		cmd.classicEffects = classicEffects
		cmd.windowVersion = windowVersion
		if len(cmd.Params) > 0 || cmd.takesRequest() {
			cmd.preserveOrder = conditions.order
			cmd.floatRoundtrip = conditions.roundtrip
			cmd.arbitraryPrecision = conditions.arbitrary
			cmd.serdeVersion = serdeVersion
			cmd.ryu = ryu
		}
	}

	var warnings []string
	warnings = append(warnings, cfgWarnings...)
	warnings = append(warnings, capWarnings...)
	warnings = append(warnings, scanRes.Warnings...)

	backendBytes, backendWarnings, err := generateBackendGoForScan(pkgName, scanRes, true, shouldEmitMain)
	warnings = append(warnings, backendWarnings...)
	if err != nil {
		return Report{}, fmt.Errorf("generate backend_migrated.go: %w", err)
	}

	testBytes, testWarnings, err := generateBackendTests(
		pkgName,
		scanRes.Structs,
		scanRes.Enums,
		scanRes.TypeAliases,
		scanRes.Commands,
		true, shouldEmitMain,
	)
	warnings = append(warnings, testWarnings...)
	if err != nil {
		return Report{}, fmt.Errorf("generate backend_migrated_test.go: %w", err)
	}

	scaffold, filesKept, err := writeScaffold(outDir, backendBytes, testBytes)
	if err != nil {
		return Report{}, fmt.Errorf("write migrated commands: %w", err)
	}
	filesWritten = append(filesWritten, scaffold...)
	if len(filesKept) > 0 {
		warnings = append(warnings, "kept the existing backend and tests because the files have local edits or predate change tracking. Use --out with an empty directory to compare the new commands and tests before merging them")
	}

	var compatDir string
	if !opts.NoCompat {
		if strings.TrimSpace(opts.CompatDir) != "" {
			compatDir, err = filepath.Abs(strings.TrimSpace(opts.CompatDir))
			if err != nil {
				return Report{}, fmt.Errorf("resolve compat dir: %w", err)
			}
		} else if isSubpathOrSame(projectRoot, outDir) {
			compatDir = filepath.Join(projectRoot, ".gouri", "tauri-compat")
		} else {
			compatDir = filepath.Join(outDir, ".gouri", "tauri-compat")
		}
		compatWritten, err := ExtractCompatShim(compatDir)
		if err != nil {
			return Report{}, fmt.Errorf("extract compat shim: %w", err)
		}
		filesWritten = append(filesWritten, compatWritten...)
	}

	var tauriPlugins, pluginWarnings []string
	var pluginBlock pluginCode
	if shouldEmitMain {
		if cfg.App.TauriWindowDefaults {
			for _, name := range scanRes.desktop.setupCrates() {
				builder := scanRes.pluginBuilders[name]
				builder.inSetup = true
				scanRes.pluginBuilders[name] = builder
			}
		}
		tauriPlugins, pluginWarnings, pluginBlock = tauriPluginBlock(member, configs, rustText(filepath.Join(srcTauriDir, "src")), scanRes.pluginBuilders, conditions.http, scanRes.sourcePlugins...)
		pluginBlock.sourcePlugins = len(scanRes.sourcePlugins) > 0
		if cfg.App.TauriWindowDefaults {
			pluginBlock.desktop = scanRes.desktop
		}
	}

	initMod := opts.InitMod == nil || *opts.InitMod
	var goModPath string
	var gouriReplace string
	if initMod {
		moduleSeed := cfg.ProductName
		if strings.TrimSpace(moduleSeed) == "" {
			moduleSeed = filepath.Base(projectRoot)
		}
		var modWritten []string
		goModPath, modWritten, gouriReplace, err = ensureGoMod(outDir, moduleSeed, opts.GouriRepoReplace, pluginBlock.drivers)
		if err != nil {
			return Report{}, fmt.Errorf("init go.mod: %w", err)
		}
		filesWritten = append(filesWritten, modWritten...)
		if len(modWritten) == 0 {
			filesKept = append(filesKept, goModPath)
		}
	}

	var mainGoPath string
	if shouldEmitMain {
		if len(pluginBlock.desktop.steps) == 0 && pluginBlock.desktop.setupBody != "" {
			hintPlan := normalizeCodegenInputs(scanRes.Structs, scanRes.Enums, scanRes.TypeAliases, scanRes.Commands, true)
			pluginBlock.desktop.setupHints = formatSetupCallHints(pluginBlock.desktop, newStateHintResolver(hintPlan))
		}
		var mainWritten []string
		mainGoPath, mainWritten, err = ensureMainGo(outDir, cfg, scanRes.Menus, pluginBlock, scanRes.Commands)
		if err != nil {
			return Report{}, fmt.Errorf("generate main.go: %w", err)
		}
		filesWritten = append(filesWritten, mainWritten...)
		for _, p := range scanRes.sourcePlugins {
			if p.inSetup && (len(mainWritten) == 0 || !hasSetupPlugin(pluginBlock.desktop.steps, p)) {
				warnings = append(warnings, fmt.Sprintf("port the registration of plugin %q in main.go with gourirt.RegisterPlugin(app, %s(backend)) at its original point in setup", p.name, p.setupFactory()))
			}
		}
		if pluginBlock.desktop.manualChannel || len(mainWritten) == 0 && pluginBlock.desktop.channelHandler != "" {
			warnings = append(warnings, "port channel_interceptor in main.go with gourirt.WithChannelInterceptor. Preserve the original callback ID, message index and payload format. Return true only for messages the handler consumes")
		}
		if pluginBlock.desktop.manualStartup || len(mainWritten) == 0 && len(pluginBlock.desktop.startupOptions) > 0 {
			warnings = append(warnings, "port the application builder options in main.go, including WithAnyThread, WithInvokeSystem and WithInvokeInitializationScript in source order, WithDeviceEventFilter, WithMacOSDefaultMenu and WithActivateIgnoringOtherApps as applicable")
		}
		if pluginBlock.desktop.uriProtocols || len(mainWritten) == 0 && len(pluginBlock.desktop.protocols) > 0 {
			warnings = append(warnings, "port the custom URI callbacks in main.go with gourirt.WithURISchemeProtocol or gourirt.WithAsynchronousURISchemeProtocol, using the original scheme names, webview labels and response headers")
		}
		if pluginBlock.desktop.resourceRequests || len(mainWritten) == 0 && pluginBlock.desktop.setupResources > 0 {
			warnings = append(warnings, "port on_web_resource_request with OnWebResourceRequest on the original webview builder before Build")
		}
		if pluginBlock.desktop.manualPage || pluginBlock.desktop.pageCallbacks && len(mainWritten) == 0 {
			warnings = append(warnings, "port the Rust webview callbacks in main.go, including the original page load order and navigation policy, OnNewWindow, OnDownload, OnPermissionRequest, WithOnPermissionRequest and WithOnWebviewProcessTerminate, before enabling the affected views")
		}
		if pluginBlock.desktop.manualState || len(mainWritten) == 0 && len(pluginBlock.desktop.managedValues()) > 0 {
			warnings = append(warnings, "port Rust manage calls to gourirt.WithState in main.go, or gourirt.Manage during setup, using the types of the generated State arguments")
		}
		if pluginBlock.desktop.manualMenu || len(mainWritten) == 0 && pluginBlock.desktop.menu != "" {
			warnings = append(warnings, "port the Rust application menu to gourirt.WithAppMenu in main.go, including conditional items and native IDs")
		}
		if pluginBlock.desktop.tray && (len(pluginBlock.desktop.steps) == 0 || len(mainWritten) == 0) {
			warnings = append(warnings, "port Rust TrayIconBuilder calls with gourirt.AddTrayIcon(app, gourirt.TrayIconOptions{...}) inside gourirt.WithSetup, including native menu items, icons and handlers")
		}
		if pluginBlock.desktop.setMenu && (len(pluginBlock.desktop.steps) == 0 || len(mainWritten) == 0) {
			warnings = append(warnings, "port the Rust setup menu changes in main.go with gourirt.SetAppMenu or WebviewWindow.SetMenu inside gourirt.WithSetup, preserving the original order")
		}
		if pluginBlock.desktop.manualTrayEvents || len(mainWritten) == 0 && (len(pluginBlock.desktop.trayEvents) > 0 || pluginBlock.desktop.setupTrayEvents) {
			warnings = append(warnings, "port Rust on_tray_icon_event handlers with gourirt.WithOnTrayIconEvent, gourirt.OnTrayIconEvent in setup, or TrayIconOptions.OnTrayIconEvent for one icon")
		}
		if pluginBlock.desktop.manualMenuEvents || len(mainWritten) == 0 && (len(pluginBlock.desktop.menuEvents) > 0 || pluginBlock.desktop.setupMenuEvents) {
			warnings = append(warnings, "port Rust on_menu_event handlers in registration order with gourirt.WithOnMenuEvent for the builder and gourirt.OnMenuEvent for setup, or OnMenuEvent on a specific window, preserving the original IDs and actions")
		}
		if pluginBlock.desktop.manualRun || len(mainWritten) == 0 && (pluginBlock.desktop.runHandler != "" || pluginBlock.desktop.runReturn) {
			warnings = append(warnings, "port the entire Rust App::run or App::run_return callback with gourirt.WithRunEvent, preserving exit conditions and the returned status with gourirt.RunReturn when needed")
		}
		if pluginBlock.desktop.manualEvents || len(mainWritten) == 0 && len(pluginBlock.desktop.events) > 0 {
			warnings = append(warnings, "port Rust on_window_event handlers in registration order with gourirt.WithOnWindowEvent or WebviewWindow.OnWindowEvent; match gourirt.WindowEventCloseRequested and call e.PreventClose() to prevent close")
		}
		if pluginBlock.desktop.nativeListeners && (len(pluginBlock.desktop.steps) == 0 || len(mainWritten) == 0) {
			warnings = append(warnings, "port Rust event listeners in setup with gourirt.EventsFor inside gourirt.WithSetup, preserving the original targets, payloads and listener lifetimes")
		}
		if pluginBlock.desktop.manual || len(mainWritten) == 0 && len(pluginBlock.desktop.steps) > 0 {
			warnings = append(warnings, "port the Rust setup callback to gourirt.WithSetup in main.go, preserving the original conditions and order of window operations and other startup code")
		}
		if len(mainWritten) == 0 {
			filesKept = append(filesKept, mainGoPath)
			if ap := cfg.App.Security.AssetProtocol; ap != nil && ap.Enable && hasStaticAssetHandler(mainGoPath) {
				warnings = append(warnings, `main.go was preserved with the older generated asset handler. Remove the generated assetScope, assetHandler and WithProtocolHandler("asset", ...) block so asset:// uses the runtime's file selections, drops and restored scope. Keep any custom access checks.`)
			}
			tauriPlugins = nil // the file that is there may not add them
		} else {
			warnings = append(warnings, pluginWarnings...)
		}

		distWritten, distErr := EnsurePlaceholderDist(outDir, cfg.ProductName)
		if distErr != nil {
			return Report{}, fmt.Errorf("ensure placeholder dist: %w", distErr)
		}
		filesWritten = append(filesWritten, distWritten...)

		capWritten, capSyncWarnings, capErr := syncCapabilities(srcTauriDir, outDir, configs)
		if capErr != nil {
			return Report{}, fmt.Errorf("sync capabilities: %w", capErr)
		}
		filesWritten = append(filesWritten, capWritten...)
		warnings = append(warnings, capSyncWarnings...)
		link, err := writeProjectLink(projectRoot, srcTauriDir, outDir, confRes, capWritten)
		if err != nil {
			return Report{}, fmt.Errorf("link Tauri project: %w", err)
		}
		if link != "" {
			filesWritten = append(filesWritten, link)
		}
	}

	for _, name := range []string{"fs", "http", "opener", "shell", "sql"} {
		if cfg.PluginConfig(name) != nil && !slices.Contains(tauriPlugins, name) {
			warnings = append(warnings, fmt.Sprintf("gouri.conf.json: plugins.%s has an effect only when main.go adds the translated plugin with gourirt.WithTauriPlugins", name))
		}
	}

	structs := slices.DeleteFunc(slices.Clone(scanRes.Structs), func(s RustStruct) bool { return s.managed })
	if structs == nil {
		structs = []RustStruct{}
	}
	enums := scanRes.Enums
	if enums == nil {
		enums = []RustEnum{}
	}
	typeAliases := scanRes.TypeAliases
	if typeAliases == nil {
		typeAliases = []RustTypeAlias{}
	}
	commands := scanRes.Commands
	if commands == nil {
		commands = []RustCommand{}
	}
	if caps == nil {
		caps = []CapabilityMapping{}
	}

	installedSkillPaths := IsSkillInstalled("")

	return Report{
		SourcePath:          projectRoot,
		SrcTauriDir:         srcTauriDir,
		OutputDir:           outDir,
		PackageName:         pkgName,
		CompatDir:           compatDir,
		GoModPath:           goModPath,
		MainGoPath:          mainGoPath,
		GouriRepoReplace:    gouriReplace,
		Config:              cfg,
		TauriPlugins:        tauriPlugins,
		Commands:            commands,
		Structs:             structs,
		Enums:               enums,
		TypeAliases:         typeAliases,
		Capabilities:        caps,
		Menus:               scanRes.Menus,
		NativeSignals:       nativeSignals,
		FilesWritten:        filesWritten,
		FilesKept:           filesKept,
		Warnings:            warnings,
		SkillInstalled:      len(installedSkillPaths) > 0,
		SkillInstalledPaths: installedSkillPaths,
		SkillInstallCommand: SkillInstallCommand,
	}, nil
}

// GenerateBackendGo emits gofmt-formatted Go structs and MigratedBackend command stubs.
func GenerateBackendGo(pkgName string, structs []RustStruct, commands []RustCommand) ([]byte, error) {
	out, _, err := generateBackendGoWithFallback(pkgName, structs, nil, nil, commands, false, false)
	return out, err
}

// GenerateBackendGoWithTypes emits gofmt-formatted Go structs, enum/type aliases,
// undefined external type fallbacks, and MigratedBackend command stubs.
func GenerateBackendGoWithTypes(pkgName string, structs []RustStruct, enums []RustEnum, typeAliases []RustTypeAlias, commands []RustCommand) ([]byte, []string, error) {
	return generateBackendGoWithFallback(pkgName, structs, enums, typeAliases, commands, false, false)
}

type normalizedCodegenPlan struct {
	plugins              []*sourcePlugin
	customSerializeTypes map[string]bool
	storage              []RustStruct
	states               []managedType
	structs              []RustStruct
	enums                []RustEnum
	typeAliases          []RustTypeAlias
	commands             []RustCommand
	argsStructMap        map[string]string
	declaredTypes        map[string]bool
	unresolved           []string
	channelID            bool
	warnings             []string
}

func normalizeCodegenInputs(structs []RustStruct, enums []RustEnum, aliases []RustTypeAlias, commands []RustCommand, appCommands bool) normalizedCodegenPlan {
	declared := map[string]bool{
		"MigratedBackend":       true,
		"MigratedCommandTarget": true,
	}
	var warnings []string

	var cleanStructs, storage []RustStruct
	for _, s := range structs {
		if s.Name == "" || declared[s.Name] {
			continue
		}
		declared[s.Name] = true
		if s.managed {
			storage = append(storage, s)
			continue
		}
		cp := s
		cp.Fields = make([]RustField, len(s.Fields))
		copy(cp.Fields, s.Fields)
		for i := range cp.Fields {
			if cp.Fields[i].GoType == "" || !IsValidGoType(cp.Fields[i].GoType) {
				warnings = append(warnings, fmt.Sprintf("struct %s.%s invalid Go type %q degraded to any", s.Name, cp.Fields[i].GoName, cp.Fields[i].GoType))
				cp.Fields[i].GoType = "any"
			}
			f := cp.Fields[i]
			if f.SkipSerializingIf != "" && !f.Skipped && !omitSerdeField(f) {
				warnings = append(warnings, fmt.Sprintf("struct %s.%s needs manual serialization for skip_serializing_if = %q", s.Name, f.GoName, f.SkipSerializingIf))
			}
		}
		cleanStructs = append(cleanStructs, cp)
	}

	var cleanEnums []RustEnum
	for _, e := range enums {
		if e.Name == "" || declared[e.Name] {
			continue
		}
		declared[e.Name] = true
		cleanEnums = append(cleanEnums, e)
	}

	var cleanAliases []RustTypeAlias
	for _, a := range aliases {
		if a.Name == "" || declared[a.Name] {
			continue
		}
		target := a.GoTarget
		if target == "" || !IsValidGoType(target) || target == a.Name {
			target = "any"
		}
		declared[a.Name] = true
		cp := a
		cp.GoTarget = target
		cleanAliases = append(cleanAliases, cp)
	}

	seenCmdNames := make(map[string]bool)
	methods := make(commandMethods)
	for _, rc := range commands {
		methods.reserve(rc.GoMethodName)
	}
	var cleanCmds []RustCommand
	argsStructMap := make(map[string]string)

	for _, cmd := range commands {
		if cmd.Name == "" || cmd.GoMethodName == "" {
			continue
		}
		// Distinct guarded arms produced by selectRegisteredCommands
		// are mutually exclusive on the build target.
		if seenCmdNames[cmd.Name] && cmd.platform == "" {
			continue
		}
		seenCmdNames[cmd.Name] = true
		cmd.GoMethodName = methods.take(cmd.GoMethodName)

		cp := cmd
		cp.InjectedParams = slices.Clone(cmd.InjectedParams)
		cp.Params = make([]RustParam, len(cmd.Params))
		copy(cp.Params, cmd.Params)
		for i := range cp.Params {
			if cp.Params[i].GoType == "" || !IsValidGoType(cp.Params[i].GoType) {
				warnings = append(warnings, fmt.Sprintf("command %s param %s invalid Go type %q degraded to any", cmd.Name, cp.Params[i].GoName, cp.Params[i].GoType))
				cp.Params[i].GoType = "any"
			}
		}
		if cp.GoReturn != "" && !IsValidGoType(cp.GoReturn) {
			warnings = append(warnings, fmt.Sprintf("command %s return type %q degraded to any", cmd.Name, cp.GoReturn))
			cp.GoReturn = "any"
		}

		if len(cp.Params) > 0 {
			argsName := pickUniqueArgsStructName(cp.GoMethodName, declared)
			declared[argsName] = true
			argsStructMap[cp.GoMethodName] = argsName
		}

		cleanCmds = append(cleanCmds, cp)
	}

	if appCommands {
		guardSerializeOnlyEnums(cleanEnums, cleanStructs)
		cleanStructs = bindTaggedEnums(cleanStructs, cleanEnums, declared)
		bindUnitEnums(cleanEnums, declared)
		cleanStructs = bindAppTuples(cleanStructs, cleanAliases, cleanCmds, declared)
	}

	// Collect all referenced Go type identifiers for the Guaranteed-Compile Safety Net.
	referenced := make(map[string]bool)
	for _, s := range cleanStructs {
		for _, f := range s.Fields {
			collectGoTypeIdents(f.GoType, referenced)
		}
	}
	for _, a := range cleanAliases {
		collectGoTypeIdents(a.GoTarget, referenced)
	}
	for _, cmd := range cleanCmds {
		for _, p := range cmd.Params {
			collectGoTypeIdents(p.GoType, referenced)
		}
		if cmd.GoReturn != "" {
			collectGoTypeIdents(cmd.GoReturn, referenced)
		}
	}

	// The IPC type may be nested in a struct, alias or collection. Only
	// supply it where the application did not declare its own type.
	channelID := appCommands && referenced["JavaScriptChannelId"] && !declared["JavaScriptChannelId"]
	if channelID {
		declared["JavaScriptChannelId"] = true
	}
	var unresolved []string
	for ident := range referenced {
		if isGoPredeclaredType(ident) || declared[ident] {
			continue
		}
		unresolved = append(unresolved, ident)
		declared[ident] = true
	}
	sort.Strings(unresolved)
	for _, ident := range unresolved {
		warnings = append(warnings, fmt.Sprintf("unresolved Rust type %q mapped to any", ident))
	}

	// The application codec also supports Rust's boolean map keys. Library
	// bindings use encoding/json, which only accepts strings and integers.
	sanitizeMapKeyTypes(cleanAliases, cleanStructs, cleanCmds, appCommands)

	var states []managedType
	if appCommands {
		var notes []string
		states, notes = bindCommandStates(cleanCmds, declared, slices.Concat(cleanStructs, storage), cleanEnums)
		warnings = append(warnings, notes...)
	}
	return normalizedCodegenPlan{
		storage:       storage,
		states:        states,
		structs:       cleanStructs,
		enums:         cleanEnums,
		typeAliases:   cleanAliases,
		commands:      cleanCmds,
		argsStructMap: argsStructMap,
		declaredTypes: declared,
		unresolved:    unresolved,
		channelID:     channelID,
		warnings:      warnings,
	}
}

func sanitizeMapKeyTypes(aliases []RustTypeAlias, structs []RustStruct, cmds []RustCommand, appCommands bool) {
	aliasMap := make(map[string]string, len(aliases))
	for _, a := range aliases {
		aliasMap[a.Name] = a.GoTarget
	}

	isJSONMapKeyIdent := func(name string) bool {
		switch name {
		case "bool":
			return appCommands
		case "string",
			"int", "int8", "int16", "int32", "int64",
			"uint", "uint8", "uint16", "uint32", "uint64",
			"byte", "rune":
			return true
		default:
			return false
		}
	}

	var isJSONKeyExpr func(expr ast.Expr, visiting map[string]bool) bool
	var isJSONKeyTypeStr func(t string, visiting map[string]bool) bool

	isJSONKeyTypeStr = func(t string, visiting map[string]bool) bool {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "", "package p\ntype _ "+strings.TrimSpace(t), 0)
		if err != nil {
			return false
		}
		for _, decl := range file.Decls {
			if gen, ok := decl.(*ast.GenDecl); ok {
				for _, spec := range gen.Specs {
					if ts, ok := spec.(*ast.TypeSpec); ok {
						return isJSONKeyExpr(ts.Type, visiting)
					}
				}
			}
		}
		return false
	}

	isJSONKeyExpr = func(expr ast.Expr, visiting map[string]bool) bool {
		switch e := expr.(type) {
		case *ast.ParenExpr:
			return isJSONKeyExpr(e.X, visiting)
		case *ast.Ident:
			if isJSONMapKeyIdent(e.Name) {
				return true
			}
			if visiting[e.Name] {
				return false
			}
			visiting[e.Name] = true
			defer delete(visiting, e.Name)
			if target, ok := aliasMap[e.Name]; ok {
				return isJSONKeyTypeStr(target, visiting)
			}
			// Structs, enums (= any), and unresolved types (= any) are not valid encoding/json map keys.
			return false
		default:
			return false
		}
	}

	rewrite := func(goType string) string {
		if !strings.Contains(goType, "map[") {
			return goType
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "", "package p\ntype _ "+strings.TrimSpace(goType), 0)
		if err != nil {
			return goType
		}
		changed := false
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				ast.Inspect(ts.Type, func(n ast.Node) bool {
					if mt, ok := n.(*ast.MapType); ok {
						if !isJSONKeyExpr(mt.Key, make(map[string]bool)) {
							mt.Key = ast.NewIdent("string")
							changed = true
						}
					}
					return true
				})
				if changed {
					var buf bytes.Buffer
					if fmtErr := format.Node(&buf, fset, ts.Type); fmtErr == nil {
						return buf.String()
					}
				}
			}
		}
		return goType
	}

	for i := range aliases {
		aliases[i].GoTarget = rewrite(aliases[i].GoTarget)
		aliasMap[aliases[i].Name] = aliases[i].GoTarget
	}
	for i := range structs {
		for j := range structs[i].Fields {
			structs[i].Fields[j].GoType = rewrite(structs[i].Fields[j].GoType)
		}
	}
	for i := range cmds {
		for j := range cmds[i].Params {
			cmds[i].Params[j].GoType = rewrite(cmds[i].Params[j].GoType)
		}
		if cmds[i].GoReturn != "" {
			cmds[i].GoReturn = rewrite(cmds[i].GoReturn)
		}
	}
}

func pickUniqueArgsStructName(goMethodName string, declared map[string]bool) string {
	cand := goMethodName + "Args"
	if !declared[cand] {
		return cand
	}
	cand = goMethodName + "CmdArgs"
	if !declared[cand] {
		return cand
	}
	for i := 2; ; i++ {
		numbered := fmt.Sprintf("%sCmdArgs%d", goMethodName, i)
		if !declared[numbered] {
			return numbered
		}
	}
}

func collectGoTypeIdents(goType string, out map[string]bool) {
	t := strings.TrimSpace(goType)
	if t == "" {
		return
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", "package p\ntype _ "+t, 0)
	if err != nil {
		return
	}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			ast.Inspect(ts.Type, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && id.Name != "" && id.Name != "_" {
					out[id.Name] = true
				}
				return true
			})
		}
	}
}

func isGoPredeclaredType(ident string) bool {
	switch ident {
	case "any", "bool", "byte", "comparable",
		"complex64", "complex128", "error",
		"float32", "float64",
		"int", "int8", "int16", "int32", "int64",
		"rune", "string",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr":
		return true
	default:
		return false
	}
}

func hasCommandChannels(commands []RustCommand) bool {
	for _, cmd := range commands {
		for _, p := range cmd.Params {
			if p.isChannel() {
				return true
			}
		}
	}
	return false
}

func generateBackendGoForScan(pkgName string, res RustScanResult, allowUnformattedFallback, appCommands bool) ([]byte, []string, error) {
	return generateBackendGoInternal(pkgName, res.Structs, res.Enums, res.TypeAliases, res.Commands, res.customSerializeTypes, allowUnformattedFallback, appCommands, res.sourcePlugins...)
}

func generateBackendGoWithFallback(
	pkgName string,
	structs []RustStruct,
	enums []RustEnum,
	typeAliases []RustTypeAlias,
	commands []RustCommand,
	allowUnformattedFallback, appCommands bool,
	plugins ...*sourcePlugin,
) ([]byte, []string, error) {
	return generateBackendGoInternal(pkgName, structs, enums, typeAliases, commands, nil, allowUnformattedFallback, appCommands, plugins...)
}

func generateBackendGoInternal(
	pkgName string,
	structs []RustStruct,
	enums []RustEnum,
	typeAliases []RustTypeAlias,
	commands []RustCommand,
	customSerializeTypes map[string]bool,
	allowUnformattedFallback, appCommands bool,
	plugins ...*sourcePlugin,
) ([]byte, []string, error) {
	plan := normalizeCodegenInputs(structs, enums, typeAliases, commands, appCommands)
	plan.customSerializeTypes = customSerializeTypes
	if appCommands {
		plan.plugins = plugins
		if len(plan.plugins) == 0 {
			plan.plugins = commandPlugins(plan.commands)
		}
		plan.platformFields()
	}
	var buf bytes.Buffer

	needsArgs := appCommands && plan.useSequenceTypes()
	for _, s := range plan.storage {
		for _, f := range s.Fields {
			needsArgs = needsArgs || strings.Contains(f.GoType, "tauricmd.")
		}
	}
	serde := planSerde(&plan, appCommands)
	needsArgs = needsArgs || plan.channelID || serde.strict || (appCommands && slices.ContainsFunc(plan.enums, func(e RustEnum) bool { return (!e.serializeOnly && len(e.Variants) > 0) || e.Tagged != nil }))
	var aliasedCommands []RustCommand
	needsJSONDecode := false
	needsRuntime := serde.target
	needsProfile := false
	if !appCommands {
		for _, cmd := range plan.commands {
			if cmd.Name != toLowerCamelCase(cmd.GoMethodName) {
				aliasedCommands = append(aliasedCommands, cmd)
			}
			if len(cmd.Params) > 0 {
				needsJSONDecode = true
			}
		}
	}
	if appCommands {
		for _, cmd := range plan.commands {
			needsProfile = needsProfile || strings.Contains(cmd.platform, developmentGuard)
			needsRuntime = needsRuntime || strings.Contains(cmd.platform, "runtime.GOOS") || strings.Contains(cmd.preserveOrder, "runtime.GOOS") || strings.Contains(cmd.floatRoundtrip, "runtime.GOOS") || strings.Contains(cmd.arbitraryPrecision, "runtime.GOOS")
			needsArgs = needsArgs || len(cmd.Params) > 0 || cmd.takesRequest() || cmd.webviewWindowIndex() >= 0 || cmd.hasBackendArgs() || cmd.ReturnsIPCResponse
		}
	}

	fmt.Fprintf(&buf, "// Generated by gouri migrate. Replace TODO stubs with real Go implementations.\n\n")
	fmt.Fprintf(&buf, "package %s\n\n", pkgName)

	buf.WriteString("import (\n")
	needsStrings := false
	for _, p := range plan.plugins {
		callbacks := maskRustLiterals(strings.Join(p.callbacks, "\n"))
		if p.setup != nil {
			callbacks += "\n" + maskRustLiterals(p.setup.body)
		}
		needsRuntime = needsRuntime || strings.Contains(callbacks, "runtime.GOOS") || strings.Contains(callbacks, "runtime.GOARCH")
		needsStrings = needsStrings || strings.Contains(callbacks, "strings.")
		needsArgs = needsArgs || strings.Contains(callbacks, "tauricmd.")
	}
	if needsStrings {
		buf.WriteString("\t\"strings\"\n")
	}
	if needsProfile || (appCommands && len(plan.plugins) != 0) {
		buf.WriteString("\tgourirt \"github.com/choism4/gouri/pkg/runtime\"\n")
	}
	if needsRuntime {
		buf.WriteString("\t\"runtime\"\n")
	}
	if needsJSONDecode || (!appCommands && len(plan.commands) > 0) {
		buf.WriteString("\t\"bytes\"\n")
	}
	if len(plan.commands) > 0 {
		buf.WriteString("\t\"context\"\n")
	}
	if serde.decode || len(plan.commands) > 0 {
		buf.WriteString("\t\"encoding/json\"\n")
	}
	buf.WriteString("\t\"github.com/choism4/gouri/pkg/core\"\n")
	if needsArgs {
		buf.WriteString("\t\"github.com/choism4/gouri/pkg/ipc/tauricmd\"\n")
	}
	if serde.encode || serde.marshalIPC {
		buf.WriteString("\t\"github.com/choism4/gouri/pkg/ipc\"\n")
	}
	buf.WriteString("\t\"fmt\"\n")
	buf.WriteString(")\n\n")

	knownStructs := make(map[string]RustStruct, len(plan.structs)+len(plan.storage))
	for _, s := range plan.storage {
		knownStructs[s.Name] = s
	}
	for _, s := range plan.structs {
		if s.SerdeName != "" {
			knownStructs[s.SerdeName] = s
			knownStructs[lastRustName(s.SerdeName)] = s
		}
		knownStructs[s.Name] = s
	}
	stateHint := newStateHintResolver(plan)

	var fallbackEnums []string
	for _, e := range plan.enums {
		fmt.Fprintf(&buf, "// %s was migrated from Rust enum in %s:%d.\n", e.Name, e.SourceFile, e.Line)
		if appCommands && e.Tagged != nil {
			serde.taggedEnum(&buf, e)
		} else if appCommands && (len(e.Variants) > 0 || len(e.serializeVariants) > 0) {
			emitUnitEnum(&buf, e)
		} else {
			formatFallbackEnumComments(&buf, e, knownStructs)
			fallbackEnums = append(fallbackEnums, e.Name)
			fmt.Fprintf(&buf, "type %s = any\n\n", e.Name)
		}
	}
	if len(fallbackEnums) > 0 {
		plan.warnings = append(plan.warnings, fmt.Sprintf("%d enum type(s) fell back to any and need review (%s)", len(fallbackEnums), strings.Join(fallbackEnums, ", ")))
	}

	for _, a := range plan.typeAliases {
		fmt.Fprintf(&buf, "// %s was migrated from type alias (%s) in %s:%d.\n", a.Name, a.RustTarget, a.SourceFile, a.Line)
		fmt.Fprintf(&buf, "type %s = %s\n\n", a.Name, a.GoTarget)
	}

	if plan.channelID {
		buf.WriteString("type JavaScriptChannelId = tauricmd.JavaScriptChannelID\n\n")
	}
	for _, ident := range plan.unresolved {
		if plan.customSerializeTypes[ident] {
			fmt.Fprintf(&buf, "// Custom impl serde::Serialize for %s: verify the exact JSON wire format manually.\n", ident)
			plan.warnings = append(plan.warnings, fmt.Sprintf("type %q has a custom impl serde::Serialize and was mapped to any; port its JSON manually", ident))
		} else {
			fmt.Fprintf(&buf, "// %s is an external or unresolved Rust type.\n", ident)
		}
		fmt.Fprintf(&buf, "type %s = any\n\n", ident)
	}

	// Reflective decoding of the argument record must use the same
	// scalar and version hints as the live command and nested structs.
	writeField := func(name, goType, rustType, tag, comment string) {
		extra := ""
		if appCommands {
			if hint := plan.scalarHint(rustType, goType); hint != "" {
				extra = fmt.Sprintf(" tauriInt:%q", hint)
			}
		}
		fmt.Fprintf(&buf, "\t%s %s `json:%q%s`%s\n", name, goType, tag, extra, comment)
	}
	var customFieldWarnings []string
	for _, s := range plan.structs {
		if s.tuple {
			plan.emitTuple(&buf, s)
			continue
		}
		fmt.Fprintf(&buf, "// %s was migrated from %s:%d.\n", s.Name, s.SourceFile, s.Line)
		if s.customSerialize {
			fmt.Fprintf(&buf, "// Custom impl serde::Serialize for %s: verify the exact JSON wire format manually.\n", s.Name)
			plan.warnings = append(plan.warnings, fmt.Sprintf("struct %q has a custom impl serde::Serialize; verify its JSON output manually", s.Name))
		}
		if appCommands && s.Shape != "" {
			serde.positionalStruct(&buf, s)
			continue
		}
		fmt.Fprintf(&buf, "type %s struct {\n", s.Name)
		for _, f := range s.Fields {
			goType := f.GoType
			var comments []string
			if !IsValidGoType(goType) {
				comments = append(comments, fmt.Sprintf("fallback from %s", f.RustType))
				goType = "any"
			}
			if f.customOutput && !f.Skipped && !f.SkipSerializing {
				attr := f.customOutputAttr
				if attr == "" {
					attr = "serialize_with/with"
				}
				comments = append(comments, fmt.Sprintf("custom serde %s; port JSON by hand", attr))
				customFieldWarnings = append(customFieldWarnings, fmt.Sprintf("%s.%s (%s)", s.Name, f.GoName, attr))
			} else if f.SkipSerializingIf != "" && !f.Skipped && !omitSerdeField(f) {
				comments = append(comments, fmt.Sprintf("unsupported serde skip_serializing_if = %q; port JSON by hand", f.SkipSerializingIf))
			}
			comment := ""
			if len(comments) > 0 {
				comment = " // " + strings.Join(comments, "; ")
			}
			tag := f.JSONName
			if f.Skipped || f.SkipSerializing || f.Flatten || f.platform != "" || f.explicitKey() {
				tag = "-"
			} else if omitSerdeField(f) {
				tag += ",omitempty"
			}
			writeField(f.GoName, goType, f.RustType, tag, comment)
		}
		buf.WriteString("}\n\n")
		serde.methods(&buf, s)
	}
	if len(customFieldWarnings) > 0 {
		plan.warnings = append(plan.warnings, fmt.Sprintf("%d struct field(s) use custom serde serialize_with/with and need manual JSON (%s)", len(customFieldWarnings), strings.Join(customFieldWarnings, ", ")))
	}

	for _, s := range plan.storage {
		fmt.Fprintf(&buf, "// %s holds application state from %s:%d.\ntype %s struct {\n", s.Name, s.SourceFile, s.Line, s.Name)
		for _, f := range s.Fields {
			fmt.Fprintf(&buf, "%s %s\n", f.GoName, f.GoType)
		}
		buf.WriteString("}\n\n")
	}
	for _, t := range plan.states {
		fmt.Fprintf(&buf, "// %s holds application state for Rust %s. Port its fields here.\ntype %s struct{}\n\n", t.name, collapseSpaces(t.rust), t.name)
	}
	buf.WriteString("// MigratedBackend hosts Go command stubs migrated from Tauri #[tauri::command] handlers.\n")
	buf.WriteString("//\n")
	buf.WriteString("// RegisterMigratedCommands binds these methods to a Gouri app or IPC router.\n")
	buf.WriteString("//\n")
	buf.WriteString("//\tif err := RegisterMigratedCommands(app, &MigratedBackend{}); err != nil {\n")
	buf.WriteString("//\t\treturn err\n")
	buf.WriteString("//\t}\n")
	buf.WriteString("type MigratedBackend struct {\n")
	if appCommands {
		buf.WriteString("\tapp core.App // The application that owns the invoking page.\n")
	}
	if hasCommandChannels(plan.commands) {
		buf.WriteString("\twindowEval func(label, js string) error\n")
		if appCommands {
			// An older, preserved main.go has a helper that cannot take
			// ownership from the scope. Keep its streams caller-managed.
			buf.WriteString("\ttrackChannels bool\n")
		}
	}
	buf.WriteString("}\n\n")

	if appCommands {
		emitAppCommands(&buf, plan)
	} else {
		emitStructCommands(&buf, plan, aliasedCommands)
	}

	for _, cmd := range plan.commands {
		argsStruct := plan.argsStructMap[cmd.GoMethodName]
		if len(cmd.Params) > 0 {
			fmt.Fprintf(&buf, "// %s holds the JSON arguments for the %q command.\n", argsStruct, cmd.Name)
			fmt.Fprintf(&buf, "type %s struct {\n", argsStruct)
			for _, p := range cmd.Params {
				goType := p.GoType
				comment := ""
				if !IsValidGoType(goType) {
					comment = fmt.Sprintf(" // fallback from %s", p.RustType)
					goType = "any"
				}
				tag := p.JSONName
				if tag != "" && tag != "-" && omitOption(p.Optional, goType, p.RustType) {
					tag += ",omitempty"
				}
				writeField(p.GoName, goType, p.RustType, tag, comment)
			}
			buf.WriteString("}\n\n")
		}

		fmt.Fprintf(&buf, "// %s is a stub for the Tauri command %q (%s:%d).\n", cmd.GoMethodName, cmd.Name, cmd.SourceFile, cmd.Line)
		sigParams := "ctx context.Context"
		if len(cmd.Params) > 0 {
			sigParams += fmt.Sprintf(", args %s", argsStruct)
		}
		if appCommands {
			for _, ip := range cmd.InjectedParams {
				if typ := ip.backendType(); typ != "" {
					sigParams += ", " + ip.GoName + " " + typ
				}
			}
		}
		if cmd.GoReturn != "" {
			fmt.Fprintf(&buf, "func (b *MigratedBackend) %s(%s) (%s, error) {\n", cmd.GoMethodName, sigParams, cmd.GoReturn)
		} else {
			fmt.Fprintf(&buf, "func (b *MigratedBackend) %s(%s) error {\n", cmd.GoMethodName, sigParams)
		}

		for _, p := range cmd.Params {
			if p.isChannel() {
				if pkgName == "main" {
					fmt.Fprintf(&buf, "\t// Open with b.openChannel(ctx, args.%s). Call Send for each update and Close when the stream ends.\n", p.GoName)
				} else {
					fmt.Fprintf(&buf, "\t// Pass args.%s to ipc.ParseChannel with the calling window as sender.\n", p.GoName)
				}
				if appCommands && isByteSliceChannelRustType(p.RustType) {
					buf.WriteString("\t// Stream raw bytes as a JSON array with ch.Send(tauricmd.Bytes(chunk)).\n")
				} else if appCommands {
					if hint := channelEnumSendHint(p.RustType, plan.enums); hint != "" {
						fmt.Fprintf(&buf, "\t// %s\n", hint)
					}
				}
			}
		}
		if appCommands && cmd.ReturnsResult {
			buf.WriteString("\t// Use tauricmd.Reject(value) to reject with a structured JSON value.\n")
		}
		if appCommands && cmd.ReturnsIPCResponse {
			buf.WriteString("\t// Return []byte for an ArrayBuffer or a string containing serialized JSON.\n")
		}
		if appCommands && cmd.takesRequest() {
			buf.WriteString("\t// Read the original body with tauricmd.RequestFromContext(ctx) and headers with ipc.HeaderFromContext(ctx, name).\n")
		}
		if len(cmd.InjectedParams) > 0 {
			var skipped []string
			for _, ip := range cmd.InjectedParams {
				if appCommands {
					switch ip.injectedKind {
					case "Request", "CommandScope", "GlobalScope":
						continue
					case "State":
						if strings.HasPrefix(ip.GoType, "tauricmd.Mutex[") || strings.HasPrefix(ip.GoType, "tauricmd.AsyncMutex[") {
							fmt.Fprintf(&buf, "\t// Lock %s: mu := %s.Inner(); mu.Lock(); defer mu.Unlock(); _ = mu.Value\n", ip.GoName, ip.GoName)
						} else if strings.HasPrefix(ip.GoType, "tauricmd.RwLock[") || strings.HasPrefix(ip.GoType, "tauricmd.AsyncRwLock[") {
							hasRead, hasWrite := detectRwLockAccess(cmd.body, ip.RustName)
							if hasRead {
								fmt.Fprintf(&buf, "\t// Read lock %s: mu := %s.Inner(); mu.RLock(); defer mu.RUnlock(); _ = mu.Value\n", ip.GoName, ip.GoName)
							}
							if hasWrite {
								fmt.Fprintf(&buf, "\t// Write lock %s: mu := %s.Inner(); mu.Lock(); defer mu.Unlock(); _ = mu.Value\n", ip.GoName, ip.GoName)
							}
						}
						continue
					case "AppHandle":
						fmt.Fprintf(&buf, "\t// Use b.app for the injected AppHandle %s.\n", ip.RustName)
						continue
					case "Window", "WebviewWindow", "Webview":
						fmt.Fprintf(&buf, "\t// For the desktop %s %s use win, err := gourirt.%sFromContext(ctx) // (%s, error)\n", ip.injectedKind, ip.RustName, ip.injectedKind, ip.injectedKind)
						continue
					}
				}
				skipped = append(skipped, fmt.Sprintf("%s (%s)", ip.RustName, ip.RustType))
			}
			if len(skipped) > 0 {
				fmt.Fprintf(&buf, "\t// Skipped Tauri runtime params: %s\n", strings.Join(skipped, ", "))
			}
		}
		if appCommands {
			writeBodyCallHints(&buf, cmd, stateHint)
		}
		fmt.Fprintf(&buf, "\t// TODO(gouri-migrate): port logic from %s:%d\n", cmd.SourceFile, cmd.Line)
		buf.WriteString("\t_ = ctx\n")
		if len(cmd.Params) > 0 {
			buf.WriteString("\t_ = args\n")
		}
		if cmd.GoReturn != "" {
			fmt.Fprintf(&buf, "\tvar zero %s\n", cmd.GoReturn)
			fmt.Fprintf(&buf, "\treturn zero, fmt.Errorf(%q)\n", "not implemented: "+strings.ReplaceAll(cmd.Name, "%", "%%"))
		} else {
			fmt.Fprintf(&buf, "\treturn fmt.Errorf(%q)\n", "not implemented: "+strings.ReplaceAll(cmd.Name, "%", "%%"))
		}
		buf.WriteString("}\n\n")
	}

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		diag := fmt.Sprintf("gofmt backend_migrated.go: %v", err)
		if allowUnformattedFallback {
			plan.warnings = append(plan.warnings, diag)
			return buf.Bytes(), plan.warnings, nil
		}
		return nil, plan.warnings, fmt.Errorf("%s", diag)
	}
	return formatted, plan.warnings, nil
}

// Standalone generated libraries bind each command and alias directly through
// Bind without BindStruct reflection or MethodByName.
func emitStructCommands(buf *bytes.Buffer, plan normalizedCodegenPlan, aliasedCommands []RustCommand) {
	buf.WriteString("// MigratedCommandTarget is satisfied by core.App and *ipc.Router.\n")
	buf.WriteString("type MigratedCommandTarget interface {\n")
	buf.WriteString("\tBind(command string, handler core.InvokeHandler)\n")
	buf.WriteString("}\n\n")

	buf.WriteString("// MigratedCommandAliases maps original Tauri command names (such as snake_case\n")
	buf.WriteString("// identifiers) to the lowerCamelCase names registered by RegisterMigratedCommands.\n")
	buf.WriteString("func MigratedCommandAliases() map[string]string {\n")
	if len(aliasedCommands) == 0 {
		buf.WriteString("\treturn map[string]string{}\n")
	} else {
		buf.WriteString("\treturn map[string]string{\n")
		for _, cmd := range aliasedCommands {
			fmt.Fprintf(buf, "\t\t%q: %q,\n", cmd.Name, toLowerCamelCase(cmd.GoMethodName))
		}
		buf.WriteString("\t}\n")
	}
	buf.WriteString("}\n\n")

	buf.WriteString("// RegisterMigratedCommands binds every migrated backend command under its\n")
	buf.WriteString("// lowerCamelCase name first, then registers legacy Tauri aliases (such as\n")
	buf.WriteString("// snake_case names) directly via target.Bind without reflection.\n")
	buf.WriteString("func RegisterMigratedCommands(target MigratedCommandTarget, backend *MigratedBackend) error {\n")
	buf.WriteString("\tif target == nil {\n")
	buf.WriteString("\t\treturn fmt.Errorf(\"target must not be nil\")\n")
	buf.WriteString("\t}\n")
	buf.WriteString("\tif backend == nil {\n")
	buf.WriteString("\t\treturn fmt.Errorf(\"ERR_INVALID_TARGET: receiver pointer must not be nil\")\n")
	buf.WriteString("\t}\n")
	// Bind all lowerCamelCase names first, matching the historical BindStruct pass.
	for _, cmd := range plan.commands {
		camel := toLowerCamelCase(cmd.GoMethodName)
		if len(cmd.Params) > 0 {
			argsStruct := plan.argsStructMap[cmd.GoMethodName]
			fmt.Fprintf(buf, "\ttarget.Bind(%q, func(ctx context.Context, payload json.RawMessage) (any, error) {\n", camel)
			fmt.Fprintf(buf, "\t\targs, err := unmarshalMigratedArg[%s](%q, payload)\n", argsStruct, cmd.GoMethodName)
			buf.WriteString("\t\tif err != nil {\n")
			buf.WriteString("\t\t\treturn nil, err\n")
			buf.WriteString("\t\t}\n")
			if cmd.GoReturn != "" {
				fmt.Fprintf(buf, "\t\treturn backend.%s(ctx, args)\n", cmd.GoMethodName)
			} else {
				fmt.Fprintf(buf, "\t\treturn nil, backend.%s(ctx, args)\n", cmd.GoMethodName)
			}
			buf.WriteString("\t})\n")
		} else {
			fmt.Fprintf(buf, "\ttarget.Bind(%q, func(ctx context.Context, payload json.RawMessage) (any, error) {\n", camel)
			fmt.Fprintf(buf, "\t\tif err := validateMigratedNoArgs(%q, payload); err != nil {\n", cmd.GoMethodName)
			buf.WriteString("\t\t\treturn nil, err\n")
			buf.WriteString("\t\t}\n")
			if cmd.GoReturn != "" {
				fmt.Fprintf(buf, "\t\treturn backend.%s(ctx)\n", cmd.GoMethodName)
			} else {
				fmt.Fprintf(buf, "\t\treturn nil, backend.%s(ctx)\n", cmd.GoMethodName)
			}
			buf.WriteString("\t})\n")
		}
	}
	// Bind all legacy aliases second so aliases keep winning over camelCase collisions,
	// and preserve the historical alias decoder (missing payload and null -> zero value).
	for _, cmd := range aliasedCommands {
		if len(cmd.Params) > 0 {
			argsStruct := plan.argsStructMap[cmd.GoMethodName]
			fmt.Fprintf(buf, "\ttarget.Bind(%q, func(ctx context.Context, payload json.RawMessage) (any, error) {\n", cmd.Name)
			fmt.Fprintf(buf, "\t\tvar args %s\n", argsStruct)
			buf.WriteString("\t\tif trimmed := bytes.TrimSpace(payload); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte(\"null\")) {\n")
			buf.WriteString("\t\t\tif err := json.Unmarshal(trimmed, &args); err != nil {\n")
			buf.WriteString("\t\t\t\treturn nil, err\n")
			buf.WriteString("\t\t\t}\n")
			buf.WriteString("\t\t}\n")
			if cmd.GoReturn != "" {
				fmt.Fprintf(buf, "\t\treturn backend.%s(ctx, args)\n", cmd.GoMethodName)
			} else {
				fmt.Fprintf(buf, "\t\treturn nil, backend.%s(ctx, args)\n", cmd.GoMethodName)
			}
			buf.WriteString("\t})\n")
		} else {
			fmt.Fprintf(buf, "\ttarget.Bind(%q, func(ctx context.Context, _ json.RawMessage) (any, error) {\n", cmd.Name)
			if cmd.GoReturn != "" {
				fmt.Fprintf(buf, "\t\treturn backend.%s(ctx)\n", cmd.GoMethodName)
			} else {
				fmt.Fprintf(buf, "\t\treturn nil, backend.%s(ctx)\n", cmd.GoMethodName)
			}
			buf.WriteString("\t})\n")
		}
	}
	buf.WriteString("\treturn nil\n")
	buf.WriteString("}\n\n")

	if len(plan.commands) > 0 {
		buf.WriteString(`func validateMigratedNoArgs(methodName string, payload json.RawMessage) error {
	raw := bytes.TrimSpace(payload)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	if raw[0] == '{' {
		var obj map[string]json.RawMessage
		if json.Unmarshal(raw, &obj) == nil && len(obj) == 0 {
			return nil
		}
	}
	if raw[0] == '[' {
		var arr []json.RawMessage
		if json.Unmarshal(raw, &arr) == nil && len(arr) == 0 {
			return nil
		}
	}
	return fmt.Errorf("ERR_INVALID_ARGS: method %s takes no arguments", methodName)
}

func unmarshalMigratedArg[Args any](methodName string, payload json.RawMessage) (Args, error) {
	var zero Args
	raw := bytes.TrimSpace(payload)
	if len(raw) == 0 {
		return zero, fmt.Errorf("ERR_INVALID_ARGS: method %s requires 1 argument", methodName)
	}
	var args Args
	directErr := json.Unmarshal(raw, &args)
	if directErr == nil {
		return args, nil
	}
	if raw[0] == '[' {
		var elems []json.RawMessage
		if err := json.Unmarshal(raw, &elems); err == nil {
			if len(elems) != 1 {
				return zero, fmt.Errorf("ERR_INVALID_ARGS: method %s invalid argument: expected 1 element in array, got %d", methodName, len(elems))
			}
			var elemVal Args
			if err := json.Unmarshal(elems[0], &elemVal); err != nil {
				return zero, fmt.Errorf("ERR_INVALID_ARGS: method %s invalid argument: %w", methodName, err)
			}
			return elemVal, nil
		}
	}
	if raw[0] == '{' {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err == nil {
			if len(obj) != 1 {
				return zero, fmt.Errorf("ERR_INVALID_ARGS: method %s invalid argument: expected single-field JSON object, got %d fields", methodName, len(obj))
			}
			for _, fieldRaw := range obj {
				var fieldVal Args
				if err := json.Unmarshal(fieldRaw, &fieldVal); err != nil {
					return zero, fmt.Errorf("ERR_INVALID_ARGS: method %s invalid argument: %w", methodName, err)
				}
				return fieldVal, nil
			}
		}
	}
	return zero, fmt.Errorf("ERR_INVALID_ARGS: method %s invalid argument: %w", methodName, directErr)
}

`)
	}
}

// None is serialized as JSON null by default. Unlike optional command
// arguments, fields are omitted only when the Rust serializer says so.
func omitSerdeField(f RustField) bool {
	if f.Skipped {
		return false
	}
	pred := strings.TrimPrefix(f.SkipSerializingIf, "::")
	switch pred {
	case "Option::is_none", "std::option::Option::is_none", "core::option::Option::is_none":
		return omitOption(f.Optional, f.GoType, f.RustType)
	case "String::is_empty", "std::string::String::is_empty", "str::is_empty":
		return f.GoType == "string"
	case "std::ops::Not::not", "core::ops::Not::not":
		return f.GoType == "bool"
	case "Vec::is_empty", "std::vec::Vec::is_empty":
		return strings.HasPrefix(f.GoType, "[]") || f.GoType == "tauricmd.Bytes"
	}
	switch strings.TrimPrefix(pred, "std::collections::") {
	case "HashMap::is_empty", "BTreeMap::is_empty":
		return strings.HasPrefix(f.GoType, "map[")
	case "HashSet::is_empty", "BTreeSet::is_empty", "VecDeque::is_empty":
		return strings.HasPrefix(f.GoType, "[]") || f.GoType == "tauricmd.Bytes" || strings.HasPrefix(f.GoType, "tauricmd.BTreeSet[")
	}
	return false
}

func omitOption(optional bool, goType, rustType string) bool {
	if !optional {
		return false
	}
	// Only Option<...> pointer fields (*T) may carry ,omitempty; non-optional
	// slices ([]T from Vec<T>) must never be omitted as undefined when empty.
	if !strings.HasPrefix(strings.TrimSpace(goType), "*") {
		return false
	}
	if rt := strings.TrimSpace(rustType); rt != "" && !isRustOptionType(rt) {
		return false
	}
	return true
}

func isRustOptionType(rustType string) bool {
	t := stripRustRefAndLifetime(collapseSpaces(rustType))
	_, ok := unwrapGenericType(t, "Option", "std::option::Option", "core::option::Option")
	return ok
}

// GenerateBackendTestGo emits a gofmt-formatted test suite verifying all migrated
// structs and command signatures without invoking application code.
func GenerateBackendTestGo(pkgName string, structs []RustStruct, commands []RustCommand) ([]byte, error) {
	out, _, err := generateBackendTestGoWithFallback(pkgName, structs, nil, nil, commands, false)
	return out, err
}

func generateBackendTestGoWithFallback(
	pkgName string,
	structs []RustStruct,
	enums []RustEnum,
	typeAliases []RustTypeAlias,
	commands []RustCommand,
	allowUnformattedFallback bool,
) ([]byte, []string, error) {
	return generateBackendTests(pkgName, structs, enums, typeAliases, commands, allowUnformattedFallback, false)
}

func generateBackendTests(pkgName string, structs []RustStruct, enums []RustEnum, typeAliases []RustTypeAlias, commands []RustCommand, allowUnformattedFallback, appCommands bool) ([]byte, []string, error) {
	plan := normalizeCodegenInputs(structs, enums, typeAliases, commands, appCommands)
	var buf bytes.Buffer
	var warnings []string
	var inputs testInputs
	if appCommands {
		plan.platformFields()
		plan.useSequenceTypes()
		inputs = commandTestInputs(&plan)
	}
	samples := testSamples(&plan)

	var bodyBuf bytes.Buffer
	if len(plan.structs) == 0 && len(plan.commands) == 0 {
		bodyBuf.WriteString("func TestMigratedBackendCompiles(t *testing.T) {\n")
		bodyBuf.WriteString("\tvar _ MigratedBackend\n")
		bodyBuf.WriteString("}\n")
	}

	if len(plan.structs) > 0 {
		serOnly := serializeOnlyStructSet(plan)
		bodyBuf.WriteString("func TestMigratedStructsJSON(t *testing.T) {\n")
		for _, s := range plan.structs {
			fmt.Fprintf(&bodyBuf, "\tt.Run(%q, func(t *testing.T) {\n", s.Name)
			fmt.Fprintf(&bodyBuf, "\t\tvar in %s\n", s.Name)
			samples(&bodyBuf, "in", s.Name, "")
			if appCommands && serOnly[s.Name] {
				fmt.Fprintf(&bodyBuf, "\t\tif _, err := ipc.MarshalTauriJSON(in); err != nil {\n\t\t\tt.Fatalf(\"marshal %s: %%v\", err)\n\t\t}\n", s.Name)
			} else if appCommands {
				inputs.roundTrip(&bodyBuf, "in", "out", s.Name)
			} else {
				bodyBuf.WriteString("\t\traw, err := json.Marshal(in)\n")
				bodyBuf.WriteString("\t\tif err != nil {\n")
				fmt.Fprintf(&bodyBuf, "\t\t\tt.Fatalf(\"marshal %s: %%v\", err)\n", s.Name)
				bodyBuf.WriteString("\t\t}\n")
				fmt.Fprintf(&bodyBuf, "\t\tvar out %s\n", s.Name)
				bodyBuf.WriteString("\t\tif err := json.Unmarshal(raw, &out); err != nil {\n")
				fmt.Fprintf(&bodyBuf, "\t\t\tt.Fatalf(\"unmarshal %s: %%v\", err)\n", s.Name)
				bodyBuf.WriteString("\t\t}\n")
			}
			bodyBuf.WriteString("\t})\n")
		}
		bodyBuf.WriteString("}\n\n")
	}

	for _, cmd := range plan.commands {
		fmt.Fprintf(&bodyBuf, "func Test%sCommand(t *testing.T) {\n", cmd.GoMethodName)
		params := "*MigratedBackend, context.Context"
		if len(cmd.Params) > 0 {
			argsStruct := plan.argsStructMap[cmd.GoMethodName]
			fmt.Fprintf(&bodyBuf, "\tvar input %s\n", argsStruct)
			for _, p := range cmd.Params {
				samples(&bodyBuf, "input."+p.GoName, p.GoType, p.RustType)
			}
			if appCommands {
				inputs.roundTrip(&bodyBuf, "input", "decoded", argsStruct)
			} else {
				bodyBuf.WriteString("\traw, err := json.Marshal(input)\n")
				bodyBuf.WriteString("\tif err != nil {\n")
				fmt.Fprintf(&bodyBuf, "\t\tt.Fatalf(\"marshal %s: %%v\", err)\n", argsStruct)
				bodyBuf.WriteString("\t}\n")
				fmt.Fprintf(&bodyBuf, "\tvar decoded %s\n", argsStruct)
				bodyBuf.WriteString("\tif err := json.Unmarshal(raw, &decoded); err != nil {\n")
				fmt.Fprintf(&bodyBuf, "\t\tt.Fatalf(\"unmarshal %s: %%v\", err)\n", argsStruct)
				bodyBuf.WriteString("\t}\n")
			}
			params += ", " + argsStruct
		}
		if appCommands {
			for _, ip := range cmd.InjectedParams {
				if typ := ip.backendType(); typ != "" {
					params += ", " + typ
				}
			}
		}
		// Ported handlers may write files or require a live application. Check
		// their signatures without running them as part of go test.
		result := "error"
		if cmd.GoReturn != "" {
			result = "(" + cmd.GoReturn + ", error)"
		}
		fmt.Fprintf(&bodyBuf, "\tvar _ func(%s) %s = (*MigratedBackend).%s\n", params, result, cmd.GoMethodName)
		bodyBuf.WriteString("}\n\n")
	}

	bodyBytes := bodyBuf.Bytes()
	fmt.Fprintf(&buf, "// Generated by gouri migrate. Verifies migrated structs and command signatures.\n\n")
	fmt.Fprintf(&buf, "package %s\n\n", pkgName)

	buf.WriteString("import (\n")
	if len(plan.commands) > 0 {
		buf.WriteString("\t\"context\"\n")
	}
	if inputs.target && bytes.Contains(bodyBytes, []byte("runtime.")) {
		buf.WriteString("\"runtime\"\n")
	}
	if appCommands && bytes.Contains(bodyBytes, []byte("ipc.")) {
		buf.WriteString("\"github.com/choism4/gouri/pkg/ipc\"\n")
	}
	if appCommands && bytes.Contains(bodyBytes, []byte("tauricmd.")) {
		buf.WriteString("\"github.com/choism4/gouri/pkg/ipc/tauricmd\"\n")
	}
	if !appCommands && bytes.Contains(bodyBytes, []byte("json.")) {
		buf.WriteString("\t\"encoding/json\"\n")
	}
	buf.WriteString("\t\"testing\"\n")
	buf.WriteString(")\n\n")
	buf.Write(bodyBytes)

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		diag := fmt.Sprintf("gofmt backend_migrated_test.go: %v", err)
		if allowUnformattedFallback {
			warnings = append(warnings, diag)
			return buf.Bytes(), warnings, nil
		}
		return nil, warnings, fmt.Errorf("%s", diag)
	}
	return formatted, warnings, nil
}

func isValidGoPackageName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		ch := name[i]
		isLetter := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
		isDigit := ch >= '0' && ch <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}

type stateHintResolver struct {
	exact     map[string]string
	short     map[string]string
	ambiguous map[string]bool
	structs   map[string]bool
}

func newStateHintResolver(plan normalizedCodegenPlan) stateHintResolver {
	r := stateHintResolver{
		exact:     map[string]string{},
		short:     map[string]string{},
		ambiguous: map[string]bool{},
		structs:   map[string]bool{},
	}
	record := func(rust, goType string) {
		rust = strings.TrimSpace(rust)
		if rust == "" || goType == "" {
			return
		}
		if prev, ok := r.exact[rust]; ok && prev != goType {
			r.exact[rust] = ""
		} else if !ok {
			r.exact[rust] = goType
		}
		shortKey := rustShortTypeKey(rust)
		if shortKey == "" {
			return
		}
		if prev, ok := r.short[shortKey]; ok && prev != goType {
			r.ambiguous[shortKey] = true
			delete(r.short, shortKey)
		} else if !r.ambiguous[shortKey] {
			r.short[shortKey] = goType
		}
	}
	for _, s := range plan.structs {
		r.structs[s.Name] = true
		record(s.Name, s.Name)
		if s.SerdeName != "" {
			record(s.SerdeName, s.Name)
		}
	}
	for _, e := range plan.enums {
		record(e.Name, e.Name)
		if e.RustName != "" {
			record(e.RustName, e.Name)
		}
	}
	for _, s := range plan.storage {
		record(s.Name, s.Name)
		if s.SerdeName != "" {
			record(s.SerdeName, s.Name)
		}
	}
	for _, st := range plan.states {
		record(st.rust, st.name)
	}
	for _, cmd := range plan.commands {
		for _, ip := range cmd.InjectedParams {
			if ip.injectedKind != "State" || ip.GoType == "" {
				continue
			}
			key := ip.bindingExpr
			if key == "" {
				key = ip.RustType
			}
			record(key, ip.GoType)
			if inner := unwrapStateParamRustType(ip.RustType); inner != "" {
				record(inner, ip.GoType)
			}
			if ip.RustType != "" && ip.RustType != key {
				record(ip.RustType, ip.GoType)
			}
		}
	}
	return r
}

func unwrapStateParamRustType(rust string) string {
	s := strings.TrimSpace(rust)
	s = strings.TrimPrefix(s, "tauri::")
	if inner, ok := unwrapGenericType(s, "State"); ok {
		parts := splitTopLevel(inner, ',')
		if len(parts) > 0 {
			return collapseSpaces(strings.TrimSpace(parts[len(parts)-1]))
		}
	}
	return ""
}

func rustShortTypeKey(rust string) string {
	s := strings.TrimSpace(rust)
	if s == "" {
		return ""
	}
	if base, rest, ok := strings.Cut(s, "<"); ok && strings.HasSuffix(rest, ">") {
		inner := strings.TrimSuffix(rest, ">")
		parts := splitTopLevel(inner, ',')
		for i, p := range parts {
			parts[i] = rustShortTypeKey(p)
		}
		return lastRustName(strings.TrimSpace(base)) + "<" + strings.Join(parts, ", ") + ">"
	}
	return lastRustName(s)
}

func (r stateHintResolver) resolve(rawRust string) (string, bool) {
	rust := collapseSpaces(strings.TrimSpace(rawRust))
	if rust == "" {
		return "", false
	}
	if t := managedScalar(rust); t != "" {
		return t, true
	}
	if goType := r.exact[rust]; goType != "" {
		return goType, true
	}
	if goType := r.short[rustShortTypeKey(rust)]; goType != "" {
		return goType, true
	}
	if inner, ok := unwrapGenericType(rust, rustOption); ok {
		if goInner, ok := r.resolve(inner); ok {
			return "*" + goInner, true
		}
		return "", false
	}
	if inner, ok := unwrapGenericType(rust, "std::vec::Vec"); ok {
		if goInner, ok := r.resolve(inner); ok {
			return managedSliceType(goInner), true
		}
		return "", false
	}
	if inner, ok := unwrapGenericType(rust, "Vec"); ok {
		if goInner, ok := r.resolve(inner); ok {
			return managedSliceType(goInner), true
		}
		return "", false
	}
	if base, _, generic := strings.Cut(rust, "<"); generic {
		if wrapper := stateWrapper(base); wrapper != "" {
			if inner, ok := unwrapGenericType(rust, base); ok {
				if goInner, ok := r.resolve(inner); ok {
					return "tauricmd." + wrapper + "[" + goInner + "]", true
				}
			}
		}
	}
	return "", false
}

type tauriReceiver struct {
	kind       string // "app", "Window", "WebviewWindow", "Webview"
	lookupFunc string // non-empty for get_webview_window / get_window / get_webview locals
	labelExpr  string // Go expression for lookup label when lookupFunc != ""
}

func (r tauriReceiver) isWindowLike() bool {
	return r.kind == "Window" || r.kind == "WebviewWindow" || r.kind == "Webview"
}

var (
	reLetAppHandle   = regexp.MustCompile(`\blet\s+(?:mut\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*([A-Za-z_][A-Za-z0-9_]*)\s*\.\s*app_handle\s*\(\s*\)`)
	reLetSetupHandle = regexp.MustCompile(`\blet\s+(?:mut\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*([A-Za-z_][A-Za-z0-9_]*)\s*\.\s*(?:app_)?handle\s*\(\s*\)`)
	reLetGetWindow   = regexp.MustCompile(`(?:let\s+(?:mut\s+)?|if\s+let\s+Some\s*\()\s*([A-Za-z_][A-Za-z0-9_]*)\s*\)?\s*=\s*([A-Za-z_][A-Za-z0-9_]*)\s*\.\s*(get_webview_window|get_window|get_webview)\s*\(([^)]*)\)`)
	reHintEmit       = regexp.MustCompile(`\bemit\s*\(`)
	reHintEmitTo     = regexp.MustCompile(`\bemit_to\s*\(`)
	reHintEmitFilter = regexp.MustCompile(`\bemit_filter\s*\(`)
	reHintListen     = regexp.MustCompile(`\blisten\s*\(`)
	reHintOnce       = regexp.MustCompile(`\bonce\s*\(`)
	reHintState      = regexp.MustCompile(`\b(?:try_state|state)\s*::<\s*([^;]+?)\s*>\s*\(\s*\)`)
	reHintStateCall  = regexp.MustCompile(`\b(?:try_state|state)\s*\(`)
	reHintPathRes    = regexp.MustCompile(`\bpath\s*\([^)]*\)\s*\.resolve\s*\(`)
	reHintPathDir    = regexp.MustCompile(`\bpath\s*\([^)]*\)\s*\.\s*([a-z_]+_dir)\s*\(\s*\)`)
	reHintSidecar    = regexp.MustCompile(`\bshell\s*\([^)]*\)\s*\.sidecar\s*\(`)
	reHintTrayByID   = regexp.MustCompile(`\btray_by_id\s*\(`)
	reHintMenu       = regexp.MustCompile(`\bmenu\s*\(\s*\)`)
	reHintAppHandle  = regexp.MustCompile(`\bapp_handle\s*\(\s*\)`)
	reHintManage     = regexp.MustCompile(`\bmanage\s*\(`)
	reHintDefaultArg = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_:]*)\s*::\s*default\s*\(\s*\)$`)
	reHintSpawn      = regexp.MustCompile(`\b(?:(?:std\s*::\s*)?thread|(?:tauri\s*::\s*)?async_runtime)\s*::\s*spawn\s*\(`)
	reHintWinOp      = regexp.MustCompile(`\b(show|hide|set_title|eval)\s*\(`)
	reLetBeforeVar   = regexp.MustCompile(`\blet\s+(?:mut\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*$`)
	reHintIntLit     = regexp.MustCompile(`^-?[0-9]+$`)
)

func collectTauriReceivers(cmd RustCommand, rawBody, masked string) map[string]tauriReceiver {
	recvs := map[string]tauriReceiver{}
	for _, ip := range cmd.InjectedParams {
		switch ip.injectedKind {
		case "AppHandle":
			recvs[ip.RustName] = tauriReceiver{kind: "app"}
		case "Window", "WebviewWindow", "Webview":
			recvs[ip.RustName] = tauriReceiver{kind: ip.injectedKind}
		}
	}
	return collectTauriReceiversFrom(recvs, rawBody, masked, false)
}

func collectTauriReceiversFrom(recvs map[string]tauriReceiver, rawBody, masked string, allowHandleMethod bool) map[string]tauriReceiver {
	if len(recvs) == 0 {
		return recvs
	}
	letHandle := reLetAppHandle
	if allowHandleMethod {
		letHandle = reLetSetupHandle
	}
	// Resolve chained bindings (e.g. let h = window.app_handle(); let w = h.get_webview_window("x")).
	for pass := 0; pass < 3; pass++ {
		changed := false
		for _, m := range letHandle.FindAllStringSubmatch(masked, -1) {
			name, src := m[1], m[2]
			if _, ok := recvs[src]; ok {
				if _, exists := recvs[name]; !exists {
					recvs[name] = tauriReceiver{kind: "app"}
					changed = true
				}
			}
		}
		for _, m := range reLetGetWindow.FindAllStringSubmatchIndex(masked, -1) {
			name := masked[m[2]:m[3]]
			src := masked[m[4]:m[5]]
			method := masked[m[6]:m[7]]
			rawArg := strings.TrimSpace(rawBody[m[8]:m[9]])
			if _, ok := recvs[src]; !ok {
				continue
			}
			if _, exists := recvs[name]; exists {
				continue
			}
			labelExpr := "label"
			if lit, ok := extractRustStringLiteral(rawArg); ok {
				labelExpr = fmt.Sprintf("%q", lit)
			}
			var r tauriReceiver
			switch method {
			case "get_webview_window":
				r = tauriReceiver{kind: "WebviewWindow", lookupFunc: "GetWebviewWindow", labelExpr: labelExpr}
			case "get_window":
				r = tauriReceiver{kind: "Window", lookupFunc: "WindowByLabel", labelExpr: labelExpr}
			case "get_webview":
				r = tauriReceiver{kind: "Webview", lookupFunc: "GetWebview", labelExpr: labelExpr}
			}
			recvs[name] = r
			changed = true
		}
		if !changed {
			break
		}
	}
	return recvs
}

// callReceiver returns the Tauri receiver for a method or UFCS call starting at
// startIdx in masked. If the call is on a non-Tauri receiver (e.g. TcpListener,
// widget, or self.field), ok is false.
func callReceiver(masked string, startIdx, endIdx int, recvs map[string]tauriReceiver) (tauriReceiver, bool) {
	return callReceiverWithOptions(masked, startIdx, endIdx, recvs, false)
}

func callReceiverWithOptions(masked string, startIdx, endIdx int, recvs map[string]tauriReceiver, allowHandleMethod bool) (tauriReceiver, bool) {
	p := startIdx
	for p > 0 && isSpace(masked[p-1]) {
		p--
	}
	if p > 0 && masked[p-1] == '.' {
		p--
		for p > 0 && isSpace(masked[p-1]) {
			p--
		}
		// Handle `<known>.app_handle().listen(...)` (and in setup `<known>.handle().listen(...)`) as a call on the app.
		if p > 0 && masked[p-1] == ')' {
			if strings.HasSuffix(masked[:p], "app_handle()") {
				hp := strings.LastIndex(masked[:p], "app_handle")
				if _, ok := callReceiverWithOptions(masked, hp, p, recvs, allowHandleMethod); ok {
					return tauriReceiver{kind: "app"}, true
				}
			}
			if allowHandleMethod && strings.HasSuffix(masked[:p], "handle()") {
				hp := strings.LastIndex(masked[:p], "handle")
				if _, ok := callReceiverWithOptions(masked, hp, p, recvs, allowHandleMethod); ok {
					return tauriReceiver{kind: "app"}, true
				}
			}
			return tauriReceiver{}, false
		}
		idEnd := p
		for p > 0 && isIdentChar(masked[p-1]) {
			p--
		}
		ident := masked[p:idEnd]
		if ident == "" {
			return tauriReceiver{}, false
		}
		// Reject dotted field access such as `self.listener.listen()` or `other.db.state()`.
		q := p
		for q > 0 && isSpace(masked[q-1]) {
			q--
		}
		if q > 0 && masked[q-1] == '.' {
			return tauriReceiver{}, false
		}
		r, ok := recvs[ident]
		return r, ok
	}
	// Support UFCS calls like `Emitter::emit(&app, ...)` or `ShellExt::shell(&app).sidecar(...)`.
	if p >= 2 && masked[p-2:p] == "::" {
		if endIdx <= len(masked) {
			openIdx := strings.IndexByte(masked[startIdx:endIdx], '(')
			if openIdx >= 0 {
				argStart := startIdx + openIdx + 1
				closeIdx := strings.IndexAny(masked[argStart:], ",)")
				if closeIdx >= 0 {
					first := strings.TrimSpace(masked[argStart : argStart+closeIdx])
					first = strings.TrimSpace(strings.TrimPrefix(first, "&"))
					first = strings.TrimSpace(strings.TrimPrefix(first, "mut "))
					r, ok := recvs[first]
					return r, ok
				}
			}
		}
	}
	return tauriReceiver{}, false
}

func isIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func isKnownPathDirMethod(goMethod string) bool {
	switch goMethod {
	case "AudioDir", "CacheDir", "ConfigDir", "DataDir", "LocalDataDir",
		"DocumentDir", "DownloadDir", "PictureDir", "PublicDir", "VideoDir",
		"ResourceDir", "TempDir", "AppConfigDir", "AppDataDir", "AppLocalDataDir",
		"AppCacheDir", "AppLogDir", "DesktopDir", "ExecutableDir", "FontDir",
		"HomeDir", "RuntimeDir", "TemplateDir":
		return true
	}
	return false
}

func callArgs(rawBody string, openParenIdx int) ([]string, int) {
	end, _ := matchBalanced(rawBody, openParenIdx, '(', ')')
	if end <= openParenIdx+1 || end > len(rawBody) || rawBody[end-1] != ')' {
		return nil, -1
	}
	inner := strings.TrimSpace(rawBody[openParenIdx+1 : end-1])
	if inner == "" {
		return nil, end
	}
	parts := splitTopLevel(inner, ',')
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts, end
}

func hintStringOrDefault(arg, fallback string) string {
	if lit, ok := extractRustStringLiteral(strings.TrimSpace(arg)); ok {
		return fmt.Sprintf("%q", lit)
	}
	return fallback
}

func hintPayloadExpr(arg string, dirVars map[string]string) string {
	a := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(arg), "&"))
	if lit, ok := extractRustStringLiteral(a); ok {
		return fmt.Sprintf("%q", lit)
	}
	if reHintIntLit.MatchString(a) || a == "true" || a == "false" {
		return a
	}
	if v, ok := dirVars[a]; ok {
		return v
	}
	return "nil"
}

func formatSetupCallHints(s desktopSetup, stateHint stateHintResolver) string {
	if s.setupBody == "" || s.setupApp == "" {
		return ""
	}
	var buf bytes.Buffer
	masked := maskRustLiterals(s.setupBody)
	recvs := collectTauriReceiversFrom(
		map[string]tauriReceiver{s.setupApp: {kind: "app"}},
		s.setupBody, masked, true,
	)
	writeSetupCallHints(&buf, s.setupBody, masked, recvs, stateHint)
	if buf.Len() == 0 {
		return ""
	}
	file := sanitizeCommentText(s.setupFile)
	if file == "" {
		file = "Rust setup"
	}
	var out strings.Builder
	fmt.Fprintf(&out, "\n\t// Setup hints from %s (port into one gourirt.WithSetup callback; do not add a second one):\n", file)
	out.Write(buf.Bytes())
	return out.String()
}

func writeSetupCallHints(buf *bytes.Buffer, rawBody, masked string, recvs map[string]tauriReceiver, stateHint stateHintResolver) {
	writeLines := func(label string, lines ...string) {
		fmt.Fprintf(buf, "\t// %s:\n", label)
		for _, line := range lines {
			fmt.Fprintf(buf, "\t// %s\n", line)
		}
	}

	var (
		evReady  bool
		idReady  bool
		errReady bool
		pReady   bool
		winVars  = map[string]string{}
		dirVars  = map[string]string{}
		usedVars = map[string]bool{"app": true, "logger": true, "cfg": true, "opts": true, "router": true}
		manageN  int
		winN     int
	)
	ensureEvents := func(lines *[]string) {
		if evReady {
			return
		}
		evReady = true
		if errReady {
			*lines = append(*lines, "var ev gourirt.Events", "ev, err = gourirt.EventsFor(app)", "if err != nil { return err }")
		} else {
			errReady = true
			*lines = append(*lines, "ev, err := gourirt.EventsFor(app)", "if err != nil { return err }")
		}
	}
	idAssign := func() string {
		if idReady {
			if errReady {
				return "id, err ="
			}
			errReady = true
			return "var err error; id, err ="
		}
		idReady = true
		errReady = true
		return "id, err :="
	}
	ensureWinVar := func(r tauriReceiver, lines *[]string) string {
		key := r.kind + "|" + r.lookupFunc + "|" + r.labelExpr
		if existing, ok := winVars[key]; ok {
			return existing
		}
		winN++
		name := "win"
		if winN > 1 {
			name = fmt.Sprintf("win%d", winN)
		}
		winVars[key] = name
		usedVars[name] = true
		lookup := r.lookupFunc
		if lookup == "" {
			lookup = "GetWebviewWindow"
		}
		label := r.labelExpr
		if label == "" {
			label = `"main"`
		}
		*lines = append(*lines,
			fmt.Sprintf("%s, ok := gourirt.%s(app, %s)", name, lookup, label),
			`if !ok { return fmt.Errorf("window not found") }`,
		)
		return name
	}

	// 1. app.manage(...) — recommend WithState before NewApp so state exists before any command runs.
	for _, m := range reHintManage.FindAllStringIndex(masked, -1) {
		r, ok := callReceiverWithOptions(masked, m[0], m[1], recvs, true)
		if !ok || r.kind != "app" {
			continue
		}
		args, _ := callArgs(rawBody, m[1]-1)
		if len(args) != 1 {
			writeLines("manage", "register the Go value with WithState before NewApp (or Manage in setup) so it exists before any command runs.")
			continue
		}
		if dm := reHintDefaultArg.FindStringSubmatch(args[0]); dm != nil {
			if goType, ok := stateHint.resolve(dm[1]); ok {
				manageN++
				stVar := fmt.Sprintf("st%d", manageN)
				writeLines("manage (prefer WithState before NewApp so state exists before any command runs)",
					fmt.Sprintf("var %s %s", stVar, goType),
					fmt.Sprintf("if !gourirt.Manage(app, %s) { return fmt.Errorf(\"manage %s failed\") }", stVar, goType),
				)
				continue
			}
			writeLines("manage", fmt.Sprintf("port %s::default() and register the Go value with WithState before NewApp (or Manage in setup) so it exists before any command runs.", dm[1]))
			continue
		}
		writeLines("manage", "register the Go value with WithState before NewApp (or Manage in setup) so it exists before any command runs.")
	}

	// 2. app.path().<name>_dir() + optional create_dir_all(&dir).
	for _, m := range reHintPathDir.FindAllStringSubmatchIndex(masked, -1) {
		if _, ok := callReceiverWithOptions(masked, m[0], m[1], recvs, true); !ok {
			continue
		}
		rustMethod := masked[m[2]:m[3]]
		goMethod := rustIdentToGoPascal(rustMethod)
		if !isKnownPathDirMethod(goMethod) {
			continue
		}
		rustVar := ""
		if lm := reLetBeforeVar.FindStringSubmatch(masked[:m[0]]); lm != nil {
			// Guard against `let dir = app.path().app_data_dir()` where `app.` is between `=` and `path(`.
			rustVar = lm[1]
		} else if dotIdx := strings.LastIndexByte(masked[:m[0]], '.'); dotIdx >= 0 {
			beforeDot := strings.TrimSpace(masked[:dotIdx])
			idStart := len(beforeDot)
			for idStart > 0 && isIdentChar(beforeDot[idStart-1]) {
				idStart--
			}
			if lm := reLetBeforeVar.FindStringSubmatch(beforeDot[:idStart]); lm != nil {
				rustVar = lm[1]
			}
		}
		if rustVar == "_" {
			rustVar = ""
		}
		goVar := "dir"
		if rustVar != "" && !usedVars[rustVar] && rustVar != "ev" && rustVar != "id" && rustVar != "err" && rustVar != "p" && rustVar != "ok" {
			goVar = rustVar
		} else {
			for n := 2; usedVars[goVar]; n++ {
				goVar = fmt.Sprintf("dir%d", n)
			}
		}
		usedVars[goVar] = true
		if rustVar != "" {
			dirVars[rustVar] = goVar
		}
		var lines []string
		if !pReady {
			pReady = true
			if errReady {
				lines = append(lines, "var p gourirt.PathResolver", "p, err = gourirt.PathFor(app)", "if err != nil { return err }")
			} else {
				errReady = true
				lines = append(lines, "p, err := gourirt.PathFor(app)", "if err != nil { return err }")
			}
		}
		if errReady {
			lines = append(lines, fmt.Sprintf("%s, err := p.%s()", goVar, goMethod), "if err != nil { return err }")
		} else {
			errReady = true
			lines = append(lines, fmt.Sprintf("%s, err := p.%s()", goVar, goMethod), "if err != nil { return err }")
		}
		hasMkdir := rustVar != "" && regexp.MustCompile(`\bcreate_dir_all\s*\(\s*&?\s*`+regexp.QuoteMeta(rustVar)+`\b`).MatchString(masked)
		if hasMkdir {
			lines = append(lines, fmt.Sprintf("if err := os.MkdirAll(%s, 0o755); err != nil { return err }", goVar))
		} else {
			lines = append(lines, fmt.Sprintf("_ = %s", goVar))
		}
		writeLines("path()."+rustMethod+"()", lines...)
	}

	// 3. Collect spawn blocks so emit inside spawn renders as a goroutine with logger.Error.
	var spawnSpans [][2]int
	for _, m := range reHintSpawn.FindAllStringIndex(masked, -1) {
		open := m[1] - 1
		end, _ := matchBalanced(masked, open, '(', ')')
		if end <= open+1 || end > len(masked) {
			continue
		}
		spawnSpans = append(spawnSpans, [2]int{open, end})
		spawnRaw := rawBody[open+1 : end-1]
		spawnMask := masked[open+1 : end-1]
		for _, em := range reHintEmit.FindAllStringIndex(spawnMask, -1) {
			if _, ok := callReceiverWithOptions(spawnMask, em[0], em[1], recvs, true); !ok {
				continue
			}
			args, _ := callArgs(spawnRaw, em[1]-1)
			evName := `""`
			payload := "nil"
			if len(args) >= 1 {
				evName = hintStringOrDefault(args[0], `""`)
			}
			if len(args) >= 2 {
				payload = hintPayloadExpr(args[1], dirVars)
			}
			writeLines("spawn + emit",
				"go func() {",
				"\tev, err := gourirt.EventsFor(app)",
				"\tif err != nil {",
				"\t\tlogger.Error(\"events_failed\", \"error\", err.Error())",
				"\t\treturn",
				"\t}",
				fmt.Sprintf("\tif err := ev.Emit(%s, %s); err != nil {", evName, payload),
				"\t\tlogger.Error(\"emit_failed\", \"error\", err.Error())",
				"\t}",
				"}()",
			)
		}
	}
	inSpawn := func(pos int) bool {
		for _, sp := range spawnSpans {
			if pos >= sp[0] && pos < sp[1] {
				return true
			}
		}
		return false
	}

	// 4. Direct emit / emit_to / emit_filter outside spawn.
	for _, em := range reHintEmit.FindAllStringIndex(masked, -1) {
		if inSpawn(em[0]) {
			continue
		}
		if _, ok := callReceiverWithOptions(masked, em[0], em[1], recvs, true); !ok {
			continue
		}
		args, _ := callArgs(rawBody, em[1]-1)
		evName, payload := `""`, "nil"
		if len(args) >= 1 {
			evName = hintStringOrDefault(args[0], `""`)
		}
		if len(args) >= 2 {
			payload = hintPayloadExpr(args[1], dirVars)
		}
		var lines []string
		ensureEvents(&lines)
		lines = append(lines, fmt.Sprintf("if err := ev.Emit(%s, %s); err != nil { return err }", evName, payload))
		writeLines("emit", lines...)
	}

	// 5. Window operations grouped per receiver variable.
	type winOpEntry struct {
		r    tauriReceiver
		op   string
		line string
	}
	var winOrder []string
	winOps := map[string][]winOpEntry{}
	for _, wm := range reHintWinOp.FindAllStringSubmatchIndex(masked, -1) {
		if inSpawn(wm[0]) {
			continue
		}
		r, ok := callReceiverWithOptions(masked, wm[0], wm[1], recvs, true)
		if !ok || !r.isWindowLike() {
			continue
		}
		method := masked[wm[2]:wm[3]]
		args, _ := callArgs(rawBody, wm[1]-1)
		var call string
		switch method {
		case "show":
			call = "Show()"
		case "hide":
			call = "Hide()"
		case "set_title":
			call = fmt.Sprintf("SetTitle(%s)", hintStringOrDefault(firstOrEmpty(args), `""`))
		case "eval":
			call = fmt.Sprintf("Eval(%s)", hintStringOrDefault(firstOrEmpty(args), `""`))
		}
		if call == "" {
			continue
		}
		key := r.kind + "|" + r.lookupFunc + "|" + r.labelExpr
		if _, seen := winOps[key]; !seen {
			winOrder = append(winOrder, key)
		}
		winOps[key] = append(winOps[key], winOpEntry{r: r, op: method, line: call})
	}
	for _, key := range winOrder {
		entries := winOps[key]
		var lines []string
		wVar := ensureWinVar(entries[0].r, &lines)
		for _, e := range entries {
			lines = append(lines, fmt.Sprintf("if err := %s.%s; err != nil { return err }", wVar, e.line))
		}
		label := "window"
		if entries[0].r.lookupFunc != "" {
			label = fmt.Sprintf("%s(%s)", "get_webview_window", entries[0].r.labelExpr)
		}
		writeLines(label, lines...)
	}

	// 6. listen / once on app or window receivers.
	writeSetupListener := func(label, method string, re *regexp.Regexp) {
		seenWin := map[string]bool{}
		for _, m := range re.FindAllStringIndex(masked, -1) {
			if inSpawn(m[0]) {
				continue
			}
			r, ok := callReceiverWithOptions(masked, m[0], m[1], recvs, true)
			if !ok {
				continue
			}
			args, _ := callArgs(rawBody, m[1]-1)
			evName := hintStringOrDefault(firstOrEmpty(args), `""`)
			if r.isWindowLike() {
				key := r.kind + "|" + r.lookupFunc + "|" + r.labelExpr + "|" + evName
				if seenWin[key] {
					continue
				}
				seenWin[key] = true
				var lines []string
				wVar := ensureWinVar(r, &lines)
				evVar := wVar + "Ev"
				idVar := wVar + "ID"
				lines = append(lines,
					fmt.Sprintf("%s, err := gourirt.EventsFor(%s)", evVar, wVar),
					"if err != nil { return err }",
					fmt.Sprintf("%s, err := %s.%s(%s, func(e gourirt.Event) { _ = e.Payload() })", idVar, evVar, method, evName),
					"if err != nil { return err }",
					fmt.Sprintf("_ = %s", idVar),
				)
				writeLines(label+" (register before first emit so the listener receives it)", lines...)
			} else {
				var lines []string
				ensureEvents(&lines)
				lines = append(lines,
					fmt.Sprintf("%s ev.%s(%s, func(e gourirt.Event) { _ = e.Payload() })", idAssign(), method, evName),
					"if err != nil { return err }",
					"_ = id",
				)
				writeLines(label+" (register before first emit so the listener receives it)", lines...)
			}
		}
	}
	writeSetupListener("listen", "Listen", reHintListen)
	writeSetupListener("once", "Once", reHintOnce)
}

func firstOrEmpty(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

func writeBodyCallHints(buf *bytes.Buffer, cmd RustCommand, stateHint stateHintResolver) {
	if cmd.body == "" {
		return
	}
	masked := maskRustLiterals(cmd.body)
	recvs := collectTauriReceivers(cmd, cmd.body, masked)
	if len(recvs) == 0 {
		return
	}

	retErr := "if err != nil { return err }"
	retNotFound := func(msg string) string {
		return fmt.Sprintf("if !ok { return fmt.Errorf(%q) }", msg)
	}
	if cmd.GoReturn != "" {
		retErr = fmt.Sprintf("if err != nil { var zero %s; return zero, err }", cmd.GoReturn)
		retNotFound = func(msg string) string {
			return fmt.Sprintf("if !ok { var zero %s; return zero, fmt.Errorf(%q) }", cmd.GoReturn, msg)
		}
	}

	hasCall := func(re *regexp.Regexp) bool {
		for _, m := range re.FindAllStringIndex(masked, -1) {
			if _, ok := callReceiver(masked, m[0], m[1], recvs); ok {
				return true
			}
		}
		return false
	}

	writeLines := func(label string, lines ...string) {
		fmt.Fprintf(buf, "\t// %s:\n", label)
		for _, line := range lines {
			fmt.Fprintf(buf, "\t// %s\n", line)
		}
	}

	writeWinLookup := func(r tauriReceiver) []string {
		if r.lookupFunc != "" {
			return []string{
				fmt.Sprintf("win, ok := gourirt.%s(b.app, %s)", r.lookupFunc, r.labelExpr),
				retNotFound("window not found"),
			}
		}
		return []string{
			fmt.Sprintf("win, err := gourirt.%sFromContext(ctx)", r.kind),
			retErr,
		}
	}

	if hasCall(reHintEmit) {
		writeLines("emit",
			"ev, err := gourirt.EventsFor(b.app)",
			retErr,
			"err = ev.Emit(name, payload)",
		)
	}
	if hasCall(reHintEmitTo) {
		writeLines("emit_to",
			"err := gourirt.EmitTo(b.app, label, name, payload)",
		)
	}
	if hasCall(reHintEmitFilter) {
		writeLines("emit_filter",
			"err := gourirt.EmitFilter(b.app, name, payload, func(t gourirt.EventTarget) bool { return true })",
		)
	}

	writeEventListener := func(label, method string, re *regexp.Regexp) {
		seenApp := false
		seenWin := map[string]bool{}
		for _, m := range re.FindAllStringIndex(masked, -1) {
			r, ok := callReceiver(masked, m[0], m[1], recvs)
			if !ok {
				continue
			}
			if r.isWindowLike() {
				key := r.kind + "|" + r.lookupFunc + "|" + r.labelExpr
				if seenWin[key] {
					continue
				}
				seenWin[key] = true
				lines := writeWinLookup(r)
				lines = append(lines,
					"ev, err := gourirt.EventsFor(win)",
					retErr,
					fmt.Sprintf("id, err := ev.%s(name, func(e gourirt.Event) { _ = e.Payload() })", method),
				)
				writeLines(label, lines...)
			} else if !seenApp {
				seenApp = true
				writeLines(label,
					"ev, err := gourirt.EventsFor(b.app)",
					retErr,
					fmt.Sprintf("id, err := ev.%s(name, func(e gourirt.Event) { _ = e.Payload() })", method),
				)
			}
		}
	}
	writeEventListener("listen", "Listen", reHintListen)
	writeEventListener("once", "Once", reHintOnce)

	seenState := map[string]bool{}
	for _, m := range reHintState.FindAllStringSubmatchIndex(masked, -1) {
		if _, ok := callReceiver(masked, m[0], m[1], recvs); !ok {
			continue
		}
		rawType := collapseSpaces(strings.TrimSpace(cmd.body[m[2]:m[3]]))
		if rawType == "" || seenState[rawType] {
			continue
		}
		seenState[rawType] = true
		if goType, ok := stateHint.resolve(rawType); ok {
			writeLines("state",
				fmt.Sprintf("st, ok := gourirt.TryState[%s](b.app)", goType),
			)
		} else {
			writeLines("state",
				fmt.Sprintf("st, ok := gourirt.TryState[T](b.app) // replace T with the registered Go type for %s", rawType),
			)
		}
	}
	// Bare `app.state()` (no turbofish type argument) only when it is on a Tauri receiver.
	if len(seenState) == 0 && hasCall(reHintStateCall) {
		writeLines("state",
			"st, ok := gourirt.TryState[T](b.app) // replace T with the registered Go type",
		)
	}

	if hasCall(reHintPathRes) {
		writeLines("path().resolve",
			"p, err := gourirt.PathFor(b.app)",
			retErr,
			"resolved, err := p.Resolve(rel, gourirt.BaseDirectoryResource)",
		)
	}
	if hasCall(reHintSidecar) {
		writeLines("shell().sidecar",
			"sh, err := tauriplugin.ShellFor(b.app)",
			retErr,
			"sc, err := sh.Sidecar(name)",
			retErr,
			"out, err := sc.Output()",
		)
	}
	if hasCall(reHintTrayByID) {
		writeLines("tray_by_id",
			"tray, ok := gourirt.TrayByID(b.app, id)",
		)
	}

	seenAppMenu := false
	seenWinMenu := map[string]bool{}
	for _, m := range reHintMenu.FindAllStringIndex(masked, -1) {
		r, ok := callReceiver(masked, m[0], m[1], recvs)
		if !ok {
			continue
		}
		switch r.kind {
		case "app":
			if !seenAppMenu {
				seenAppMenu = true
				writeLines("menu",
					"m, ok := gourirt.GetAppMenu(b.app)",
				)
			}
		case "Window", "WebviewWindow":
			key := r.kind + "|" + r.lookupFunc + "|" + r.labelExpr
			if seenWinMenu[key] {
				continue
			}
			seenWinMenu[key] = true
			lines := writeWinLookup(r)
			lines = append(lines, "m, ok := gourirt.GetWindowMenu(win)")
			writeLines("menu", lines...)
		}
	}

	if hasCall(reHintAppHandle) {
		writeLines("app_handle",
			"h, err := gourirt.AppHandleFor(b.app)",
			retErr,
		)
	}
}

func isByteSliceChannelRustType(rustType string) bool {
	s := strings.ReplaceAll(rustType, " ", "")
	return strings.Contains(s, "Vec<u8>") || strings.Contains(s, "&[u8]")
}

func guardSerializeOnlyEnums(enums []RustEnum, structs []RustStruct) {
	structByName := make(map[string]RustStruct, len(structs))
	for _, s := range structs {
		structByName[s.Name] = s
	}
	enumByName := make(map[string]*RustEnum, len(enums))
	for i := range enums {
		enumByName[enums[i].Name] = &enums[i]
	}

	// Iterate to a fixed point in case an internally tagged enum wraps another
	// Serialize-only enum that gets downgraded to `any`.
	for changed := true; changed; {
		changed = false
		for i := range enums {
			e := &enums[i]
			if !e.serializeOnly {
				continue
			}
			if e.customSerialize {
				if e.Tagged != nil || len(e.Variants) > 0 || len(e.serializeVariants) > 0 {
					e.Tagged = nil
					e.Variants = nil
					e.serializeVariants = nil
					changed = true
				}
				continue
			}
			if e.Tagged == nil {
				continue
			}
			internal := e.Tagged.Tag != "" && e.Tagged.Content == ""
			unsafe := false
			for _, v := range e.Tagged.Variants {
				if v.Payload == nil {
					continue
				}
				if internal && v.Payload.Shape == "tuple" {
					unsafe = true
					break
				}
				for _, f := range v.Payload.Fields {
					if f.Flatten || f.customOutput {
						unsafe = true
						break
					}
					if f.SkipSerializingIf != "" && !f.Skipped && !omitSerdeField(f) {
						unsafe = true
						break
					}
				}
				if unsafe {
					break
				}
				if internal && !v.Untagged && v.Payload.Shape == "newtype" && len(v.Payload.Fields) == 1 {
					innerGo := strings.TrimSpace(v.Payload.Fields[0].GoType)
					if s, ok := structByName[innerGo]; ok {
						if s.Shape != "" {
							unsafe = true
						} else {
							for _, sf := range s.Fields {
								if sf.Flatten || sf.customOutput {
									unsafe = true
									break
								}
							}
						}
					} else if ie, ok := enumByName[innerGo]; ok {
						if ie.Tagged == nil {
							unsafe = true
						}
					} else if !strings.HasPrefix(innerGo, "map[") {
						unsafe = true
					}
				}
				if unsafe {
					break
				}
			}
			if unsafe {
				e.Tagged = nil
				e.Variants = nil
				changed = true
			}
		}
	}
}

func bindUnitEnums(enums []RustEnum, declared map[string]bool) {
	for i := range enums {
		e := &enums[i]
		if e.Tagged != nil {
			continue
		}
		var list []RustVariant
		if len(e.Variants) > 0 {
			list = slices.Clone(e.Variants)
			e.Variants = list
		} else if len(e.serializeVariants) > 0 {
			list = slices.Clone(e.serializeVariants)
			e.serializeVariants = list
		} else {
			continue
		}
		for j := range list {
			v := &list[j]
			base := e.Name + sanitizeGoIdent(rustIdentToGoPascal(v.RustName), "Variant")
			name := base
			for n := 2; declared[name]; n++ {
				name = fmt.Sprintf("%s%d", base, n)
			}
			declared[name] = true
			v.goName = name
		}
	}
}

func channelEnumSendHint(rustType string, enums []RustEnum) string {
	s := strings.TrimSpace(rustType)
	s = strings.TrimPrefix(s, "tauri::ipc::")
	s = strings.TrimPrefix(s, "ipc::")
	inner, ok := unwrapGenericType(s, "Channel")
	if !ok {
		return ""
	}
	inner = stripRustRefAndLifetime(strings.TrimSpace(inner))
	goName := rustIdentToGoPascal(lastRustName(inner))
	for _, e := range enums {
		if e.Name != goName && e.RustName != lastRustName(inner) {
			continue
		}
		if e.Tagged != nil && len(e.Tagged.Variants) > 0 {
			// Prefer a unit variant so the one-line example is immediately valid Go.
			v := e.Tagged.Variants[0]
			for _, cand := range e.Tagged.Variants {
				if cand.Payload == nil && cand.goName != "" {
					v = cand
					break
				}
			}
			if v.goName == "" {
				return ""
			}
			return fmt.Sprintf("Example send: err := ch.Send(%s{Variant: %s{}})", e.Name, v.goName)
		}
		variants := e.Variants
		if len(variants) == 0 {
			variants = e.serializeVariants
		}
		for _, v := range variants {
			if v.goName != "" {
				return fmt.Sprintf("Example send: err := ch.Send(%s)", v.goName)
			}
		}
		return ""
	}
	return ""
}

func detectRwLockAccess(rawBody, paramName string) (hasRead, hasWrite bool) {
	if rawBody == "" || paramName == "" {
		return false, false
	}
	masked := maskRustLiterals(rawBody)
	escaped := regexp.QuoteMeta(paramName)
	hasRead = regexp.MustCompile(`\b` + escaped + `\s*\.\s*(?:try_)?read\s*\(`).MatchString(masked)
	hasWrite = regexp.MustCompile(`\b` + escaped + `\s*\.\s*(?:try_)?write\s*\(`).MatchString(masked)
	return hasRead, hasWrite
}

func serializeOnlyStructSet(plan normalizedCodegenPlan) map[string]bool {
	serOnly := map[string]bool{}
	serOnlyEnums := map[string]bool{}
	for _, e := range plan.enums {
		if e.serializeOnly {
			serOnlyEnums[e.Name] = true
		}
	}
	for _, s := range plan.structs {
		if s.serializeOnly {
			serOnly[s.Name] = true
			continue
		}
		hasSer := slices.ContainsFunc(s.Derives, func(d string) bool { return lastRustName(d) == "Serialize" })
		hasDe := slices.ContainsFunc(s.Derives, func(d string) bool { return lastRustName(d) == "Deserialize" })
		if hasSer && !hasDe {
			serOnly[s.Name] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, s := range plan.structs {
			if serOnly[s.Name] {
				continue
			}
			refs := map[string]bool{}
			for _, f := range s.Fields {
				collectGoTypeIdents(f.GoType, refs)
			}
			for id := range refs {
				if serOnly[id] || serOnlyEnums[id] {
					serOnly[s.Name] = true
					changed = true
					break
				}
			}
		}
	}
	return serOnly
}
