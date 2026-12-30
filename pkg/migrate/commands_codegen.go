package migrate

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/semver"
)

// commandMethods reserves every original Go spelling before choosing a
// numeric suffix. BindStruct derives lower camel case aliases, so those
// need to stay distinct too. The page always uses the original Rust name.
type commandMethods map[string]int

func (m commandMethods) reserve(name string) { m[toLowerCamelCase(name)] = 0 }

func (m commandMethods) take(name string) string {
	key := toLowerCamelCase(name)
	if m[key] == 0 {
		m[key] = 1
		return name
	}
	for n := m[key] + 1; ; n++ {
		next := fmt.Sprintf("%s%d", name, n)
		alias := toLowerCamelCase(next)
		if _, reserved := m[alias]; !reserved {
			m[key], m[alias] = n, 1
			return next
		}
	}
}

func (p RustParam) isChannel() bool {
	return p.GoType == "string" && (p.Channel || isCommandChannel(p.RustType))
}

// Tauri extracts arguments left to right. A failed handle lookup must not
// mask a decoding error for an earlier argument, or vice versa.
func (c RustCommand) webviewWindowIndex() int {
	for _, p := range c.InjectedParams {
		if p.injectedKind == "WebviewWindow" {
			return p.beforeArg
		}
	}
	return -1
}

func (c RustCommand) takesRequest() bool {
	for _, p := range c.InjectedParams {
		base, _, generic := strings.Cut(stripRustRefAndLifetime(p.RustType), "<")
		if p.GoType == "tauricmd.Request" || isRequestParam(strings.TrimSpace(base), generic) {
			return true
		}
	}
	return false
}

// A migrated application's generated main and backend live together. Bind
// only the Rust wire names. Binding the whole Go struct would expose extra
// methods, including any exported helpers added during the port.
func emitAppCommands(buf *bytes.Buffer, plan normalizedCodegenPlan) {
	buf.WriteString(`// MigratedCommandTarget is satisfied by core.App and *ipc.Router.
type MigratedCommandTarget interface {
    Bind(string, core.InvokeHandler)
}

// RegisterMigratedCommands exposes the Tauri commands under their frontend names.
func RegisterMigratedCommands(target MigratedCommandTarget, backend *MigratedBackend) error {
    if target == nil || backend == nil { return fmt.Errorf("target and backend must not be nil") }
    if app, ok := target.(core.App); ok { backend.app = app }
`)
	emitCommandGroup(buf, plan, nil)
	buf.WriteString("return nil\n}\n\n")
	plugins := plan.plugins
	if len(plugins) == 0 {
		return
	}
	buf.WriteString(`// MigratedPlugins keeps plugin handlers separate from app commands.
// Add native plugin hooks on the corresponding builder before Build.
func MigratedPlugins(backend *MigratedBackend) []gourirt.TauriPlugin {
    var plugins []gourirt.TauriPlugin
`)
	for _, p := range plugins {
		if !p.inSetup || p.alsoAtStartup {
			buf.WriteString("{\n")
			emitSourcePlugin(buf, plan, p)
			buf.WriteString("plugins=append(plugins,target.Build())\n}\n")
		}
	}
	buf.WriteString("return plugins\n}\n\n")
	for _, p := range plugins {
		if p.inSetup {
			fmt.Fprintf(buf, "// Install %q inside setup, after configured windows are created.\nfunc %s(backend *MigratedBackend) gourirt.TauriPlugin {\n", p.name, p.setupFactory())
			emitSourcePlugin(buf, plan, p)
			buf.WriteString("return target.Build()\n}\n\n")
		}
	}
}

func emitSourcePlugin(buf *bytes.Buffer, plan normalizedCodegenPlan, p *sourcePlugin) {
	fmt.Fprintf(buf, "target:=gourirt.NewPluginBuilder(%q)\n", p.name)
	if p.script != "" {
		method := "JSInitScript"
		if p.allFrames {
			method = "JSInitScriptOnAllFrames"
		}
		fmt.Fprintf(buf, "target.%s(%s)\n", method, p.script)
	}
	if setup := p.setup; setup != nil {
		fmt.Fprintf(buf, "gourirt.PluginSetup(target, func(app gourirt.AppHandle,api *gourirt.PluginAPI[%s])error{\n%sreturn nil\n})\n", setup.typ, setup.body)
	}
	for _, call := range p.callbacks {
		fmt.Fprintf(buf, "target.%s\n", call)
	}
	if len(p.hooks) > 0 {
		fmt.Fprintf(buf, "// TODO(gouri-migrate): port %s on this plugin builder.\n", strings.Join(p.hooks, ", "))
	}
	emitCommandGroup(buf, plan, p)
}

