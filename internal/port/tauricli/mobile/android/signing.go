// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package android

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// Keep every spelling even when a later environment overrides an earlier one.
type signingPolicy struct {
	values []string
	host   map[string]string
}

func environment(entries []string) map[string]string {
	env := make(map[string]string)
	for _, entry := range entries {
		if k, v, ok := strings.Cut(entry, "="); ok && k != "" {
			env[k] = v
		}
	}
	return env
}

func crossVariable(k string) bool {
	switch strings.ToUpper(k) {
	case "GOOS", "GOARCH", "CC", "CGO_ENABLED", "CGO_LDFLAGS":
		return true
	}
	return false
}

func newSigningPolicy(deps BuildDeps) signingPolicy {
	process := os.Environ()
	host := deps.Environ
	if host == nil {
		host = process
	}
	p := signingPolicy{host: environment(DeleteCodegenVars(host))}
	unique := map[string]bool{}
	add := func(v string) {
		if v == "" {
			return
		}
		unique[v] = true
		encoded, _ := json.Marshal(v)
		unique[string(encoded[1:len(encoded)-1])] = true
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(v)
		unique[b.String()[1:b.Len()-2]] = true
		q := strconv.Quote(v)
		unique[q[1:len(q)-1]] = true
	}
	for _, entries := range [][]string{process, deps.Environ} {
		for _, entry := range entries {
			k, v, ok := strings.Cut(entry, "=")
			if ok && IsSigningSecretKey(k) {
				add(v)
			}
		}
	}
	for k, v := range deps.SigningEnv {
		if !crossVariable(k) {
			add(v)
		}
	}
	for v := range unique {
		p.values = append(p.values, v)
	}
	sort.Slice(p.values, func(i, j int) bool { return len(p.values[i]) > len(p.values[j]) })
	return p
}

func (p signingPolicy) contains(s string) bool {
	for _, v := range p.values {
		if strings.Contains(s, v) {
			return true
		}
	}
	return false
}

func (p signingPolicy) redact(s string) string {
	for _, v := range p.values {
		s = strings.ReplaceAll(s, v, "<redacted>")
	}
	if p.contains(s) {
		return ""
	}
	return s
}

func (p signingPolicy) clean(err error) error {
	if err == nil {
		return nil
	}
	if msg := err.Error(); p.contains(msg) {
		clean := errors.New(p.redact(msg))
		// Keep cancellation observable without retaining a sensitive error chain.
		for _, sentinel := range []error{context.Canceled, context.DeadlineExceeded} {
			if errors.Is(err, sentinel) {
				return errors.Join(clean, sentinel)
			}
		}
		return clean
	}
	return err
}

func (p signingPolicy) logger(fn func(string)) func(string) {
	return func(s string) {
		if fn != nil {
			fn(p.redact(s))
		}
	}
}

func (p signingPolicy) checkArgs(args ...string) error {
	for _, arg := range args {
		if p.contains(arg) {
			return errors.New("refusing signing secret in command arguments")
		}
	}
	return nil
}

func (p signingPolicy) checkFile(name string, b []byte) error {
	if p.contains(name) || p.contains(string(b)) {
		return errors.New("refusing signing secret in generated file")
	}
	return nil
}

// Inspect decoded members too, so alternate JSON escapes cannot mask a match.
func (p signingPolicy) checkJSON(b []byte) error {
	if p.contains(string(b)) {
		return errors.New("refusing signing secret in JSON")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	for {
		token, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if v, ok := token.(string); ok && p.contains(v) {
			return errors.New("refusing signing secret in JSON string")
		}
	}
}

func (p signingPolicy) protect(deps BuildDeps, gradle bool) util.Runner {
	return util.NewRunnerFunc(func(cmd util.Command) (util.CommandOutput, error) {
		// No Android build stage uses a pipeline. Never pass an unchecked child.
		if cmd.PipeTo != nil {
			return util.CommandOutput{}, errors.New("unexpected pipeline in Android build")
		}
		if err := p.checkArgs(cmd.Dir); err != nil {
			return util.CommandOutput{}, err
		}
		if err := p.checkArgs(cmd.Argv()...); err != nil {
			return util.CommandOutput{}, err
		}
		env := make(map[string]string)
		for k, v := range p.host {
			if crossVariable(k) || strings.EqualFold(k, "TAURI_ENV_DEBUG") {
				continue
			}
			if !gradle && (IsSigningSecretKey(k) || p.contains(v)) {
				continue
			}
			env[k] = v
		}
		for k, v := range cmd.Env {
			if gradle && crossVariable(k) {
				continue
			}
			if !gradle && (IsSigningSecretKey(k) || p.contains(v)) {
				return util.CommandOutput{}, errors.New("refusing signing secret in tool environment")
			}
			env[k] = v
		}
		cmd.Env, cmd.ReplaceEnv = env, true
		cmd.InheritStdio = false
		cmd.Stdout, cmd.Stderr = util.Capture, util.Capture
		out, err := util.RunCommand(deps.Runner, cmd)
		if len(out.Stdout) > 0 {
			deps.Info(string(out.Stdout))
		}
		if len(out.Stderr) > 0 {
			deps.Error(string(out.Stderr))
		}
		// Never expose a runner error chain carrying raw output or command.Env.
		if err != nil {
			return util.CommandOutput{}, errors.New(p.redact(err.Error()))
		}
		return out, nil
	})
}

func SanitizeEnvForLog(env map[string]string) map[string]string {
	secrets := make(map[string]string)
	out := make(map[string]string, len(env))
	for k, v := range env {
		if IsSigningSecretKey(k) && v != "" {
			secrets[k] = v
		}
	}
	p := newSigningPolicy(BuildDeps{SigningEnv: secrets})
	for k, v := range env {
		out[k] = p.redact(v)
	}
	return out
}

func RedactSecrets(msg string, secrets map[string]string) string {
	return newSigningPolicy(BuildDeps{SigningEnv: secrets}).redact(msg)
}
func ValidateNoSigningSecretsInArgs(args []string, secrets map[string]string) error {
	p := newSigningPolicy(BuildDeps{SigningEnv: secrets})
	return p.clean(p.checkArgs(args...))
}
func ValidateNoSigningSecretsInFile(name string, content []byte, secrets map[string]string) error {
	p := newSigningPolicy(BuildDeps{SigningEnv: secrets})
	return p.clean(p.checkFile(name, content))
}

func (p signingPolicy) callbacks(deps BuildDeps) BuildDeps {
	if deps.Info == nil {
		deps.Info = func(s string) { _, _ = os.Stdout.WriteString(s) }
	}
	if deps.Error == nil {
		deps.Error = func(s string) { _, _ = os.Stderr.WriteString(s) }
	}
	deps.Info = p.logger(deps.Info)
	deps.Warn = p.logger(deps.Warn)
	deps.Error = p.logger(deps.Error)
	return deps
}

// checkInputs checks structured callback inputs before any side effects.
// Check CliOptions.Vars separately because their native wire encoding is numeric.
func (p signingPolicy) checkInputs(inputs ...any) error {
	if len(p.values) == 0 {
		return nil
	}
	b, err := json.Marshal(inputs)
	if err != nil {
		return err
	}
	return p.checkJSON(b)
}
