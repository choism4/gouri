package desktopadapter

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/port/httprange"
	"github.com/choism4/gouri/internal/port/tauri"
	tauripath "github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/html2"
	"github.com/choism4/gouri/internal/scopedfile"
	"github.com/choism4/gouri/pkg/core"
)

// Only the static filesystem backs tauri://. A router, development proxy
// or scoped file handler must never become an alternate embedded store.
type staticAssets struct {
	provider core.FSAssetProvider
	policy   *pagePolicy // nil if the pages stay as they are
}

// pagePolicy does at run time what tauri-codegen does when it embeds the pages: map_core_assets and
// CspHashes::add_if_applicable.
type pagePolicy struct {
	disabled tauriutils.DisabledCspModificationKind
	once     sync.Once
	scripts  []tauriutils.CspHash
}

// newPagePolicy needs the setting. Tauri does without it what it does with false, but an application that has always been
// one of Gouri may rely on a policy that stays as it is written.
func newPagePolicy(app Application) *pagePolicy {
	c := app.Config.App.Security
	d := c.DangerousDisableAssetCspModification
	if !app.PolicyOfTauri || c.Csp == nil || !d.CanModify("script-src") && !d.CanModify("style-src") {
		return nil
	}
	return &pagePolicy{disabled: d}
}

func scriptHash(script []byte) tauriutils.CspHash {
	sum := sha256.Sum256(html2.NormalizeScriptForCSP(script))
	return tauriutils.CspHash{Kind: tauriutils.CspHashScript, Value: "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"}
}

// page is the page with places for the numbers, and the hashes of the scripts in it.
func (p *pagePolicy) page(data []byte) ([]byte, []tauriutils.CspHash) {
	doc, err := html2.ParseDoc(html2.FromUTF8Lossy(data))
	if err != nil {
		return data, nil
	}
	html2.InjectNonceToken(doc, p.disabled.CanModify("script-src"), p.disabled.CanModify("style-src"))
	var hashes []tauriutils.CspHash
	if p.disabled.CanModify("script-src") {
		for _, script := range html2.SelectScriptTextsNotEmpty(doc) {
			hashes = append(hashes, scriptHash([]byte(script)))
		}
	}
	return html2.SerializeDoc(doc), hashes
}

func (a staticAssets) Get(key tauriutils.AssetKey) ([]byte, bool) {
	data, ok := a.read(key)
	if ok && a.policy != nil && path.Ext(key.String()) == ".html" {
		data, _ = a.policy.page(data)
	}
	return data, ok
}

func (a staticAssets) read(key tauriutils.AssetKey) ([]byte, bool) {
	name := strings.TrimPrefix(key.String(), "/")
	if !fs.ValidPath(name) {
		return nil, false
	}
	// Require an exact entry so a public SPA fallback cannot shadow
	// Tauri's extension and directory candidates. Let the provider decide
	// whether to serve the file, even if its filesystem can open it.
	info, err := fs.Stat(a.provider.FS(), name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	data, _, err := a.provider.ServeAsset(name)
	return data, err == nil
}
func (a staticAssets) Iter() (entries []tauriutils.AssetEntry) {
	// The Assets interface has no error channel. Omit unreadable entries.
	_ = fs.WalkDir(a.provider.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			k := tauriutils.NewAssetKey(name)
			if data, ok := a.Get(k); ok {
				entries = append(entries, tauriutils.AssetEntry{Key: k.String(), Data: data})
			}
		}
		return nil
	})
	return
}

// CspHashes has the hashes of all script files, and of the scripts in the page.
func (a staticAssets) CspHashes(key tauriutils.AssetKey) []tauriutils.CspHash {
	if a.policy == nil {
		return nil
	}
	a.policy.once.Do(func() {
		if !a.policy.disabled.CanModify("script-src") {
			return
		}
		_ = fs.WalkDir(a.provider.FS(), ".", func(name string, d fs.DirEntry, err error) error {
			if ext := path.Ext(name); err == nil && d.Type().IsRegular() && (ext == ".js" || ext == ".mjs") {
				if data, ok := a.read(tauriutils.NewAssetKey(name)); ok {
					a.policy.scripts = append(a.policy.scripts, scriptHash(data))
				}
			}
			return nil
		})
		slices.SortFunc(a.policy.scripts, func(a, b tauriutils.CspHash) int { return strings.Compare(a.Value, b.Value) })
	})
	hashes := slices.Clone(a.policy.scripts)
	if data, ok := a.read(key); ok && path.Ext(key.String()) == ".html" {
		_, own := a.policy.page(data)
		hashes = append(hashes, own...)
	}
	return hashes
}