func commandPlugins(commands []RustCommand) []*sourcePlugin {
	var plugins []*sourcePlugin
	for _, cmd := range commands {
		if p := cmd.plugin; p != nil && !slices.Contains(plugins, p) {
			plugins = append(plugins, p)
		}
	}
	slices.SortStableFunc(plugins, func(a, b *sourcePlugin) int { return cmp.Compare(a.order, b.order) })
	return plugins
}

func emitCommandGroup(buf *bytes.Buffer, plan normalizedCodegenPlan, plugin *sourcePlugin) {
	for _, cmd := range plan.commands {
		if cmd.plugin != plugin {
			continue
		}
		if cmd.platform != "" {
			fmt.Fprintf(buf, "if %s {\n", cmd.platform)
		}
		if cmd.RustFunction != "" && cmd.RustFunction != cmd.localName() {
			fmt.Fprintf(buf, "// Tauri function: %q\n", cmd.RustFunction)
		}
		bind := "Bind"
		if plugin != nil && cmd.IsAsync {
			bind = "BindAsync"
		}
		fmt.Fprintf(buf, "target.%s(%q, func(ctx context.Context, payload json.RawMessage) (any,error) {\n", bind, cmd.localName())
		args := "ctx"
		takesRequest := cmd.takesRequest()
		if len(cmd.Params) > 0 || takesRequest {
			fmt.Fprintf(buf, "request:=tauricmd.NewRequest(ctx,%q,payload)", cmd.localName())
			if cmd.preserveOrder != "" {
				fmt.Fprintf(buf, ".WithPreserveOrder(%s)", cmd.preserveOrder)
			}
			if cmd.floatRoundtrip != "" {
				fmt.Fprintf(buf, ".WithFloatRoundtrip(%s)", cmd.floatRoundtrip)
			}
			if cmd.arbitraryPrecision != "" {
				fmt.Fprintf(buf, ".WithArbitraryPrecision(%s,%q)", cmd.arbitraryPrecision, cmd.serdeVersion)
			}
			if cmd.ryu {
				buf.WriteString(".WithRyu()")
			}
			buf.WriteByte('\n')
			if takesRequest {
				buf.WriteString("ctx=request.Context(ctx)\n")
			}
		}
		if len(cmd.Params) > 0 {
			diagnostic := cmd.diagnosticName()
			fmt.Fprintf(buf, "in:=request.Args(%q)\nvar args %s\n", diagnostic, plan.argsStructMap[cmd.GoMethodName])
			if hasCommandChannels([]RustCommand{cmd}) {
				buf.WriteString("if backend.trackChannels { var finishChannels func(); ctx,finishChannels=in.TrackChannels(ctx);defer finishChannels() }\n")
			}
			for i, p := range cmd.Params {
				cmd.emitInjected(buf, i)
				if p.isChannel() {
					fmt.Fprintf(buf, "if err:=in.DecodeChannel(%q,&args.%s);err!=nil{return nil,err}\n", p.JSONName, p.GoName)
					continue
				}
				fmt.Fprintf(buf, "if err:=in.Decode(%q,%q,&args.%s);err!=nil{return nil,err}\n", p.JSONName, plan.scalarHint(p.RustType, p.GoType), p.GoName)
			}
			args += ",args"
		}
		cmd.emitInjected(buf, len(cmd.Params))
		for _, p := range cmd.InjectedParams {
			if p.backendType() != "" {
				args += "," + p.GoName
			}
		}
		call := "backend." + cmd.GoMethodName + "(" + args + ")"
		switch {
		case cmd.ReturnsIPCResponse:
			fmt.Fprintf(buf, "return tauricmd.EncodeResponse(%s)\n", call)
		case cmd.GoReturn == "":
			fmt.Fprintf(buf, "return nil,%s\n", call)
		default:
			fmt.Fprintf(buf, "return %s\n", call)
		}
		buf.WriteString("})\n")
		if cmd.platform != "" {
			buf.WriteString("}\n")
		}
	}
}

