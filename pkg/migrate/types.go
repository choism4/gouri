package migrate

import "github.com/choism4/gouri/pkg/core"

// Options configures a Tauri-to-Gouri migration run.
type Options struct {
	// SourcePath points to either a Tauri project root (containing src-tauri/)
	// or directly to the src-tauri directory.
	SourcePath string
	// OutputDir specifies where generated files are written.
	// Defaults to <project-root>/gouri-backend.
	OutputDir string
	// PackageName specifies the Go package name for generated backend files.
	// Defaults to "main".
	PackageName string
	// IncludeTests controls whether #[cfg(test)] blocks and test-only Rust files
	// (*_test.rs, *_tests.rs, tests/) are included in the scan. Defaults to false.
	IncludeTests bool
	// CompatDir specifies where @gouri-apps/tauri-compat files are extracted.
	// Defaults to <project-root>/.gouri/tauri-compat when OutputDir is under
	// project-root, or <OutputDir>/.gouri/tauri-compat otherwise.
	CompatDir string
	// NoCompat disables extraction of the embedded @gouri-apps/tauri-compat shim.
	NoCompat bool
	// InitMod controls automatic generation of <OutputDir>/go.mod when it does
	// not already exist. Nil defaults to true.
	InitMod *bool
	// GouriRepoReplace optionally specifies a local gouri repository path for a
	// `replace github.com/choism4/gouri => <path>` directive in generated go.mod.
	GouriRepoReplace string
	// EmitMain controls automatic generation of a bootable <OutputDir>/main.go
	// (and placeholder dist/index.html when dist/ is missing). Nil defaults to
	// true when PackageName is "main" (the default).
	EmitMain *bool
}

// Report captures the deterministic output of a migration run.
type Report struct {
	SourcePath       string      `json:"sourcePath"`
	SrcTauriDir      string      `json:"srcTauriDir"`
	OutputDir        string      `json:"outputDir"`
	PackageName      string      `json:"packageName"`
	CompatDir        string      `json:"compatDir,omitempty"`
	GoModPath        string      `json:"goModPath,omitempty"`
	MainGoPath       string      `json:"mainGoPath,omitempty"`
	GouriRepoReplace string      `json:"gouriRepoReplace,omitempty"`
	Config           core.Config `json:"config"`
	// TauriPlugins names the plugins of pkg/tauriplugin that the new main.go adds. See TranslatedPluginModules.
	TauriPlugins []string `json:"tauriPlugins,omitempty"`
	// Plugins names those of pkg/plugin that the new main.go adds beside plugin.RegisterAllOnRouter.
	Plugins       []string            `json:"plugins,omitempty"`
	Commands      []RustCommand       `json:"commands"`
	Structs       []RustStruct        `json:"structs"`
	Enums         []RustEnum          `json:"enums,omitempty"`
	TypeAliases   []RustTypeAlias     `json:"typeAliases,omitempty"`
	Capabilities  []CapabilityMapping `json:"capabilities"`
	Menus         []MigratedMenu      `json:"menus,omitempty"`
	NativeSignals []string            `json:"nativeSignals,omitempty"`
	FilesWritten  []string            `json:"filesWritten"`
	// FilesKept lists existing files preserved during migration, including
	// edited backend source and tests, go.mod and main.go.
	FilesKept           []string `json:"filesKept,omitempty"`
	Warnings            []string `json:"warnings,omitempty"`
	SkillInstalled      bool     `json:"skillInstalled"`
	SkillInstalledPaths []string `json:"skillInstalledPaths,omitempty"`
	SkillInstallCommand string   `json:"skillInstallCommand"`
}

// MigratedMenu represents a top-level menu or submenu discovered in Rust source
// (e.g. Tauri v2 SubmenuBuilder::new / Menu::with_items).
type MigratedMenu struct {
	Title      string             `json:"title"`
	ID         string             `json:"id,omitempty"`
	SourceFile string             `json:"sourceFile,omitempty"`
	Line       int                `json:"line,omitempty"`
	Items      []MigratedMenuItem `json:"items,omitempty"`
}

// MigratedMenuItem represents a menu item, separator, predefined item, or
// nested submenu discovered inside a Tauri v2 Rust menu builder expression.
type MigratedMenuItem struct {
	ID          string `json:"id,omitempty"`
	Label       string `json:"label,omitempty"`
	Accelerator string `json:"accelerator,omitempty"`
	Kind        string `json:"kind"`
	Predefined  string `json:"predefined,omitempty"`
	SourceFile  string `json:"sourceFile,omitempty"`
	Line        int    `json:"line,omitempty"`
}

