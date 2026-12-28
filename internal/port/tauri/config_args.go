// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Serde visitors for tauri-utils/src/config.rs, used for application
// command arguments. The project loader reads files and overlays.
// A value coming from a WebView must remain ordinary data.

package tauri

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

// DecodeConfigArgument applies the same struct visitors to a whole Config
// and to sections passed as standalone command arguments. Keep the target
// untouched until all field validation and release-specific defaults pass.
func DecodeConfigArgument(input any, s tauriutils.ConfigSchema, uuidHint string, dst any) error {
	if uuidHint == "" {
		uuidHint = "Uuid"
	}
	visitor := configVisitor{ConfigSchema: s, uuidHint: uuidHint}
	reader := configReader.Load()
	if reader == nil || reader.visitor != visitor {
		reader = visitor.reader()
		configReader.Store(reader)
	}
	switch dst := dst.(type) {
	case *tauriutils.Config:
		return readConfig(input, reader.config, s.DecodeCommandConfig, dst)
	case *tauriutils.AppConfig:
		return readConfig(input, reader.app, tauriutils.DecodeAppConfig, dst)
	case *tauriutils.SecurityConfig:
		return readConfig(input, reader.security, tauriutils.DecodeSecurityConfig, dst)
	case *tauriutils.BuildConfig:
		return readConfig(input, reader.build, tauriutils.DecodeBuildConfig, dst)
	case *tauriutils.BundleConfig:
		return readConfig(input, reader.bundle, s.DecodeCommandBundle, dst)
	case *tauriutils.PluginConfig:
		return readConfig(input, configPlugins, tauriutils.DecodeCommandPlugins, dst)
	default:
		return fmt.Errorf("unsupported Tauri configuration type %T", dst)
	}
}

func readConfig[T any](input any, visit shape, decode func(any) (T, error), dst *T) error {
	raw, err := visit(input)
	if err != nil {
		return err
	}
	out, err := decode(raw)
	if err == nil {
		*dst = out
	}
	return err
}

// A generated app normally has one locked release. Reuse its immutable
// field descriptions, never any values from the previous command. Holding
// one reader bounds memory even when several applications share a process.
type configArgumentReader struct {
	visitor                              configVisitor
	config, app, security, build, bundle shape
}

var configReader atomic.Pointer[configArgumentReader]

type configVisitor struct {
	tauriutils.ConfigSchema
	uuidHint string
}

func (c configVisitor) since(minor uint64, visit shape) shape {
	if c.Minor < minor {
		return nil
	}
	return visit
}

func configRecord(name string, fields ...shapeField) shape {
	fields = slices.DeleteFunc(fields, func(f shapeField) bool { return f.shape == nil })
	return structure(name, true, fields...)
}

// The owning decoder handles untagged enums and maps. Their content is
// buffered even when serde_json has arbitrary_precision enabled.
func configValue(v any) (any, error) { return serdejson.BufferContent(v) }

func configFiles(v any) (any, error) {
	obj, ok := v.(*serdejson.Object)
	if !ok {
		return nil, ipc.InvalidType(v, "a map")
	}
	for _, p := range obj.Pairs {
		if _, ok := p.Val.(string); !ok {
			return nil, ipc.InvalidType(p.Val, "path string")
		}
	}
	return v, nil
}

func configPlugins(v any) (any, error) {
	if _, ok := v.(*serdejson.Object); !ok {
		return nil, ipc.InvalidType(v, "a map")
	}
	return serdejson.RevisitValue(v), nil
}

func (c configVisitor) targets(v any) (any, error) {
	return v, c.CheckBundleTarget(v)
}

func (c configVisitor) windowConfigs() shape {
	windows := sequence(windowOptionsShape(c.WindowSchema))
	return func(v any) (any, error) {
		values, err := windows(v)
		if err != nil {
			return nil, err
		}
		return serdejson.BufferContent(values)
	}
}

func configU32(v any) (any, error) {
	var n uint32
	if err := ipc.DecodeValue(v, &n); err != nil {
		return nil, err
	}
	return uint64(n), nil
}