// Keep fixed lengths and Serde wire types in generated app bindings.
// Refine the scanner's public mapping without rebuilding names chosen for
// imported, renamed or generic types.
func (p *normalizedCodegenPlan) appWireType(rust, goType string) string {
	if !strings.Contains(rust, "::") && !strings.Contains(goType, "map[") && (!strings.Contains(rust, ";") || !strings.Contains(goType, "[]")) &&
		!strings.Contains(rust, "OsStr") && !strings.Contains(rust, "CStr") &&
		!strings.Contains(rust, "128") && !strings.Contains(rust, "Duration") && !strings.Contains(rust, "SystemTime") && !strings.Contains(rust, "Set") {
		return goType
	}
	rust = stripRustRefAndLifetime(rust)
	name := strings.TrimPrefix(rust, "::")
	if binding := windowBinding(name, p.collectionScalar); binding != "" {
		if binding == "tauricmd.WindowEffectsConfig" && len(p.commands) > 0 && p.commands[0].classicEffects {
			return "tauricmd.ClassicWindowEffectsConfig"
		}
		return binding
	}
	if nz := nonZeroHint(name); nz != "" {
		name = nz
	}
	if t := byteStringType(name); t != "" && goType == "string" {
		return t
	}
	switch name {
	case "serde_json::Number":
		return "json.Number"
	case "i128", "std::primitive::i128", "core::primitive::i128", "NonZeroI128":
		if goType == "int64" {
			return "tauricmd.Int128"
		}
	case "u128", "std::primitive::u128", "core::primitive::u128", "NonZeroU128":
		if goType == "uint64" {
			return "tauricmd.Uint128"
		}
	case "std::time::Duration", "core::time::Duration", "Duration":
		if goType == "int64" {
			return "tauricmd.Duration"
		}
	case "std::time::SystemTime", "SystemTime":
		if goType == "string" {
			return "tauricmd.SystemTime"
		}
	}
	if strings.HasPrefix(rust, "[") && len(rust) > 2 && strings.HasSuffix(rust, "]") && strings.HasPrefix(goType, "[]") {
		parts := splitTopLevel(rust[1:len(rust)-1], ';')
		size := ""
		if len(parts) == 2 {
			// Serde provides Deserialize for [T; 0] through [T; 32].
			// Never copy an unevaluated Rust expression into generated Go.
			literal := strings.TrimSuffix(strings.TrimSpace(parts[1]), "usize")
			literal = strings.ReplaceAll(literal, "_", "")
			base := 10
			if strings.HasPrefix(literal, "0x") || strings.HasPrefix(literal, "0o") || strings.HasPrefix(literal, "0b") {
				base = 0
			}
			if n, err := strconv.ParseUint(literal, base, 8); err == nil && n <= 32 {
				size = strconv.Itoa(int(n))
			}
		}
		return "[" + size + "]" + p.appWireType(parts[0], goType[2:])
	}
	if option, ok := unwrapGenericType(rust, "Option"); ok && strings.HasPrefix(goType, "*") {
		return "*" + p.appWireType(option, goType[1:])
	}
	if elem, ok := unwrapGenericType(rust, "HashSet", "IndexSet", "BTreeSet"); ok && strings.HasPrefix(goType, "[]") {
		kind, _, _ := strings.Cut(rust, "<")
		kind = lastRustName(strings.TrimSpace(kind))
		item := p.appWireType(elem, goType[2:])
		if kind == "BTreeSet" {
			if t := byteStringType(p.collectionScalar(elem)); t != "" {
				return "tauricmd.ByteStringSet[" + t + "]"
			}
		}
		switch p.keyScalarHint(elem) {
		case "IpAddr", "Ipv4Addr", "Ipv6Addr":
			if kind == "BTreeSet" {
				return "tauricmd.IPSet"
			}
			item = "tauricmd.IPAddress"
		case "SocketAddr", "SocketAddrV4", "SocketAddrV6":
			if kind == "BTreeSet" {
				return "tauricmd.SocketSet"
			}
			item = "tauricmd.SocketAddress"
		case "PathBuf":
			item = "tauricmd.PathBuf"
		default:
			if p.collectionGoScalar(item) == "" {
				return "[]" + item
			}
		}
		return "tauricmd." + kind + "[" + item + "]"
	}
	if elem, ok := unwrapGenericType(rust, "Vec", "VecDeque", "ThinVec", "SmallVec"); ok && strings.HasPrefix(goType, "[]") {
		if _, small := unwrapGenericType(rust, "SmallVec", "ThinVec"); small && len(elem) > 2 && strings.HasPrefix(elem, "[") && strings.HasSuffix(elem, "]") {
			// Inline storage capacity does not restrict a vector's length.
			elem = splitTopLevel(elem[1:len(elem)-1], ';')[0]
		}
		return "[]" + p.appWireType(elem, goType[2:])
	}
	if inner, ok := unwrapGenericType(rust, "HashMap", "BTreeMap", "IndexMap", "FxHashMap", "AHashMap"); ok && strings.HasPrefix(goType, "map[") {
		if parts := splitTopLevel(inner, ','); len(parts) >= 2 {
			if key, value, ok := strings.Cut(goType, "]"); ok {
				value = p.appWireType(parts[1], value)
				original := p.collectionScalar(parts[0])
				if t := byteStringType(original); t != "" {
					if prefix, ok := strings.CutSuffix(value, "[]byte"); ok {
						value = prefix + "tauricmd.Bytes"
					}
					return "tauricmd.ByteStringMap[" + t + "," + value + "]"
				}
				if original == "serde_json::Number" {
					return "map[json.Number]" + value
				}
				key = p.appWireType(parts[0], strings.TrimPrefix(key, "map["))
				if scalar := p.collectionGoScalar(key); scalar != "" {
					kind, _, _ := strings.Cut(rust, "<")
					kind = lastRustName(strings.TrimSpace(kind))
					// The normal object writer already sorts string and
					// boolean keys in Rust order. Paths compare by component.
					path := p.keyScalarHint(parts[0]) == "PathBuf"
					if kind == "IndexMap" || kind == "BTreeMap" && (path || scalar != "string" && scalar != "bool") {
						if path {
							key = "tauricmd.PathBuf"
						}
						return "tauricmd." + kind + "[" + key + "," + value + "]"
					}
				}
				return "map[" + key + "]" + value
			}
		}
	}
	if inner, ok := unwrapGenericType(rust, "Box", "Arc", "Rc", "Mutex", "RwLock", "Pin", "Cell", "RefCell", "Cow"); ok && inner != "" {
		parts := splitTopLevel(inner, ',')
		return p.appWireType(parts[len(parts)-1], goType)
	}
	return goType
}

