package desktopadapter

import (
	"io/fs"
	"os"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

// Only the static filesystem backs tauri://. A router, development proxy
// or scoped file handler must never become an alternate embedded store.
type staticAssets struct{ provider core.FSAssetProvider }

func (a staticAssets) Get(key tauriutils.AssetKey) ([]byte, bool) {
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

// Gouri's embedded files carry no hashes from tauri-codegen.
func (staticAssets) CspHashes(tauriutils.AssetKey) []tauriutils.CspHash { return nil }

type scopeConfig struct{ config tauriutils.FsScope }

func (s scopeConfig) AllowedPaths() []string          { return s.config.GetAllowedPaths() }
func (s scopeConfig) ForbiddenPaths() []string        { return s.config.GetForbiddenPaths() }
func (s scopeConfig) RequireLiteralLeadingDot() *bool { return s.config.RequireLiteralLeadingDot }

type fileScope struct{ *scope.Scope }

func (fileScope) SafePath(name string) (string, error) {
	p, err := path.NewSafePathBuf(name)
	return p.String(), err
}

type assetFiles struct{}
type assetFile struct{ *os.File }

func (f assetFile) Size() (uint64, error) {
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return uint64(info.Size()), nil
}
func (assetFiles) Open(name string) (protocol.AssetFile, error) {
	f, err := os.Open(name)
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
		parser = path.NewPathResolver(app.Config.Identifier, app.Package.Name)
	}
	s, err := scope.New(parser, scopeConfig{cfg.Scope})
	if err != nil {
		return err
	}
	ctx.AssetProtocol = &protocol.AssetOptions{Scope: fileScope{s}, Mime: assetFiles{}, FS: assetFiles{}}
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