func (c configVisitor) runner(v any) (any, error) {
	if c.Minor < 6 {
		return scalar[string](v)
	}
	return configChoice(tauriutils.DecodeRunnerConfig)(v)
}

func (c configVisitor) version(v any) (any, error) {
	if _, err := expectString("a semver string or a path to a package.json file")(v); err != nil {
		return nil, err
	}
	if _, err := tauriutils.ParseSemver(v.(string)); err != nil {
		if !c.Since(8, 2) {
			return nil, fmt.Errorf("`package > version` must be a semver string")
		}
		return nil, fmt.Errorf("`tauri.conf.json > version` must be a semver string")
	}
	return v, nil
}

func configURL(v any) (any, error) {
	if _, err := expectString("a string representing an URL")(v); err != nil {
		return nil, err
	}
	if _, err := url.Parse(v.(string)); err != nil {
		return nil, fmt.Errorf("%w: %s", err, serdejson.Quote(v.(string)))
	}
	return v, nil
}

func configPattern(v any) (any, error) {
	const expected = "adjacently tagged enum PatternKind"
	var tag, options any
	var hasOptions bool
	switch x := v.(type) {
	case *serdejson.Object:
		var hasTag bool
		for _, p := range x.Pairs {
			switch p.Key {
			case "use":
				if hasTag {
					return nil, fmt.Errorf("duplicate field `use`")
				}
				tag, hasTag = p.Val, true
			case "options":
				if hasOptions {
					return nil, fmt.Errorf("duplicate field `options`")
				}
				options, hasOptions = p.Val, true
			}
		}
		if !hasTag {
			return nil, fmt.Errorf("missing field `use`")
		}
	case []any:
		if len(x) == 0 {
			return nil, fmt.Errorf("invalid length 0, expected %s", expected)
		}
		tag = x[0]
		if len(x) > 1 {
			options, hasOptions = x[1], true
		}
	default:
		return nil, ipc.InvalidType(v, expected)
	}
	name, err := ipc.UnitVariant(tag, []string{"brownfield", "isolation"})
	if err != nil {
		if _, isNumber := tag.(serdejson.Number); isNumber {
			return nil, ipc.InvalidType(tag, "variant identifier")
		}
		switch tag.(type) {
		case uint64, int64:
			return nil, ipc.InvalidType(tag, "variant identifier")
		}
		return nil, err
	}
	if a, ok := v.([]any); ok && len(a) != 2 {
		return nil, lengthError(len(a), 2, expected)
	}
	out := &serdejson.Object{Pairs: []serdejson.Pair{{Key: "use", Val: name}}}
	if name == "brownfield" {
		if options != nil {
			const unit = "unit variant PatternKind::Brownfield"
			if n, ok := options.(serdejson.Number); ok {
				options, err = n.VisitAny(unit)
				if err != nil {
					return nil, err
				}
			}
			return nil, ipc.InvalidType(options, unit)
		}
		return out, nil
	}
	if !hasOptions {
		return nil, fmt.Errorf("missing field `options`")
	}
	options, err = structure("variant PatternKind::Isolation", false, shapeField{[]string{"dir"}, expectString("path string"), required})(options)
	if err != nil {
		return nil, err
	}
	out.Pairs = append(out.Pairs, serdejson.Pair{Key: "options", Val: options})
	return out, nil
}

// Validate a nested variant when we visit it. Waiting until the whole
// record is collected would let an unrelated later error hide this one.
func configChoice[T any](decode func(any) (T, error)) shape {
	return func(v any) (any, error) {
		value, err := serdejson.BufferContent(v)
		if err != nil {
			return nil, err
		}
		_, err = decode(value)
		return value, err
	}
}

func configCapability(v any) (any, error) {
	if _, ok := v.(*serdejson.Object); !ok {
		return configValue(v)
	}
	return structure("Capability", false,
		shapeField{[]string{"identifier"}, scalar[string], required},
		shapeField{[]string{"description"}, scalar[string], hasDefault},
		shapeField{[]string{"remote"}, optional(configValue), isOption},
		shapeField{[]string{"local"}, scalar[bool], hasDefault},
		shapeField{[]string{"windows"}, sequence(scalar[string]), hasDefault},
		shapeField{[]string{"webviews"}, sequence(scalar[string]), hasDefault},
		shapeField{[]string{"permissions"}, sequence(configValue), required},
		shapeField{[]string{"platforms"}, optional(sequence(configValue)), isOption})(v)
}