// A user-defined Ord implementation cannot be inferred from the Go shape.
// Only choose a collection binding when its key order is known.
func (p *normalizedCodegenPlan) collectionGoScalar(typ string) string {
	for i := 0; i <= len(p.typeAliases); i++ {
		switch typ {
		case "int", "int64", "uint", "uint64", "byte", "string", "bool", "tauricmd.Int128", "tauricmd.Uint128":
			return typ
		}
		found := false
		for _, alias := range p.typeAliases {
			if alias.Name == typ {
				typ = alias.GoTarget
				found = true
				break
			}
		}
		if !found {
			break
		}
	}
	return ""
}

func isJSONValueType(rust string) bool {
	for {
		rust = stripRustRefAndLifetime(strings.TrimSpace(rust))
		if rust == "serde_json::Value" || rust == "Value" {
			return true
		}
		if strings.HasPrefix(rust, "[") && strings.HasSuffix(rust, "]") {
			parts := splitTopLevel(rust[1:len(rust)-1], ';')
			if len(parts) == 0 {
				return false
			}
			rust = parts[0]
			continue
		}
		inner, ok := unwrapGenericType(rust, "Option", "Vec", "VecDeque", "BTreeSet", "HashSet", "Box", "Rc", "Arc", "HashMap", "BTreeMap", "IndexMap", "Map")
		if !ok {
			return false
		}
		args := splitTopLevel(inner, ',')
		if len(args) == 0 {
			return false
		}
		rust = args[len(args)-1]
	}
}

