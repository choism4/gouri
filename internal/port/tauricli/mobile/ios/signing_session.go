// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ios

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	u "github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// Serialize the user's search-list changes across projects. Only the owner
// of the OS lock may recover a previous interrupted session.
type signingSession struct {
	lock          *os.File
	dir, profiles string
	cleanup       u.Runner
	original      *keychainState
}

func privateFile(name string, data []byte) error {
	_, err := writePrivateFile(name, data)
	return err
}

// Snapshot identity on the open handle. On Windows an Lstat result can
// lazily reopen the path after another file has taken its place.
func writePrivateFile(name string, data []byte) (info os.FileInfo, err error) {
	f, e := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return nil, e
	}
	_, e = f.Write(data)
	if e == nil {
		e = f.Sync()
	}
	if e == nil {
		info, e = f.Stat()
	}
	e = errors.Join(e, f.Close())
	if e != nil {
		e = errors.Join(e, os.Remove(name))
	}
	return info, e
}

func startSigning(d SigningDeps) (*signingSession, error) {
	home, e := d.HomeDir()
	if e != nil || home == "" {
		return nil, errors.New("missing signing home")
	}
	base := filepath.Join(home, "Library", "Application Support", "Gouri", "ios-signing")
	if e = os.MkdirAll(base, 0700); e != nil {
		return nil, e
	}
	info, e := os.Lstat(base)
	if e != nil || !info.IsDir() {
		return nil, errors.New("invalid signing directory")
	}
	l, e := lockBuild(filepath.Join(base, "lock"))
	if e != nil {
		return nil, e
	}
	s := &signingSession{lock: l, dir: filepath.Join(base, "active"), profiles: filepath.Join(home, "Library", "MobileDevice", "Provisioning Profiles"), cleanup: d.cleanup}
	if e = s.recover(d); e == nil {
		e = os.Mkdir(s.dir, 0700)
	}
	if e != nil {
		return nil, errors.Join(e, unlockBuild(l))
	}
	return s, nil
}

// The journal holds only the original ordered list and default. Filenames
// are derived locally. Never delete a replacement profile owned by the user.
type keychainState struct {
	List    []string
	Default string
}

func (s *signingSession) recover(d SigningDeps) error {
	info, e := os.Lstat(s.dir)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	if !info.IsDir() {
		return errors.New("invalid signing session directory")
	}
	entries, e := os.ReadDir(s.dir)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	d.Runner = s.cleanup
	// Failure to restore one identity must not leave other private inputs
	// installed. Keep failed journals and their keychains for the next run.
	var errs []error
	for _, entry := range entries {
		if err := s.recoverEntry(d, entry); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return os.RemoveAll(s.dir)
}

func (s *signingSession) recoverEntry(d SigningDeps, entry os.DirEntry) error {
	name := entry.Name()
	if entry.Type()&os.ModeSymlink != 0 {
		return errors.New("unexpected link in signing session")
	}
	file := filepath.Join(s.dir, name)
	switch {
	case strings.HasSuffix(name, ".keychain-db.state"):
		raw, e := os.ReadFile(file)
		if e != nil {
			return e
		}
		k := Keychain{path: strings.TrimSuffix(file, ".state"), hasPath: true, deps: d, stateFile: file}
		if e = json.Unmarshal(raw, &k.previous); e != nil {
			return e
		}
		if k.previous.Default == "" {
			return errors.New("missing saved default keychain")
		}
		return k.Close()
	case strings.HasSuffix(name, ".mobileprovision"):
		path := filepath.Join(s.profiles, name)
		a, e := entry.Info()
		if e != nil {
			return e
		}
		b, e := os.Lstat(path)
		if e == nil && os.SameFile(a, b) {
			e = os.Remove(path)
		}
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return e
		}
		return os.Remove(file)
	case name == "AuthKey.p8", strings.HasPrefix(name, "tauri-ios-"), strings.HasPrefix(name, "tauri-export-options-"):
		return os.RemoveAll(file)
	}
	return nil
}

func keychainPaths(raw []byte) ([]string, error) {
	var paths []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(line) < 3 || line[0] != '"' || line[len(line)-1] != '"' {
			return nil, errors.New("invalid keychain response")
		}
		paths = append(paths, line[1:len(line)-1])
	}
	return paths, nil
}

// checkKeychainJournal checks only the external keychain paths written to the
// recovery journal (both raw and JSON-encoded forms), never our generated
// random keychain name, fixed suffix, or JSON field names.
func checkKeychainJournal(policy *signingPolicy, state keychainState, session *signingSession) error {
	target := &state
	if session != nil && session.original != nil {
		target = session.original
	}
	checkPath := func(path string) error {
		if err := policy.check("keychain recovery journal", path); err != nil {
			return err
		}
		encoded, err := json.Marshal(path)
		if err != nil {
			return err
		}
		return policy.check("keychain recovery journal", string(encoded[1:len(encoded)-1]))
	}
	for _, path := range target.List {
		if err := checkPath(path); err != nil {
			return err
		}
	}
	return checkPath(target.Default)
}

func snapshotKeychains(d SigningDeps) (keychainState, error) {
	var state keychainState
	for _, op := range []string{"list-keychain", "default-keychain"} {
		out, e := runSecurityCommand(d, []string{op, "-d", "user"}, op)
		if e != nil {
			return state, e
		}
		// security can skip one entry and still exit successfully. Never
		// publish or restore a list if the visitor emitted diagnostics.
		if len(out.Stderr) != 0 {
			return state, errors.New("incomplete keychain snapshot: " + op + " reported a diagnostic")
		}
		paths, e := keychainPaths(out.Stdout)
		if e != nil {
			return state, e
		}
		if op == "list-keychain" {
			state.List = paths
		} else if len(paths) == 1 {
			state.Default = paths[0]
		} else {
			return state, errors.New("cannot determine default keychain")
		}
	}
	return state, nil
}
func (k *Keychain) restore() error {
	d := k.deps
	if d.cleanup != nil {
		d.Runner = d.cleanup
	}
	run := func(args ...string) error { _, e := runSecurityCommand(d, args, args[0]); return e }
	// Even a partially successful create can change the default.
	var deletion error
	if !k.deleted {
		if _, e := os.Lstat(k.path); k.created || e == nil {
			deletion = run("delete-keychain", k.path)
		}
		k.deleted = deletion == nil
	}
	def := run("default-keychain", "-d", "user", "-s", k.previous.Default)
	list := run(append([]string{"list-keychain", "-d", "user", "-s"}, k.previous.List...)...)
	if e := errors.Join(deletion, def, list); e != nil {
		return e
	}
	actual, e := snapshotKeychains(d)
	if e != nil {
		return e
	}
	if actual.Default != k.previous.Default || !slices.Equal(actual.List, k.previous.List) {
		return errors.New("could not verify restored keychain search list and default")
	}
	if k.stateFile != "" {
		return os.Remove(k.stateFile)
	}
	return nil
}