// RustEnum represents a Rust enum declaration extracted from Rust source.
type RustEnum struct {
	// Tagged describes payload variants and non-default tag layouts.
	Tagged *RustTaggedEnum `json:"tagged,omitempty"`
	// Variants is set only for supported externally tagged unit enums.
	Variants          []RustVariant `json:"variants,omitempty"`
	rawMeta           *rustEnumMeta
	customSerialize   bool
	serializeOnly     bool
	serializeVariants []RustVariant
	skippedVariants   []string
	Name              string `json:"name"`
	RustName          string `json:"rustName"`
	SourceFile        string `json:"sourceFile"`
	Line              int    `json:"line"`
}

// rustEnumMeta records variant shapes and serde attributes for fallback `any`
// enums so codegen can emit descriptive comments and an example JSON value.
type rustEnumMeta struct {
	Tag             string
	Content         string
	Untagged        bool
	RenameAll       string
	RenameAllFields string
	Variants        []rustRawVariant
}

type rustRawVariant struct {
	Name      string
	Rename    string
	RenameAll string
	Shape     string // "unit", "newtype", "tuple", "struct"
	Fields    []rustRawField
}

type rustRawField struct {
	Name     string
	JSONName string
	RustType string
}

// RustTaggedEnum keeps the layout of a Serde sum type. A variant
// without a tag may also follow the tagged cases as a fallback.
type RustTaggedEnum struct {
	Tag               string        `json:"tag,omitempty"`
	Content           string        `json:"content,omitempty"`
	DenyUnknownFields bool          `json:"denyUnknownFields,omitempty"`
	Variants          []RustVariant `json:"variants"`
}

// RustVariant is a variant in source order. Unit variants have no payload.
type RustVariant struct {
	InputName *string     `json:"inputName,omitempty"` // non-nil for a different deserialize tag
	Untagged  bool        `json:"untagged,omitempty"`
	Payload   *RustStruct `json:"payload,omitempty"`
	goName    string
	RustName  string   `json:"rustName"`
	JSONName  string   `json:"jsonName"`
	Aliases   []string `json:"aliases,omitempty"`
	Other     bool     `json:"other,omitempty"`
	Default   bool     `json:"default,omitempty"`
}

// RustTypeAlias represents a non-injected Rust type alias extracted from Rust source.
type RustTypeAlias struct {
	bindingExpr string // binding type after resolving module imports
	Name        string `json:"name"`
	RustName    string `json:"rustName"`
	RustTarget  string `json:"rustTarget"`
	GoTarget    string `json:"goTarget"`
	SourceFile  string `json:"sourceFile"`
	Line        int    `json:"line"`
}

// RustScanResult captures the full parsed output from scanning a Rust source tree or file.
type RustScanResult struct {
	sourcePlugins        []*sourcePlugin
	pluginBuilders       pluginSetups
	desktop              desktopSetup
	customSerializeTypes map[string]bool
	Structs              []RustStruct
	Enums                []RustEnum
	TypeAliases          []RustTypeAlias
	Commands             []RustCommand
	Menus                []MigratedMenu
	InjectedTypes        []string
	Warnings             []string
}

// CapabilityMapping maps a detected permission to a plugin or declared application command.
// Supported denotes a static mapping. It does not assert that the app installed
// the plugin, implemented the command, or granted a particular caller access.
type CapabilityMapping struct {
	CapabilityFile string `json:"capabilityFile"`
	CapabilityID   string `json:"capabilityId,omitempty"`
	Permission     string `json:"permission"`
	GouriPlugin    string `json:"gouriPlugin"`
	Supported      bool   `json:"supported"`
	Note           string `json:"note,omitempty"`
}

// RustStruct represents a Serde-annotated struct extracted from Rust source.
type RustStruct struct {
	managed         bool // backend storage only, without a Serde binding
	serializeOnly   bool // payload struct used only by Serialize-only enums
	customSerialize bool // has a custom impl serde::Serialize
	// Shape is empty for ordinary records. A unit or tuple struct and a
	// transparent wrapper have different wire representations.
	Shape             string      `json:"shape,omitempty"`
	tuple             bool        // positional type synthesized for an application command
	SerdeName         string      `json:"serdeName,omitempty"`
	Default           bool        `json:"default,omitempty"`
	DenyUnknownFields bool        `json:"denyUnknownFields,omitempty"`
	Name              string      `json:"name"`
	SourceFile        string      `json:"sourceFile"`
	Line              int         `json:"line"`
	Derives           []string    `json:"derives,omitempty"`
	RenameAll         string      `json:"renameAll,omitempty"`
	Fields            []RustField `json:"fields"`
}