// useSequenceTypes covers every emitted byte slice, including the inner
// sequence in Vec<Vec<u8>>. It runs after type resolution so the library's
// qualified identifier cannot be mistaken for an unresolved Rust struct.
func (p *normalizedCodegenPlan) useSequenceTypes() bool {
	used := false
	ordered := false
	for _, cmd := range p.commands {
		ordered = ordered || cmd.preserveOrder != "" || cmd.arbitraryPrecision != ""
	}
	convert := func(rust string, typ *string) {
		*typ = p.appWireType(rust, *typ)
		used = used || strings.Contains(*typ, "tauricmd.")
		p.pluginTypes = p.pluginTypes || strings.Contains(*typ, "tauriplugin.")
		// Keep the JSON bytes of a Value when object order or exact
		// number tokens matter, including inside collections.
		// Generic maps close after their last value type.
		core := strings.TrimRight(*typ, "]")
		closing := (*typ)[len(core):]
		if ordered && strings.HasSuffix(core, "any") && isJSONValueType(rust) {
			core = strings.TrimSuffix(core, "any") + "json.RawMessage"
		}
		if prefix, ok := strings.CutSuffix(core, "[]uint8"); ok {
			core = prefix + "[]byte"
		}
		if prefix, ok := strings.CutSuffix(core, "[]byte"); ok {
			core = prefix + "tauricmd.Bytes"
			used = true
		}
		*typ = core + closing
	}
	for i := range p.typeAliases {
		convert(p.typeAliases[i].RustTarget, &p.typeAliases[i].GoTarget)
	}
	for _, s := range p.structs {
		for i := range s.Fields {
			f := &s.Fields[i]
			if hint := p.timestampHint(*f); hint != "" {
				f.timestamp = hint
				if strings.HasPrefix(f.GoType, "*") {
					f.GoType = "*int64"
				} else {
					f.GoType = "int64"
				}
				continue
			}
			convert(f.RustType, &f.GoType)
		}
	}
	for i := range p.commands {
		cmd := &p.commands[i]
		ret, _ := commandSuccessType(cmd.RustReturn)
		if cmd.bindingExpr != "" {
			ret = cmd.bindingExpr
		}
		convert(ret, &cmd.GoReturn)
		for j := range cmd.Params {
			convert(cmd.Params[j].RustType, &cmd.Params[j].GoType)
		}
	}
	return used
}

func byteStringType(rust string) string {
	switch strings.TrimPrefix(rust, "::") {
	case "CString", "CStr", "std::ffi::CString", "std::ffi::CStr", "alloc::ffi::CString", "core::ffi::CStr":
		return "tauricmd.CString"
	case "OsString", "OsStr", "std::ffi::OsString", "std::ffi::OsStr":
		return "tauricmd.OSString"
	}
	return ""
}

// Follow a bounded chain of user aliases even if the key was already
// rewritten to string by the encoding/json compatibility pass.
func (p *normalizedCodegenPlan) collectionScalar(rust string) string {
	for i := 0; i <= len(p.typeAliases); i++ {
		rust = stripRustRefAndLifetime(rust)
		if strings.ContainsAny(rust, "<([") || bindingPath(rust) {
			break
		}
		name := lastRustName(rust)
		target := ""
		for _, a := range p.typeAliases {
			if a.Name == name || a.RustName == name {
				target = a.RustTarget
				break
			}
		}
		if target == "" {
			break
		}
		rust = target
	}
	return rust
}