func configPoint(name, x, y string) shape {
	return structure(name, true, shapeField{[]string{x}, configU32, required}, shapeField{[]string{y}, configU32, required})
}

func configDirectories(v any) (any, error) {
	if _, ok := v.(*serdejson.Object); !ok {
		return configValue(v)
	}
	path := optional(expectString("path string"))
	return structure("AppDirectoryOverrides", true,
		shapeField{[]string{"config"}, path, isOption},
		shapeField{[]string{"data"}, path, isOption},
		shapeField{[]string{"localData", "local-data", "local_data"}, path, isOption},
		shapeField{[]string{"cache"}, path, isOption},
		shapeField{[]string{"log"}, path, isOption})(v)
}

func (c configVisitor) uuid(v any) (any, error) {
	var out string
	if err := ipc.DecodeValueWithInteger(v, &out, c.uuidHint); err != nil {
		return nil, err
	}
	return out, nil
}

func configExportedType(v any) (any, error) {
	return structure("ExportedFileAssociation", true,
		shapeField{[]string{"identifier"}, scalar[string], required},
		shapeField{[]string{"conformsTo", "conforms-to"}, optional(sequence(scalar[string])), isOption})(v)
}

// The installer and compression options have an internal "type" tag.
// Serde accepts a sequence with the tag first as well as a map. Convert
// either form back to the map consumed by the project config decoder.
func configTagged(name string, variants ...string) shape {
	expected := "internally tagged enum " + name
	return func(v any) (any, error) {
		if n, ok := v.(serdejson.Number); ok {
			value, err := n.VisitAny(expected)
			if err != nil {
				return nil, err
			}
			v = value
		}
		var tag, rest any
		switch x := v.(type) {
		case *serdejson.Object:
			value, fields, ok, err := serdejson.TakeTag(x, "type")
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, fmt.Errorf("missing field `type`")
			}
			tag, rest = value, fields
		case []any:
			if len(x) == 0 {
				return nil, fmt.Errorf("missing field `type`")
			}
			tag, rest = x[0], x[1:]
		default:
			return nil, ipc.InvalidType(v, expected)
		}
		kind, ok := tag.(string)
		if !ok {
			return nil, ipc.InvalidType(tag, "variant identifier")
		}
		if !slices.Contains(variants, kind) {
			return nil, ipc.UnknownName("variant", kind, variants)
		}
		content, err := serdejson.BufferContent(rest)
		if err != nil {
			return nil, err
		}
		var fields []shapeField
		switch kind {
		case "skip", "none":
			if seq, ok := content.([]any); ok && len(seq) != 0 {
				return nil, fmt.Errorf("invalid length %d, expected 0 elements in sequence", len(seq))
			}
			return &serdejson.Object{Pairs: []serdejson.Pair{{Key: "type", Val: kind}}}, nil
		case "fixedRuntime":
			fields = []shapeField{{[]string{"path"}, expectString("path string"), required}}
		case "downloadBootstrapper", "offlineInstaller", "embedBootstrapper":
			fields = []shapeField{{[]string{"silent"}, scalar[bool], hasDefault}}
		case "zstd":
			fields = []shapeField{{[]string{"level"}, scalar[int32], required}}
		default:
			fields = []shapeField{{[]string{"level"}, configU32, required}}
		}
		if seq, ok := content.([]any); ok && len(seq) == 0 && fields[0].absent == required {
			return nil, fmt.Errorf("invalid length 0, expected struct variant %s::%s with 1 element", name, strings.ToUpper(kind[:1])+kind[1:])
		}
		fieldsValue, err := structure(name+"::"+kind, true, fields...)(content)
		if err != nil {
			return nil, err
		}
		out := fieldsValue.(*serdejson.Object)
		out.Pairs = append(out.Pairs, serdejson.Pair{Key: "type", Val: kind})
		return out, nil
	}
}

func configCompression(name string) shape {
	return configTagged(name, "gzip", "zstd", "xz", "bzip2", "none")
}