// RustField represents a field inside a RustStruct.
type RustField struct {
	customOutput     bool         // field serializer supplied by the application
	customOutputAttr string       // serde attribute text, e.g. serialize_with = "hexed"
	features         rustFeatures // only when migrating a Cargo project

	InputName         *string  `json:"inputName,omitempty"` // non-nil for a different deserialize key
	bindingExpr       string   // binding type after resolving module imports
	Cfg               []string `json:"cfg,omitempty"`
	platform          string   // generated from Cfg for app wire types
	Aliases           []string `json:"aliases,omitempty"`
	Default           bool     `json:"default,omitempty"`
	DefaultFunc       string   `json:"defaultFunc,omitempty"`
	DefaultJSON       string   `json:"defaultJSON,omitempty"`
	RustName          string   `json:"rustName"`
	GoName            string   `json:"goName"`
	RustType          string   `json:"rustType"`
	GoType            string   `json:"goType"`
	JSONName          string   `json:"jsonName"`
	Optional          bool     `json:"optional,omitempty"`
	Skipped           bool     `json:"skipped,omitempty"`
	SkipSerializingIf string   `json:"skipSerializingIf,omitempty"`
	SkipSerializing   bool     `json:"skipSerializing,omitempty"`
	SkipDeserializing bool     `json:"skipDeserializing,omitempty"`
	Flatten           bool     `json:"flatten,omitempty"`
}

// RustCommand represents a #[tauri::command] function extracted from Rust source.
type RustCommand struct {
	scopePlugin string        // defining Cargo crate for GlobalScope
	plugin      *sourcePlugin // frontend name includes the plugin namespace

	preserveOrder      string      // targets where the app enables serde_json/preserve_order
	arbitraryPrecision string      // targets compiled with serde_json/arbitrary_precision
	serdeVersion       string      // locked serde_json version for numeric visitors
	uuidHint           string      // readable visitor of the direct uuid dependency
	configUUIDHint     string      // tauri-utils uuid dependency for WixConfig
	colorHint          string      // Color visitor in the locked tauri-utils version
	windowVersion      string      // tauri-utils schema for configuration values
	classicEffects     bool        // before the Liquid Glass variants in tauri-utils 2.10
	floatRoundtrip     string      // targets where the app enables serde_json/float_roundtrip
	ryu                bool        // serde_json before 1.0.147
	bindingExpr        string      // binding type after resolving module imports
	platform           string      // derived exclusively from platformExpr for generate_handler! entries
	body               string      // comment-stripped Rust function body for targeted migration hints
	Name               string      `json:"name"`
	GoMethodName       string      `json:"goMethodName"`
	SourceFile         string      `json:"sourceFile"`
	Line               int         `json:"line"`
	IsAsync            bool        `json:"isAsync"`
	RenameAll          string      `json:"renameAll,omitempty"`
	RenameLiteral      string      `json:"renameLiteral,omitempty"`
	RustFunction       string      `json:"rustFunction,omitempty"` // function name before renaming
	Params             []RustParam `json:"params"`
	InjectedParams     []RustParam `json:"injectedParams,omitempty"`
	RustReturn         string      `json:"rustReturn"`
	GoReturn           string      `json:"goReturn,omitempty"`
	ReturnsResult      bool        `json:"returnsResult"`
	ReturnsIPCResponse bool        `json:"returnsIPCResponse,omitempty"`
}

// RustParam represents a parameter of a #[tauri::command] function.
type RustParam struct {
	injectedKind string // resolved Tauri handle, including type aliases
	beforeArg    int    // number of payload parameters preceding an injected handle
	bindingExpr  string // binding type after resolving module imports
	Channel      bool   `json:"channel,omitempty"`
	RustName     string `json:"rustName"`
	GoName       string `json:"goName"`
	JSONName     string `json:"jsonName"`
	RustType     string `json:"rustType"`
	GoType       string `json:"goType"`
	Optional     bool   `json:"optional,omitempty"`
}