// The Go representation stays a string. Preserve the source visitor for
// validation, canonical spelling and type errors in values and map keys.
func stringScalarHint(rust string) string {
	name := strings.TrimPrefix(rust, "::")
	if base, _, ok := strings.Cut(name, "<"); ok && (strings.TrimSpace(base) == "DateTime" || strings.TrimSpace(base) == "chrono::DateTime") {
		zone, ok := unwrapGenericType(name, "DateTime")
		if ok {
			switch zone {
			case "Utc", "chrono::Utc", "chrono::offset::Utc":
				return "DateTimeUtc"
			case "Local", "chrono::Local", "chrono::offset::Local":
				return "DateTimeLocal"
			case "FixedOffset", "chrono::FixedOffset", "chrono::offset::FixedOffset":
				return "DateTimeFixedOffset"
			}
		}
	}
	switch kind := tauriWindowName(name); kind {
	case "u32", "ProgressBarStatus", "WebviewUrl", "WindowEffect", "WindowEffectState", "SafePathBuf", "CursorIcon", "UserAttentionType", "Theme", "TitleBarStyle":
		return kind
	}
	switch name {
	case "Path", "PathBuf", "std::path::Path", "std::path::PathBuf":
		return "PathBuf"
	case "Url", "url::Url", "tauri::Url":
		return "Url"
	case "Uuid", "uuid::Uuid":
		return "Uuid"
	case "NaiveDate", "chrono::NaiveDate", "chrono::naive::NaiveDate":
		return "NaiveDate"
	case "NaiveTime", "chrono::NaiveTime", "chrono::naive::NaiveTime":
		return "NaiveTime"
	case "NaiveDateTime", "chrono::NaiveDateTime", "chrono::naive::NaiveDateTime":
		return "NaiveDateTime"
	}
	name = strings.TrimPrefix(strings.TrimPrefix(name, "std::net::"), "core::net::")
	switch name {
	case "IpAddr", "Ipv4Addr", "Ipv6Addr", "SocketAddr", "SocketAddrV4", "SocketAddrV6":
		return name
	}
	return ""
}

// UUID's readable visitor and its parser diagnostics changed at separate
// release boundaries. Bind them once for the whole application.
func uuidVisitor(version string) string {
	v, err := semver.ParseVersion(version)
	if err != nil || v.Major != 1 {
		return "Uuid"
	}
	switch {
	case v.Minor < 20:
		return "UuidBefore120"
	case v.Minor < 23:
		return "Uuid120"
	case v.Minor == 23 && v.Patch < 2:
		return "Uuid1230"
	case v.Minor < 27:
		return "Uuid1232"
	}
	return "Uuid"
}

func (p *normalizedCodegenPlan) stringHint(rust string) string {
	hint := stringScalarHint(rust)
	if hint == "WindowEffect" && len(p.commands) > 0 && p.commands[0].classicEffects {
		return "ClassicWindowEffect"
	}
	if hint == "Uuid" && len(p.commands) > 0 && p.commands[0].uuidHint != "" {
		return p.commands[0].uuidHint
	}
	return hint
}