func (c configVisitor) leftClick() shape {
	if !c.Since(1, 1) {
		return nil
	}
	return scalar[bool]
}

func (c configVisitor) reader() *configArgumentReader {
	r := &configArgumentReader{visitor: c, security: c.securityConfig(), build: c.buildConfig(), bundle: c.bundleConfig()}
	r.app = c.appConfig(r.security)
	r.config = configRecord("Config",
		shapeField{[]string{"$schema"}, optional(scalar[string]), isOption},
		shapeField{[]string{"productName", "product-name"}, optional(scalar[string]), isOption},
		shapeField{[]string{"mainBinaryName", "main-binary-name"}, optional(scalar[string]), isOption},
		shapeField{[]string{"version"}, optional(c.version), hasDefault},
		shapeField{[]string{"identifier"}, scalar[string], required},
		shapeField{[]string{"app"}, r.app, hasDefault},
		shapeField{[]string{"build"}, r.build, hasDefault},
		shapeField{[]string{"bundle"}, r.bundle, hasDefault},
		shapeField{[]string{"plugins"}, configPlugins, hasDefault},
	)
	return r
}

func (c configVisitor) appConfig(security shape) shape {
	return configRecord("AppConfig",
		shapeField{[]string{"windows"}, c.windowConfigs(), hasDefault},
		shapeField{[]string{"security"}, security, hasDefault},
		shapeField{[]string{"trayIcon", "tray-icon"}, optional(c.trayIconConfig()), isOption},
		shapeField{[]string{"macOSPrivateApi", "macos-private-api"}, scalar[bool], hasDefault},
		shapeField{[]string{"withGlobalTauri", "with-global-tauri"}, scalar[bool], hasDefault},
		shapeField{[]string{"enableGTKAppId", "enable-gtk-app-id"}, scalar[bool], hasDefault},
		shapeField{[]string{"appDirectoriesOverride", "app-directories-override"}, c.since(10, optional(configDirectories)), isOption},
		shapeField{[]string{"androidTauriProtocolHostname", "android-tauri-protocol-hostname"}, c.since(11, optional(configValue)), isOption},
	)
}

func (c configVisitor) securityConfig() shape {
	return configRecord("SecurityConfig",
		shapeField{[]string{"csp"}, optional(configChoice(tauriutils.DecodeCsp)), isOption},
		shapeField{[]string{"devCsp", "dev-csp"}, optional(configChoice(tauriutils.DecodeCsp)), isOption},
		shapeField{[]string{"freezePrototype", "freeze-prototype"}, scalar[bool], hasDefault},
		shapeField{[]string{"dangerousDisableAssetCspModification", "dangerous-disable-asset-csp-modification"}, untagged("DisabledCspModificationKind", scalar[bool], sequence(scalar[string])), hasDefault},
		shapeField{[]string{"assetProtocol", "asset-protocol"}, c.assetProtocolConfig(), hasDefault},
		shapeField{[]string{"pattern"}, configPattern, hasDefault},
		shapeField{[]string{"capabilities"}, sequence(configCapability), hasDefault},
		shapeField{[]string{"headers"}, c.since(1, optional(c.headerConfig())), hasDefault},
	)
}

func (c configVisitor) buildConfig() shape {
	watchNames := []string{"additionalWatchFolders", "additional-watch-directories"}
	if c.Minor >= 10 {
		watchNames = append(watchNames, "additional-watch-folders")
	}
	return configRecord("BuildConfig",
		shapeField{[]string{"runner"}, optional(c.runner), isOption},
		shapeField{[]string{"devUrl", "dev-url"}, optional(configURL), isOption},
		shapeField{[]string{"frontendDist", "frontend-dist"}, optional(configValue), isOption},
		shapeField{[]string{"beforeDevCommand", "before-dev-command"}, optional(configValue), isOption},
		shapeField{[]string{"beforeBuildCommand", "before-build-command"}, optional(configValue), isOption},
		shapeField{[]string{"beforeBundleCommand", "before-bundle-command"}, optional(configValue), isOption},
		shapeField{[]string{"features"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"removeUnusedCommands", "remove-unused-commands"}, c.since(3, scalar[bool]), hasDefault},
		shapeField{watchNames, c.since(7, sequence(expectString("path string"))), hasDefault},
		shapeField{[]string{"windows"}, c.since(10, c.windowsBuildConfig()), hasDefault},
	)
}

