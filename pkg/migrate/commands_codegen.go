package migrate

import (
	"bytes"
	"fmt"
)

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
`)
	for _, cmd := range plan.commands {
		fmt.Fprintf(buf, "target.Bind(%q, func(ctx context.Context, payload json.RawMessage) (any,error) {\n", cmd.Name)
		args := "ctx"
		if len(cmd.Params) > 0 {
			diagnostic := cmd.Name
			if cmd.RenameLiteral != "" {
				diagnostic = cmd.RenameLiteral
			}
			fmt.Fprintf(buf, "in:=tauricmd.NewArgs(%q,payload)\nvar args %s\n", diagnostic, plan.argsStructMap[cmd.GoMethodName])
			for _, p := range cmd.Params {
				fmt.Fprintf(buf, "if err:=in.Decode(%q,%q,&args.%s);err!=nil{return nil,err}\n", p.JSONName, p.RustType, p.GoName)
			}
			args += ",args"
		}
		call := "backend." + cmd.GoMethodName + "(" + args + ")"
		switch cmd.GoReturn {
		case "":
			fmt.Fprintf(buf, "return nil,%s\n", call)
		case "[]byte":
			fmt.Fprintf(buf, "data,err:=%s\nif err!=nil{return nil,err}\nreturn tauricmd.ByteVector(data),nil\n", call)
		default:
			fmt.Fprintf(buf, "return %s\n", call)
		}
		buf.WriteString("})\n")
	}
	buf.WriteString("return nil\n}\n\n")
}