type scopeConfig struct{ config tauriutils.FsScope }

func (s scopeConfig) AllowedPaths() []string          { return s.config.GetAllowedPaths() }
func (s scopeConfig) ForbiddenPaths() []string        { return s.config.GetForbiddenPaths() }
func (s scopeConfig) RequireLiteralLeadingDot() *bool { return s.config.RequireLiteralLeadingDot }

type fileScope struct{ *scope.Scope }

// FsScope is for the plugin persisted-scope.
func (s fileScope) FsScope() *scope.Scope { return s.Scope }

func (fileScope) SafePath(name string) (string, error) {
	p, err := tauripath.NewSafePathBuf(name)
	return p.String(), err
}

// ResolveAllowedPath resolves symlinks and verifies both the requested path and
// its resolved target against the scope, so pkg/protocol.AssetHandler opens
// the file through internal/scopedfile without following swapped symlinks.
func (s fileScope) ResolveAllowedPath(name string) (string, bool) {
	if s.Scope == nil || !filepath.IsAbs(name) {
		return "", false
	}
	if !s.IsAllowed(name) {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// Preserve 404 for missing files inside an allowed directory.
			if parent, perr := filepath.EvalSymlinks(filepath.Dir(name)); perr == nil {
				candidate := filepath.Join(parent, filepath.Base(name))
				if s.IsAllowed(candidate) {
					return candidate, true
				}
			}
		}
		return "", false
	}
	abs, err := filepath.Abs(resolved)
	if err != nil || !s.IsAllowed(abs) {
		return "", false
	}
	return abs, true
}

type assetFiles struct{ scope *scope.Scope }
type assetFile struct{ *os.File }

func (f assetFile) Size() (uint64, error) {
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return uint64(info.Size()), nil
}
func (a assetFiles) Open(name string) (protocol.AssetFile, error) {
	resolved, err := filepath.EvalSymlinks(name)
	if err != nil {
		return nil, err
	}
	if a.scope != nil && !a.scope.IsAllowed(resolved) {
		return nil, fs.ErrPermission
	}
	f, err := scopedfile.Open(resolved, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		info, e := f.Stat()
		if e != nil || info.IsDir() {
			f.Close()
			if e != nil {
				return nil, e
			}
			return nil, fs.ErrPermission
		}
	}
	return assetFile{f}, nil
}
func (assetFiles) Parse(data []byte, name string) string { return tauriutils.ParseMimeType(data, name) }

func configureFiles(ctx *tauri.Context, app Application, parser scope.PathParser) error {
	cfg := app.Config.App.Security.AssetProtocol
	if !cfg.Enable {
		return nil
	}
	if parser == nil {
		parser = tauri.ConfiguredPathResolver(&app.Config, app.Package.Name)
	}
	s, err := scope.New(parser, scopeConfig{cfg.Scope})
	if err != nil {
		return err
	}
	files := assetFiles{scope: s}
	opts := protocol.AssetOptions{Scope: fileScope{s}, Mime: files, FS: files}
	opts = opts.WithTauriVersion(app.TauriCrateVersion)
	opts.Ranges = httprange.ForVersion(app.TauriDependencies["tauri/http-range"])
	ctx.AssetProtocol = &opts
	previous := ctx.AllowDrop
	ctx.AllowDrop = func(name string, directory, recursive bool) {
		if directory {
			_ = s.AllowDirectory(name, recursive)
		} else {
			_ = s.AllowFile(name)
		}
		if previous != nil {
			previous(name, directory, recursive)
		}
	}
	return nil
}
