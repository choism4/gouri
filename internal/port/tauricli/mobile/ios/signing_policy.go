// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ios

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	u "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

// Like the Android policy, keep every spelling, even when an injected
// environment overrides process values. Only the signing tool sees private
// input. Its output is data for the caller, never a diagnostic stream.
type signingPolicy struct {
	values []string
	names  map[string]string
	host   map[string]string
}

func signingKey(k string) bool {
	switch strings.ToUpper(k) {
	case "APPLE_CERTIFICATE", "APPLE_CERTIFICATE_PASSWORD", "KEYCHAIN_PASSWORD", "APPLE_API_PRIVATE_KEY", "IOS_CERTIFICATE", "IOS_CERTIFICATE_PASSWORD", "IOS_MOBILE_PROVISION", "APPLE_API_KEY_PATH", "APPLE_API_KEY", "APPLE_API_ISSUER", "TAURI_SIGNING_PRIVATE_KEY", "TAURI_SIGNING_PRIVATE_KEY_PASSWORD":
		return true
	}
	return false
}
func (p *signingPolicy) add(name, s string) {
	if s == "" {
		return
	}
	b, _ := json.Marshal(s)
	q := strconv.Quote(s)
	var raw bytes.Buffer
	enc := json.NewEncoder(&raw)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	for _, value := range []string{base64.StdEncoding.EncodeToString([]byte(s)), s, string(b[1 : len(b)-1]), q[1 : len(q)-1], raw.String()[1 : raw.Len()-2]} {
		if _, exists := p.names[value]; !exists {
			p.names[value] = name
			p.values = append(p.values, value)
		}
	}
	sort.Slice(p.values, func(i, j int) bool { return len(p.values[i]) > len(p.values[j]) })
}

func (p *signingPolicy) observe(k, v string) {
	switch strings.ToUpper(k) {
	case "APPLE_CERTIFICATE", "IOS_CERTIFICATE":
		compact := strings.Join(strings.Fields(v), "")
		p.add(k, compact)
		if b, e := base64.StdEncoding.DecodeString(compact); e == nil {
			p.add(k, string(b))
		}
	case "APPLE_API_KEY", "APPLE_API_ISSUER", "APPLE_API_KEY_PATH", "IOS_MOBILE_PROVISION":
		return // Public metadata and paths do not identify private key material.
	default:
		if !signingKey(k) {
			return
		}
	}
	p.add(k, v)
}
func newSigningPolicy(d BuildDeps) *signingPolicy {
	p := &signingPolicy{names: map[string]string{}, host: map[string]string{}}
	process := os.Environ()
	host := d.Environ
	if host == nil {
		host = process
	}
	for _, entry := range host {
		if k, v, ok := strings.Cut(entry, "="); ok {
			p.host[k] = v
		}
	}
	for _, entries := range [][]string{process, d.Environ} {
		for _, entry := range entries {
			if k, v, ok := strings.Cut(entry, "="); ok {
				p.observe(k, v)
			}
		}
	}
	if d.Env != nil {
		for k, v := range d.Env.ExplicitEnv() {
			p.observe(k, v)
		}
	}
	for _, lookup := range []func(string) (string, bool){d.EnvLookup, d.SigningDeps.EnvLookup} {
		if lookup != nil {
			for _, k := range []string{"APPLE_CERTIFICATE", "APPLE_CERTIFICATE_PASSWORD", "KEYCHAIN_PASSWORD", "APPLE_API_PRIVATE_KEY", "TAURI_SIGNING_PRIVATE_KEY", "TAURI_SIGNING_PRIVATE_KEY_PASSWORD"} {
				if v, ok := lookup(k); ok {
					p.observe(k, v)
				}
			}
		}
	}
	delete(p.host, "TAURI_ENV_DEBUG")
	return p
}

func (p *signingPolicy) contains(s string) bool {
	for _, v := range p.values {
		if strings.Contains(s, v) {
			return true
		}
	}
	return false
}
func (p *signingPolicy) redact(s string) string {
	for _, v := range p.values {
		s = strings.ReplaceAll(s, v, "<redacted>")
	}
	if p.contains(s) {
		return ""
	}
	return s
}
func (p *signingPolicy) clean(e error) error {
	if e == nil {
		return nil
	}
	if p.contains(e.Error()) {
		return errors.New(p.redact(e.Error()))
	}
	return e
}

func (p *signingPolicy) check(destination string, ss ...string) error {
	for _, s := range ss {
		for _, value := range p.values {
			if strings.Contains(s, value) {
				return fmt.Errorf("refusing private material from %s in %s", p.names[value], p.redact(destination))
			}
		}
	}
	return nil
}