// Go int, uint and string each cover several Rust types. Preserve integer
// widths and single-character strings for both keys and values. Omit key
// hints when the Go key type alone is sufficient.
func (p *normalizedCodegenPlan) scalarHint(rust, goType string) string {
	// The Go value type can be wrapped in a named map. Unwrap it
	// before looking up aliases and byte-vector visitors.
	for {
		_, params, ok := strings.Cut(goType, "tauricmd.IndexMap[")
		if !ok {
			_, params, ok = strings.Cut(goType, "tauricmd.BTreeMap[")
		}
		if !ok {
			_, params, ok = strings.Cut(goType, "tauricmd.ByteStringMap[")
		}
		if !ok {
			break
		}
		_, value, ok := strings.Cut(params, ",")
		if !ok {
			break
		}
		goType = strings.TrimSpace(strings.TrimSuffix(value, "]"))
	}
	var keys []string
	withKeys := func(value string) string {
		for i := len(keys) - 1; i >= 0; i-- {
			if keys[i] != "" {
				return strings.Join(keys[:i+1], ":") + ":" + value
			}
		}
		return value
	}
	for i := 0; i <= len(p.typeAliases); i++ {
		for {
			rust = stripRustRefAndLifetime(rust)
			if strings.HasPrefix(rust, "[") && len(rust) > 2 && strings.HasSuffix(rust, "]") {
				rust = splitTopLevel(rust[1:len(rust)-1], ';')[0]
				continue
			}
			// Named path and address set elements replace the original Go
			// alias. Recover its visitor from the Rust type before unwrapping.
			if elem, ok := unwrapGenericType(rust, "BTreeSet", "HashSet", "IndexSet"); ok {
				switch hint := p.keyScalarHint(elem); hint {
				case "PathBuf", "IpAddr", "Ipv4Addr", "Ipv6Addr", "SocketAddr", "SocketAddrV4", "SocketAddrV6":
					return withKeys(hint)
				}
			}
			if elem, ok := unwrapGenericType(rust, "Option", "Vec", "VecDeque", "BTreeSet", "HashSet", "IndexSet", "Box", "Arc", "Rc", "Mutex", "RwLock", "Pin", "Cell", "RefCell", "SmallVec", "ThinVec"); ok {
				rust = elem
				continue
			}
			if inside, ok := unwrapGenericType(rust, "HashMap", "BTreeMap", "IndexMap", "FxHashMap", "AHashMap"); ok {
				if parts := splitTopLevel(inside, ','); len(parts) >= 2 {
					keys = append(keys, p.keyScalarHint(parts[0]))
					rust = parts[1]
					continue
				}
			}
			break
		}
		if kind := tauriWindowName(rust); configRecordType(kind) && len(p.commands) > 0 {
			cmd := &p.commands[0]
			version := cmd.windowVersion
			if (kind == "Config" || kind == "BundleConfig") && cmd.configUUIDHint != "" && cmd.configUUIDHint != "Uuid" {
				version += "|" + cmd.configUUIDHint
			}
			return withKeys(version)
		}
		if kind := tauriWindowName(rust); (kind == "Color" || kind == "WindowEffectsConfig") && len(p.commands) > 0 {
			return withKeys(p.commands[0].colorHint)
		}
		if hint := p.stringHint(rust); hint != "" {
			return withKeys(hint)
		}
		if name := nonZeroHint(rust); name != "" {
			return withKeys(name)
		}
		primitive := strings.TrimPrefix(strings.TrimPrefix(rust, "std::primitive::"), "core::primitive::")
		switch primitive {
		case "char", "i8", "i16", "i32", "u8", "u16", "u32", "isize":
			if strings.HasSuffix(goType, "tauricmd.Bytes") {
				return withKeys("")
			}
			return withKeys(primitive)
		}
		for _, set := range []string{"tauricmd.BTreeSet[", "tauricmd.HashSet[", "tauricmd.IndexSet["} {
			if _, elem, ok := strings.Cut(goType, set); ok {
				goType = strings.TrimSuffix(elem, "]")
				break
			}
		}
		if j := strings.LastIndexAny(goType, "]*"); j >= 0 {
			goType = goType[j+1:]
		}
		found := false
		for _, a := range p.typeAliases {
			if a.Name == goType {
				rust, goType = a.RustTarget, a.GoTarget
				found = true
				break
			}
		}
		if !found {
			break
		}
	}
	return withKeys("")
}

func (p *normalizedCodegenPlan) keyScalarHint(rust string) string {
	rust = p.collectionScalar(rust)
	if hint := p.stringHint(rust); hint != "" {
		return hint
	}
	if hint := nonZeroHint(rust); hint != "" {
		return hint
	}
	name := lastRustName(rust)
	switch name {
	case "char", "i8", "i16", "i32", "u8", "u16", "u32", "isize":
		return name
	}
	return ""
}

// Keep chrono's Unix timestamp adapters numeric, including the distinction
// between a missing field and an explicit null for an _option adapter.
func (p *normalizedCodegenPlan) timestampHint(f RustField) string {
	if f.serdeModule == "" {
		return ""
	}
	prefix, unit, found := strings.Cut(f.serdeModule, "::ts_")
	if !found {
		return ""
	}
	unit, optional := strings.CutSuffix(unit, "_option")
	if optional != strings.HasPrefix(f.GoType, "*") {
		return ""
	}
	switch unit {
	case "seconds", "milliseconds", "microseconds", "nanoseconds":
	default:
		return ""
	}
	kind := p.scalarHint(f.RustType, f.GoType)
	switch {
	case prefix == "chrono::serde" && kind == "DateTimeUtc":
		return "ts_" + unit
	case prefix == "chrono::naive::serde" && kind == "NaiveDateTime":
		return "naive_ts_" + unit
	}
	return ""
}

func (p *normalizedCodegenPlan) fieldHint(f RustField) string {
	if f.timestamp != "" {
		return f.timestamp
	}
	return p.scalarHint(f.RustType, f.GoType)
}
