// Copyright Gouri contributors
// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ios

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/apple"
	u "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Translated from ConfigValue::from_str in tauri-cli 2.12.6 src/lib.rs. Paths are relative
// to the invoking process, not to the generated Xcode project.
func resolveConfigs(values []string) ([]string, error) {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if strings.HasPrefix(v, "{") {
			if _, err := tauriutils.ParseJSONValue(v, "inline config"); err != nil {
				return nil, errors.New("invalid inline JSON config")
			}
			out = append(out, v)
			continue
		}
		data, e := os.ReadFile(v)
		if e != nil {
			return nil, e
		}
		var value any
		if filepath.Ext(v) == ".toml" {
			value, e = tauriutils.ParseTOMLValue(string(data), v)
		} else {
			value, e = tauriutils.ParseJSON5Value(string(data), v)
			if e != nil && filepath.Ext(v) != ".json5" && json.Valid(data) {
				value, e = json.RawMessage(data), nil
			}
		}
		if e != nil {
			return nil, e
		}
		b, e := json.Marshal(value)
		if e != nil {
			return nil, e
		}
		out = append(out, string(b))
	}
	return out, nil
}

type BuildHook struct {
	Script, Cwd, FrontendDir, PlatformVersion string
}

func (h BuildHook) run(r u.Runner, triple string, debug bool) error {
	if h.Script == "" {
		return nil
	}
	if r == nil || h.PlatformVersion == "" {
		return errors.New("beforeBuildCommand needs a runner and host platform version")
	}
	cwd := h.Cwd
	if cwd == "" {
		cwd = h.FrontendDir
	} else if !filepath.IsAbs(cwd) && h.FrontendDir != "" {
		cwd = filepath.Join(h.FrontendDir, cwd)
	}
	if cwd == "" {
		return errors.New("beforeBuildCommand needs a working directory")
	}
	parts := strings.Split(triple, "-")
	env := map[string]string{"TAURI_ENV_PLATFORM_VERSION": h.PlatformVersion, "TAURI_ENV_TARGET_TRIPLE": triple, "TAURI_ENV_ARCH": parts[0], "TAURI_ENV_PLATFORM": parts[2], "TAURI_ENV_FAMILY": "unix"}
	if debug {
		env["TAURI_ENV_DEBUG"] = "true"
	}
	cmd := u.Cmd(u.AddEnv(env), "sh", "-c", h.Script)
	if runtime.GOOS == "windows" {
		cmd = u.Cmd(u.AddEnv(env), "cmd", "/S", "/C", h.Script)
	}
	cmd.Dir = cwd
	_, err := u.RunCommand(r, cmd)
	return err
}

// readResources reads every resource before anything is written, so that one
// with private material stops the command first.
func readResources(p *signingPolicy, entries []ResourceEntry) ([][]byte, error) {
	contents := make([][]byte, len(entries))
	for i, res := range entries {
		if !filepath.IsLocal(res.TargetRel) {
			return nil, errors.New("invalid iOS resource destination")
		}
		data, err := os.ReadFile(res.SourcePath)
		if err != nil {
			return nil, err
		}
		if err = p.check(res.TargetRel, string(data)); err != nil {
			return nil, err
		}
		contents[i] = data
	}
	return contents, nil
}

func (b *BuiltApplication) lock(dir string) error {
	l, err := lockDir(dir)
	if err != nil {
		return err
	}
	b.locks = append(b.locks, l)
	return nil
}

// lockDir takes <dir>/lock.ios, which dev, run and build share.
func lockDir(dir string) (*os.File, error) {
	if dir == "" {
		return nil, errors.New("missing iOS build directory")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	return lockBuild(filepath.Join(dir, "lock.ios"))
}

// Freeze the lookup results before checking inputs. Both the process and
// caller-provided environments contribute to redaction even when overridden.
func snapshotLookup(lookup func(string) (string, bool), p *signingPolicy) func(string) (string, bool) {
	values := map[string]string{}
	for _, k := range []string{"IOS_CERTIFICATE", "IOS_CERTIFICATE_PASSWORD", "IOS_MOBILE_PROVISION", "APPLE_API_KEY", "APPLE_API_ISSUER", "APPLE_API_KEY_PATH"} {
		if v, ok := lookup(k); ok {
			values[k] = v
			p.observe(k, v)
		}
	}
	return func(k string) (string, bool) { v, ok := values[k]; return v, ok }
}
func (b *BuiltApplication) prepareSigning(ctx context.Context, d BuildDeps, p *signingPolicy, creds *apple.AuthCredentials) (SigningDeps, error) {
	d.SigningDeps.policy = p
	sd := d.SigningDeps.withDefaults()
	if sd.Runner == nil {
		sd.Runner = d.Runner
	}
	sd = sd.protected(ctx, p)
	_, hasCert := sd.EnvLookup("IOS_CERTIFICATE")
	_, hasProfile := sd.EnvLookup("IOS_MOBILE_PROVISION")
	if hasCert || hasProfile || creds != nil {
		s, err := startSigning(sd)
		if err != nil {
			return sd, err
		}
		sd.session = s
		b.session = s
		sd.MkdirTemp = func(_ string, pattern string) (string, error) { return os.MkdirTemp(s.dir, pattern) }
		if creds != nil {
			key, err := os.ReadFile(creds.KeyPath)
			if err != nil {
				return sd, err
			}
			p.add("APPLE_API_KEY_PATH", string(key))
			p.add("APPLE_API_KEY_PATH", strings.TrimSpace(string(key)))
			creds.KeyPath = filepath.Join(s.dir, "AuthKey.p8")
			if err = privateFile(creds.KeyPath, key); err != nil {
				return sd, err
			}
		}
	}
	return sd, nil
}

func (sd SigningDeps) protected(ctx context.Context, p *signingPolicy) SigningDeps {
	sd.policy = p
	sd.LogInfo = p.logger(sd.LogInfo)
	sd.LogWarn = p.logger(sd.LogWarn)
	sd.LogError = p.logger(sd.LogError)
	sd.LogDebug = p.logger(sd.LogDebug)
	sd.cleanup = p.protect(context.Background(), sd.Runner)
	sd.Runner = p.protect(ctx, sd.Runner)
	return sd
}