func (c configVisitor) windowsBuildConfig() shape {
	return configRecord("WindowsBuildConfig",
		shapeField{[]string{"staticVCRuntime", "static-vc-runtime", "staticVcRuntime"}, scalar[bool], hasDefault},
	)
}

func (c configVisitor) trayIconConfig() shape {
	return configRecord("TrayIconConfig",
		shapeField{[]string{"id"}, optional(scalar[string]), isOption},
		shapeField{[]string{"iconPath", "icon-path"}, expectString("path string"), required},
		shapeField{[]string{"iconAsTemplate", "icon-as-template"}, scalar[bool], hasDefault},
		shapeField{[]string{"iconIsTemplate", "icon-is-template"}, c.since(11, scalar[bool]), hasDefault},
		shapeField{[]string{"menuOnLeftClick", "menu-on-left-click"}, scalar[bool], hasDefault},
		shapeField{[]string{"showMenuOnLeftClick", "show-menu-on-left-click"}, c.leftClick(), hasDefault},
		shapeField{[]string{"showMenuOnRightClick", "show-menu-on-right-click"}, c.since(11, scalar[bool]), hasDefault},
		shapeField{[]string{"title"}, optional(scalar[string]), isOption},
		shapeField{[]string{"tooltip"}, optional(scalar[string]), isOption},
		shapeField{[]string{"autosaveName", "autosave-name"}, c.since(11, optional(scalar[string])), isOption},
	)
}

func (c configVisitor) assetProtocolConfig() shape {
	return configRecord("AssetProtocolConfig",
		shapeField{[]string{"scope"}, configValue, hasDefault},
		shapeField{[]string{"enable"}, scalar[bool], hasDefault},
	)
}

func (c configVisitor) headerConfig() shape {
	return configRecord("HeaderConfig",
		shapeField{[]string{"Access-Control-Allow-Credentials"}, optional(configValue), isOption},
		shapeField{[]string{"Access-Control-Allow-Headers"}, optional(configValue), isOption},
		shapeField{[]string{"Access-Control-Allow-Methods"}, optional(configValue), isOption},
		shapeField{[]string{"Access-Control-Expose-Headers"}, optional(configValue), isOption},
		shapeField{[]string{"Access-Control-Max-Age"}, optional(configValue), isOption},
		shapeField{[]string{"Cross-Origin-Embedder-Policy"}, optional(configValue), isOption},
		shapeField{[]string{"Cross-Origin-Opener-Policy"}, optional(configValue), isOption},
		shapeField{[]string{"Cross-Origin-Resource-Policy"}, optional(configValue), isOption},
		shapeField{[]string{"Permissions-Policy"}, optional(configValue), isOption},
		shapeField{[]string{"Service-Worker-Allowed"}, c.since(5, optional(configValue)), isOption},
		shapeField{[]string{"Timing-Allow-Origin"}, optional(configValue), isOption},
		shapeField{[]string{"X-Content-Type-Options"}, optional(configValue), isOption},
		shapeField{[]string{"Tauri-Custom-Header"}, optional(configValue), isOption},
	)
}

