package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"unicode"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// BindMigratedStruct reflects exported methods on receiver onto r via
// r.BindStruct and registers legacy command aliases (for example, Tauri
// snake_case "summarize_project" -> BindStruct lowerCamelCase "summarizeProject")
// so existing frontend invoke(...) calls succeed with zero frontend edits.
func BindMigratedStruct(r *ipc.Router, receiver any, commands []RustCommand) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", ipc.ErrCodeInvalidTarget)
	}
	if err := r.BindStruct(receiver); err != nil {
		return err
	}

	for _, cmd := range commands {
		if cmd.Name == "" {
			continue
		}
		camel := toLowerCamelCase(cmd.GoMethodName)
		if cmd.Name == camel || r.Has(cmd.Name) || !r.Has(camel) {
			continue
		}
		targetCmd := camel
		r.Bind(cmd.Name, func(ctx context.Context, payload json.RawMessage) (any, error) {
			resp := r.Handle(ctx, core.InvokeRequest{
				Cmd:  targetCmd,
				Args: payload,
			})
			if !resp.OK {
				return nil, errors.New(resp.Error)
			}
			return resp.Data, nil
		})
	}
	return nil
}

// CommandAliases returns a map from original Tauri command wire names (such as
// snake_case "summarize_project") to the lowerCamelCase names registered by
// BindStruct (such as "summarizeProject"). Commands whose wire name already
// matches BindStruct's lowerCamelCase name are omitted.
func CommandAliases(commands []RustCommand) map[string]string {
	aliases := make(map[string]string)
	for _, cmd := range commands {
		if cmd.Name == "" || cmd.GoMethodName == "" {
			continue
		}
		camel := toLowerCamelCase(cmd.GoMethodName)
		if cmd.Name != camel {
			aliases[cmd.Name] = camel
		}
	}
	return aliases
}

func toLowerCamelCase(name string) string {
	if name == "" {
		return ""
	}
	runes := []rune(name)
	if !unicode.IsUpper(runes[0]) {
		return name
	}

	out := make([]rune, len(runes))
	copy(out, runes)

	for i := 0; i < len(out); i++ {
		if !unicode.IsUpper(out[i]) {
			break
		}
		if i > 0 && i+1 < len(out) && unicode.IsLower(out[i+1]) {
			break
		}
		out[i] = unicode.ToLower(out[i])
	}
	return string(out)
}
