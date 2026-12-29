package migrate

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// ProjectLinkName identifies a Go backend built alongside its Tauri sources.
// It is build metadata, deliberately outside the embedded config glob.
const ProjectLinkName = "gouri.tauri.json"

type projectLink struct {
	Root      string            `json:"projectRoot"`
	Source    string            `json:"tauriDir"`
	Generated map[string]string `json:"generated"`
}

func fingerprint(data []byte) string {
	// A checkout with autocrlf is not a local edit.
	return fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))))
}

func writeProjectLink(root, src, dir string, res ProjectConfigResult, caps []string) (string, error) {
	if !res.Config.App.TauriWindowDefaults || !checkRelSubpath(root, dir) || !checkRelSubpath(root, src) || src == dir {
		return "", nil
	}
	name := filepath.Join(dir, ProjectLinkName)
	var prev projectLink
	if info, err := os.Lstat(name); err == nil {
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("refusing to overwrite %s", name)
		}
		data, err := os.ReadFile(name)
		if err != nil || json.Unmarshal(data, &prev) != nil || prev.Generated[core.ConfigFileName] == "" {
			return "", fmt.Errorf("refusing to overwrite unrelated %s", name)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	rootPath, err := filepath.Rel(dir, root)
	if err != nil {
		return "", err
	}
	srcPath, err := filepath.Rel(root, src)
	if err != nil {
		return "", err
	}
	base := map[string]string{core.ConfigFileName: fingerprint(res.ConfigJSON)}
	// A second migration may have lost an overlay in the original
	// project. The old generated copy is still a generated file.
	for _, platform := range tauriPlatforms {
		key := core.PlatformConfigFileName(platform)
		if digest := prev.Generated[key]; digest != "" && fileExists(filepath.Join(dir, key)) {
			base[key] = digest
		}
	}
	for file, b := range res.PlatformOverlays {
		base[file] = fingerprint(b)
	}
	for _, file := range caps {
		if filepath.Base(file) == capabilitiesKeepFile {
			continue
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return "", err
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		base[filepath.ToSlash(rel)] = fingerprint(b)
	}
	data, err := json.MarshalIndent(projectLink{filepath.ToSlash(rootPath), filepath.ToSlash(srcPath), base}, "", "  ")
	if err != nil {
		return "", err
	}
	return name, os.WriteFile(name, append(data, '\n'), 0644)
}

// LinkedProject is the complete set of translated config and capability
// inputs for one build. File names use slash separators relative to the Go
// project.
type LinkedProject struct {
	Files map[string][]byte
	// CLIOverride is the translated merge patch for the embedded config.
	// TauriConfig is the composed, untranslated patch for TAURI_CONFIG.
	CLIOverride []byte
	TauriConfig []byte
}

func readProjectLink(dir string) (*projectLink, error) {
	name := filepath.Join(dir, ProjectLinkName)
	info, err := os.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular file at %s", name)
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	var link projectLink
	if err = json.Unmarshal(data, &link); err != nil {
		return nil, fmt.Errorf("%s: %w", ProjectLinkName, err)
	}
	if link.Root == "" || link.Generated[core.ConfigFileName] == "" || !fs.ValidPath(link.Source) || !filepath.IsLocal(filepath.FromSlash(link.Source)) {
		return nil, fmt.Errorf("invalid %s", ProjectLinkName)
	}
	root := filepath.Join(dir, filepath.FromSlash(link.Root))
	if !checkRelSubpath(root, dir) {
		return nil, fmt.Errorf("invalid project root in %s", ProjectLinkName)
	}
	src := filepath.Join(root, filepath.FromSlash(link.Source))
	link.Root, link.Source = root, src
	return &link, nil
}

// LoadLinkedProject translates a linked Tauri project without regenerating
// the backend or writing to either project. The overrides are Tauri JSON
// merge patches for goos. A standalone build returns nil.
func LoadLinkedProject(dir, goos string, overrides [][]byte) (*LinkedProject, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	link, err := readProjectLink(dir)
	if err != nil || link == nil {
		return nil, err
	}
	root, src := link.Root, link.Source
	cli, err := newTargetOverride(goos, overrides)
	if err != nil {
		return nil, err
	}
	opts := ProjectConfigOptions{SrcTauriDir: src, OutputDir: dir, ProjectRoot: root, FrontendDir: resolveFrontendDir(root, src)}
	res, err := translateProjectConfig(opts, loadCargoMember(root, src), cli)
	if err != nil {
		return nil, fmt.Errorf("%s: read linked project %s (remove the link file to build from the standalone copies): %w", ProjectLinkName, src, err)
	}
	configs, err := configByPlatform(res)
	if err != nil {
		return nil, err
	}
	if cli != nil {
		configs[core.PlatformConfigFileName(goos)] = cli.effective
	}
	p, err := link.resolveFiles(dir, res, configs, false)
	if err != nil {
		return nil, err
	}
	if cli != nil {
		p.CLIOverride = cli.delta
		p.TauriConfig = cli.config.source
	}
	return p, nil
}

// Check the same three versions as build before touching any migration
// output. A build can use a local edit in memory. Regenerating the copies
// would erase that edit and turn it into a different permissions baseline.
func checkLinkedOutput(dir, root, src string, res ProjectConfigResult, configs map[string]core.Config) error {
	link, err := readProjectLink(dir)
	if err != nil || link == nil {
		return err
	}
	if !sameDirectory(link.Root, root) || !sameDirectory(link.Source, src) {
		return fmt.Errorf("%s links to a different Tauri project, choose an empty --out directory", filepath.Join(dir, ProjectLinkName))
	}
	_, err = link.resolveFiles(dir, res, configs, true)
	return err
}

func sameDirectory(a, b string) bool {
	if a == b {
		return true
	}
	first, err1 := os.Stat(a)
	second, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(first, second)
}

func (link *projectLink) resolveFiles(dir string, res ProjectConfigResult, configs map[string]core.Config, writing bool) (*LinkedProject, error) {
	src := link.Source
	caps, _, err := sourceCapabilityFiles(src, needsJSON5Capabilities(src, configs))
	if err != nil {
		return nil, err
	}
	p := &LinkedProject{Files: map[string][]byte{core.ConfigFileName: res.ConfigJSON}}
	for name, data := range res.PlatformOverlays {
		p.Files[name] = data
	}
	for _, cap := range caps {
		if !fs.ValidPath(cap.name) || !ipc.IsCapabilityFile(cap.name) || strings.Contains(cap.name, "\\") {
			return nil, fmt.Errorf("invalid capability path %q", cap.name)
		}
		p.Files["capabilities/"+cap.name] = cap.data
	}
	// Use only recognized files found in the project. Never take a build
	// replacement path from the link's hash table.
	local, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer local.Close()
	names := map[string]bool{core.ConfigFileName: true}
	for _, platform := range tauriPlatforms {
		names[core.PlatformConfigFileName(platform)] = true
	}
	for name := range p.Files {
		names[name] = true
	}
	err = fs.WalkDir(local.FS(), "capabilities", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			if name == "capabilities" && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !d.IsDir() && ipc.IsCapabilityFile(name) {
			names[name] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for name := range names {
		b, err := fs.ReadFile(local.FS(), name)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		generated := link.Generated[name]
		source, hasSource := p.Files[name]
		var srcHash, localHash string
		if hasSource {
			srcHash = fingerprint(source)
		}
		if err == nil {
			localHash = fingerprint(b)
		}
		switch {
		case srcHash == localHash, localHash == generated:
			// The local copy agrees or only the original changed.
			continue
		case srcHash == generated:
			if writing {
				return nil, fmt.Errorf("%s has local changes in the Go backend, reconcile them or migrate to an empty --out directory", name)
			}
			if err == nil {
				p.Files[name] = b
			} else {
				delete(p.Files, name)
			}
		default:
			return nil, fmt.Errorf("%s changed both in the Go backend and in %s; reconcile the edits before building or migrating", name, src)
		}
	}
	if _, ok := p.Files[core.ConfigFileName]; !ok {
		return nil, fmt.Errorf("%s was removed from the Go backend", core.ConfigFileName)
	}
	return p, nil
}

// LinkedInputFiles lists the Tauri inputs for the development watcher.
// Re-evaluate the globs so additions and removals trigger a build. No
// recursive scan of the Rust target or frontend output is necessary.
func LinkedInputFiles(dir string) ([]string, error) {
	link, err := readProjectLink(dir)
	if err != nil || link == nil {
		return nil, err
	}
	src := link.Source
	files := []string{filepath.Join(src, "build.rs"), filepath.Join(link.Root, "package.json")}
	for d := src; checkRelSubpath(link.Root, d); d = filepath.Dir(d) {
		files = append(files, filepath.Join(d, "Cargo.toml"), filepath.Join(d, "Cargo.lock"))
		if d == link.Root {
			break
		}
	}
	if file, err := findTauriConfigFile(src); err == nil {
		files = append(files, file)
	}
	for _, platform := range tauriPlatforms {
		if file := findTauriPlatformConfigFile(src, platform); file != "" {
			files = append(files, file)
		}
	}
	for _, folder := range []string{"capabilities", "permissions"} {
		accept := ipc.IsCapabilityFile
		if folder == "permissions" {
			accept = permissionFilename
		}
		pattern, custom, err := buildACLPattern(src, folder+"_path_pattern")
		if err != nil {
			continue
		} // Keep watching build.rs while it is being edited.
		if custom {
			matches, err := matchBuildGlob(src, pattern, accept, false)
			if err != nil {
				continue
			}
			for _, m := range matches {
				files = append(files, filepath.Join(src, filepath.FromSlash(m.source)))
			}
			if folder == "capabilities" {
				continue
			}
			folder = "permissions/autogenerated"
		}
		base := filepath.Join(src, folder)
		names, _, err := capabilityFileNames(base)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			if accept(name) {
				files = append(files, filepath.Join(base, filepath.FromSlash(name)))
			}
		}
	}
	return files, nil
}