func (c configVisitor) bundleConfig() shape {
	return configRecord("BundleConfig",
		shapeField{[]string{"active"}, scalar[bool], hasDefault},
		shapeField{[]string{"targets"}, c.targets, hasDefault},
		shapeField{[]string{"createUpdaterArtifacts"}, configValue, hasDefault},
		shapeField{[]string{"publisher"}, optional(scalar[string]), isOption},
		shapeField{[]string{"homepage"}, optional(scalar[string]), isOption},
		shapeField{[]string{"icon"}, sequence(scalar[string]), hasDefault},
		shapeField{[]string{"resources"}, optional(configValue), isOption},
		shapeField{[]string{"copyright"}, optional(scalar[string]), isOption},
		shapeField{[]string{"license"}, optional(scalar[string]), isOption},
		shapeField{[]string{"licenseFile", "license-file"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"category"}, optional(scalar[string]), isOption},
		shapeField{[]string{"fileAssociations"}, optional(sequence(c.fileAssociation())), isOption},
		shapeField{[]string{"shortDescription", "short-description"}, optional(scalar[string]), isOption},
		shapeField{[]string{"longDescription", "long-description"}, optional(scalar[string]), isOption},
		shapeField{[]string{"useLocalToolsDir", "use-local-tools-dir"}, scalar[bool], hasDefault},
		shapeField{[]string{"externalBin", "external-bin"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"windows"}, c.windowsConfig(), hasDefault},
		shapeField{[]string{"linux"}, c.linuxConfig(), hasDefault},
		shapeField{[]string{"macOS", "macos"}, c.macConfig(), hasDefault},
		shapeField{[]string{"iOS", "ios"}, c.iosConfig(), hasDefault},
		shapeField{[]string{"android"}, c.androidConfig(), hasDefault},
	)
}

func (c configVisitor) macConfig() shape {
	return configRecord("MacConfig",
		shapeField{[]string{"frameworks"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"files"}, configFiles, hasDefault},
		shapeField{[]string{"bundleVersion", "bundle-version"}, c.since(4, optional(scalar[string])), isOption},
		shapeField{[]string{"bundleName", "bundle-name"}, c.since(5, optional(scalar[string])), isOption},
		shapeField{[]string{"minimumSystemVersion", "minimum-system-version"}, optional(scalar[string]), hasDefault},
		shapeField{[]string{"exceptionDomain", "exception-domain"}, optional(scalar[string]), isOption},
		shapeField{[]string{"signingIdentity", "signing-identity"}, optional(scalar[string]), isOption},
		shapeField{[]string{"hardenedRuntime", "hardened-runtime"}, scalar[bool], hasDefault},
		shapeField{[]string{"providerShortName", "provider-short-name"}, optional(scalar[string]), isOption},
		shapeField{[]string{"entitlements"}, optional(scalar[string]), isOption},
		shapeField{[]string{"infoPlist", "info-plist"}, c.since(8, optional(expectString("path string"))), isOption},
		shapeField{[]string{"dmg"}, c.dmgConfig(), hasDefault},
	)
}

func (c configVisitor) dmgConfig() shape {
	return configRecord("DmgConfig",
		shapeField{[]string{"background"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"windowPosition"}, optional(configPoint("Position", "x", "y")), isOption},
		shapeField{[]string{"windowSize", "window-size"}, configPoint("Size", "width", "height"), hasDefault},
		shapeField{[]string{"appPosition", "app-position"}, configPoint("Position", "x", "y"), hasDefault},
		shapeField{[]string{"applicationFolderPosition", "application-folder-position"}, configPoint("Position", "x", "y"), hasDefault},
	)
}

func (c configVisitor) linuxConfig() shape {
	return configRecord("LinuxConfig",
		shapeField{[]string{"appimage"}, c.appImageConfig(), hasDefault},
		shapeField{[]string{"deb"}, c.debConfig(), hasDefault},
		shapeField{[]string{"rpm"}, c.rpmConfig(), hasDefault},
		shapeField{[]string{"pacman"}, c.since(11, c.pacmanConfig()), hasDefault},
	)
}

func (c configVisitor) windowsConfig() shape {
	return configRecord("WindowsConfig",
		shapeField{[]string{"digestAlgorithm", "digest-algorithm"}, optional(scalar[string]), isOption},
		shapeField{[]string{"certificateThumbprint", "certificate-thumbprint"}, optional(scalar[string]), isOption},
		shapeField{[]string{"timestampUrl", "timestamp-url"}, optional(scalar[string]), isOption},
		shapeField{[]string{"tsp"}, scalar[bool], hasDefault},
		shapeField{[]string{"webviewInstallMode", "webview-install-mode"}, configTagged("WebviewInstallMode", "skip", "downloadBootstrapper", "embedBootstrapper", "offlineInstaller", "fixedRuntime"), hasDefault},
		shapeField{[]string{"allowDowngrades", "allow-downgrades"}, scalar[bool], hasDefault},
		shapeField{[]string{"minimumWebview2Version", "minimum-webview2-version"}, c.since(9, optional(scalar[string])), isOption},
		shapeField{[]string{"wix"}, optional(c.wixConfig()), isOption},
		shapeField{[]string{"nsis"}, optional(c.nsisConfig()), isOption},
		shapeField{[]string{"signCommand", "sign-command"}, optional(configValue), isOption},
		shapeField{[]string{"bundleVCRuntime", "bundle-vc-runtime", "bundleVcRuntime"}, c.since(10, scalar[bool]), hasDefault},
	)
}