func (p *signingPolicy) checkJSON(destination string, obj any) error {
	if len(p.values) == 0 {
		return nil
	}
	b, e := json.Marshal(obj)
	if e != nil {
		return e
	}
	if err := p.check(destination, string(b)); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	for {
		v, e := dec.Token()
		if e == io.EOF {
			return nil
		}
		if e != nil {
			return e
		}
		if s, ok := v.(string); ok {
			if err := p.check(destination, s); err != nil {
				return err
			}
		}
	}
}
func (p *signingPolicy) logger(fn func(string)) func(string) {
	return func(s string) { fn(p.redact(s)) }
}
func (p *signingPolicy) environment(extra map[string]string, replace bool) map[string]string {
	env := map[string]string{}
	host := p.host
	if replace {
		host = nil
	}
	for _, source := range []map[string]string{host, extra} {
		for k, v := range source {
			if signingKey(k) {
				delete(env, k)
				continue
			}
			env[k] = v
		}
	}
	return env
}
func (p *signingPolicy) optionsEnv() []string {
	var result []string
	for k, v := range p.environment(nil, false) {
		if !mobile.IsSecretEnvVar(k) {
			result = append(result, k+"="+v)
		}
	}
	return result
}

// publishedEnv is the environment for the options server: the public variables
// of the host, then those the command has set for itself. Secret names are left out.
func (p *signingPolicy) publishedEnv(scoped map[string]string) ([]string, error) {
	environ := p.optionsEnv()
	// A path component or heap setting can happen to contain a password.
	// Refuse a verbatim copy in published options, without rewriting the
	// environment of a hook or a build tool.
	for key, v := range mobile.EnvVars(environ) {
		if _, ok := p.names[v]; ok {
			return nil, p.check("cli-options-server.json variable "+key, v)
		}
	}
	for key, v := range scoped {
		if signingKey(key) || mobile.IsSecretEnvVar(key) {
			continue
		}
		if err := p.check("cli-options-server.json variable "+key, v); err != nil {
			return nil, err
		}
		environ = append(environ, key+"="+v)
	}
	return environ, nil
}

func (p *signingPolicy) protect(ctx context.Context, runner u.Runner) u.Runner {
	if runner == nil {
		return nil
	}
	return u.NewRunnerFunc(func(c u.Command) (u.CommandOutput, error) {
		childCtx := ctx
		if c.Program == "security" {
			var cancel context.CancelFunc
			childCtx, cancel = context.WithTimeout(ctx, time.Minute)
			defer cancel()
		}
		if e := ctx.Err(); e != nil {
			return u.CommandOutput{}, e
		}
		if c.PipeTo != nil || c.Detach {
			return u.CommandOutput{}, errors.New("unexpected pipeline or detached iOS child")
		}
		if err := p.check("command line for "+c.Program, append(c.Argv(), c.Dir)...); err != nil {
			return u.CommandOutput{}, err
		}
		c.Env = p.environment(c.Env, c.ReplaceEnv)
		c.ReplaceEnv = true
		c.InheritStdio = false
		c.Stdout, c.Stderr = u.Capture, u.Capture
		var out u.CommandOutput
		var err error
		switch v := runner.(type) {
		case u.Host, *u.Host:
			if c.Program == "security" || c.Program == "codesign" {
				c.Program = "/usr/bin/" + c.Program
			}
			out, err = runHost(childCtx, c)
		case interface {
			RunContext(context.Context, u.Command) (u.CommandOutput, error)
		}:
			out, err = v.RunContext(childCtx, c)
		default:
			out, err = runner.Run(c)
		}
		if e := childCtx.Err(); e != nil {
			return u.CommandOutput{}, e
		}
		if err != nil || out.ExitCode != 0 && !c.Unchecked {
			// ExitError retains Input, Env, argv and both streams. Do not wrap it.
			if out.ExitCode != 0 {
				return u.CommandOutput{ExitCode: out.ExitCode}, fmt.Errorf("%s exited with status %d", c.Program, out.ExitCode)
			}
			return u.CommandOutput{}, errors.New(p.redact(err.Error()))
		}
		return out, nil
	})
}

// security.c split_line handles a single quoted argument with backslash
// escapes. Send exactly one command followed by EOF so its status survives.
// This is the security tool's own line protocol, never a shell command.
func securityInput(args []string) ([]byte, error) {
	var line strings.Builder
	for i, arg := range args {
		if strings.ContainsAny(arg, "\x00\r\n") {
			return nil, errors.New("invalid line in signing input")
		}
		if i > 0 {
			line.WriteByte(' ')
		}
		line.WriteByte('"')
		line.WriteString(strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(arg))
		line.WriteByte('"')
	}
	if len(args) > 32 || line.Len() > 4094 {
		return nil, errors.New("signing command exceeds security input limits")
	}
	line.WriteByte('\n')
	return []byte(line.String()), nil
}