func (c configVisitor) androidConfig() shape {
	return configRecord("AndroidConfig",
		shapeField{[]string{"minSdkVersion", "min-sdk-version"}, configU32, hasDefault},
		shapeField{[]string{"versionCode", "version-code"}, optional(configU32), isOption},
		shapeField{[]string{"autoIncrementVersionCode", "auto-increment-version-code"}, c.since(8, scalar[bool]), hasDefault},
		shapeField{[]string{"debugApplicationIdSuffix", "debug-application-id-suffix"}, c.since(9, optional(scalar[string])), isOption},
	)
}

func (c configVisitor) iosConfig() shape {
	return configRecord("IosConfig",
		shapeField{[]string{"template"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"frameworks"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"developmentTeam", "development-team"}, optional(scalar[string]), isOption},
		shapeField{[]string{"bundleVersion", "bundle-version"}, c.since(4, optional(scalar[string])), isOption},
		shapeField{[]string{"minimumSystemVersion", "minimum-system-version"}, scalar[string], hasDefault},
		shapeField{[]string{"infoPlist", "info-plist"}, c.since(8, optional(expectString("path string"))), isOption},
	)
}

func (c configVisitor) debConfig() shape {
	return configRecord("DebConfig",
		shapeField{[]string{"depends"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"recommends"}, c.since(1, optional(sequence(scalar[string]))), isOption},
		shapeField{[]string{"provides"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"conflicts"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"replaces"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"files"}, configFiles, hasDefault},
		shapeField{[]string{"section"}, optional(scalar[string]), isOption},
		shapeField{[]string{"priority"}, optional(scalar[string]), isOption},
		shapeField{[]string{"changelog"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"desktopTemplate", "desktop-template"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"preInstallScript", "pre-install-script"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"postInstallScript", "post-install-script"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"preRemoveScript", "pre-remove-script"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"postRemoveScript", "post-remove-script"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"compression"}, c.since(11, optional(configCompression("DebCompression"))), isOption},
	)
}

func (c configVisitor) appImageConfig() shape {
	return configRecord("AppImageConfig",
		shapeField{[]string{"bundleMediaFramework", "bundle-media-framework"}, scalar[bool], hasDefault},
		shapeField{[]string{"files"}, configFiles, hasDefault},
	)
}

func (c configVisitor) rpmConfig() shape {
	return configRecord("RpmConfig",
		shapeField{[]string{"depends"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"recommends"}, c.since(1, optional(sequence(scalar[string]))), isOption},
		shapeField{[]string{"provides"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"conflicts"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"obsoletes"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"release"}, scalar[string], hasDefault},
		shapeField{[]string{"epoch"}, configU32, hasDefault},
		shapeField{[]string{"files"}, configFiles, hasDefault},
		shapeField{[]string{"desktopTemplate", "desktop-template"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"preInstallScript", "pre-install-script"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"postInstallScript", "post-install-script"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"preRemoveScript", "pre-remove-script"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"postRemoveScript", "post-remove-script"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"compression"}, c.since(1, optional(configCompression("RpmCompression"))), isOption},
	)
}

func (c configVisitor) pacmanConfig() shape {
	return configRecord("PacmanConfig",
		shapeField{[]string{"pkgname"}, optional(scalar[string]), isOption},
		shapeField{[]string{"pkgrel"}, optional(scalar[string]), isOption},
		shapeField{[]string{"epoch"}, optional(configU32), isOption},
		shapeField{[]string{"maintainer"}, optional(scalar[string]), isOption},
		shapeField{[]string{"depends"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"optdepends"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"provides"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"conflicts"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"replaces"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"files"}, configFiles, hasDefault},
		shapeField{[]string{"desktopTemplate"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"install"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"changelog"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"source"}, optional(sequence(scalar[string])), isOption},
	)
}

func (c configVisitor) nsisConfig() shape {
	return configRecord("NsisConfig",
		shapeField{[]string{"template"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"installerTarget", "installer-target"}, c.since(11, variants("x86-unicode", "x86-ansi", "amd64-unicode")), hasDefault},
		shapeField{[]string{"headerImage", "header-image"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"sidebarImage", "sidebar-image"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"installerIcon", "install-icon"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"uninstallerIcon", "uninstaller-icon"}, c.since(9, optional(expectString("path string"))), isOption},
		shapeField{[]string{"uninstallerHeaderImage", "uninstaller-header-image"}, c.since(9, optional(expectString("path string"))), isOption},
		shapeField{[]string{"installMode", "install-mode"}, variants("currentUser", "perMachine", "both"), hasDefault},
		shapeField{[]string{"languages"}, optional(sequence(scalar[string])), isOption},
		shapeField{[]string{"customLanguageFiles"}, optional(configFiles), isOption},
		shapeField{[]string{"displayLanguageSelector", "display-language-selector"}, scalar[bool], hasDefault},
		shapeField{[]string{"compression"}, variants("zlib", "bzip2", "lzma", "none"), hasDefault},
		shapeField{[]string{"startMenuFolder", "start-menu-folder"}, optional(scalar[string]), isOption},
		shapeField{[]string{"installerHooks", "installer-hooks"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"minimumWebview2Version", "minimum-webview2-version"}, optional(scalar[string]), isOption},
	)
}

func (c configVisitor) wixConfig() shape {
	return configRecord("WixConfig",
		shapeField{[]string{"version"}, optional(scalar[string]), isOption},
		shapeField{[]string{"upgradeCode", "upgrade-code"}, optional(c.uuid), isOption},
		shapeField{[]string{"language"}, configValue, hasDefault},
		shapeField{[]string{"template"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"fragmentPaths", "fragment-paths"}, sequence(expectString("path string")), hasDefault},
		shapeField{[]string{"componentGroupRefs", "component-group-refs"}, sequence(scalar[string]), hasDefault},
		shapeField{[]string{"componentRefs", "component-refs"}, sequence(scalar[string]), hasDefault},
		shapeField{[]string{"featureGroupRefs", "feature-group-refs"}, sequence(scalar[string]), hasDefault},
		shapeField{[]string{"featureRefs", "feature-refs"}, sequence(scalar[string]), hasDefault},
		shapeField{[]string{"mergeRefs", "merge-refs"}, sequence(scalar[string]), hasDefault},
		shapeField{[]string{"enableElevatedUpdateTask", "enable-elevated-update-task"}, scalar[bool], hasDefault},
		shapeField{[]string{"bannerPath", "banner-path"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"dialogImagePath", "dialog-image-path"}, optional(expectString("path string")), isOption},
		shapeField{[]string{"fipsCompliant", "fips-compliant"}, c.since(7, scalar[bool]), hasDefault},
	)
}

func (c configVisitor) fileAssociation() shape {
	return configRecord("FileAssociation",
		shapeField{[]string{"ext"}, sequence(scalar[string]), required},
		shapeField{[]string{"contentTypes", "content-types"}, c.since(8, optional(sequence(scalar[string]))), isOption},
		shapeField{[]string{"name"}, optional(scalar[string]), isOption},
		shapeField{[]string{"description"}, optional(scalar[string]), isOption},
		shapeField{[]string{"role"}, variants("Editor", "Viewer", "Shell", "QLGenerator", "None"), hasDefault},
		shapeField{[]string{"mimeType", "mime-type"}, optional(scalar[string]), isOption},
		shapeField{[]string{"rank"}, c.since(4, variants("Default", "Owner", "Alternate", "None")), hasDefault},
		shapeField{[]string{"exportedType"}, c.since(8, optional(configExportedType)), isOption},
		shapeField{[]string{"androidIntentActionFilters", "android-intent-action-filters"}, c.since(9, optional(sequence(variants("send", "sendMultiple", "view")))), isOption},
	)
}
