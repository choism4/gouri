package tauriplugin

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// Update is an update that CheckUpdate has found.
type Update struct {
	Version, CurrentVersion string
	// Notes is empty and Date the zero time if the server did not give them.
	Notes       string
	Date        time.Time
	DownloadURL string
	Signature   string
	// RawJSON is the whole answer of the server. Keep it with the package to install it later with RestoreUpdate.
	RawJSON json.RawMessage

	update foundUpdate
}

type foundUpdate interface {
	Download(ctx context.Context, onChunk func(length int, contentLength *uint64), onFinish func()) ([]byte, error)
	Verify(data []byte) error
	Install(data []byte) error
}

// Download returns the package after a check of its signature. progress may be nil. It gets the bytes received so far and
// the size of the package, which is 0 if the server does not say it.
func (u *Update) Download(ctx context.Context, progress func(received, size uint64)) ([]byte, error) {
	var received uint64
	return u.update.Download(ctx, func(length int, size *uint64) {
		received += uint64(length)
		if progress == nil {
			return
		}
		if size == nil {
			size = new(uint64)
		}
		progress(received, *size)
	}, func() {})
}

// Verify checks the signature of a package that Download has returned, for example after it was kept in a file.
func (u *Update) Verify(data []byte) error { return u.update.Verify(data) }

// Install checks the signature and installs the package. On Windows it starts the installer and ends the application. On
// macOS and Linux the new version runs when the application starts again.
func (u *Update) Install(data []byte) error { return u.update.Install(data) }

// UpdateOffer is what a server offers, for UpdateIf.
type UpdateOffer struct {
	Version string
	Notes   string
	Date    time.Time
}

// UpdaterOption is an option of Updater, where it counts for each check, also for those of the pages, or of CheckUpdate and
// RestoreUpdate.
type UpdaterOption func(*updaterOptions)

type updaterOptions struct {
	target, key, proxy, executable *string
	endpoints, installerArgs       []string
	headers                        [][2]string
	timeout                        *time.Duration
	noProxy, noRestart, noZip      bool
	wanted                         func(current string, offer UpdateOffer) bool
	transport                      func(*http.Transport)
	beforeExit                     func()
}

// UpdateTarget replaces the name of the platform in the address and in the answer of the server, for example
// "darwin-universal".
func UpdateTarget(name string) UpdaterOption { return func(o *updaterOptions) { o.target = &name } }

// UpdateKey replaces plugins.updater.pubkey of the configuration, which still has to be there.
func UpdateKey(publicKey string) UpdaterOption {
	return func(o *updaterOptions) { o.key = &publicKey }
}

// UpdateEndpoints replaces the addresses of the configuration. The first one that answers with a release counts.
func UpdateEndpoints(urls ...string) UpdaterOption {
	return func(o *updaterOptions) { o.endpoints = urls }
}

// UpdateHeader adds a header to the requests for the release and for the package.
func UpdateHeader(name, value string) UpdaterOption {
	return func(o *updaterOptions) { o.headers = append(o.headers, [2]string{name, value}) }
}

// UpdateTimeout limits the time of a check. The context of Download limits a download.
func UpdateTimeout(d time.Duration) UpdaterOption { return func(o *updaterOptions) { o.timeout = &d } }

// UpdateProxy replaces the proxy of the system and of the environment.
func UpdateProxy(url string) UpdaterOption { return func(o *updaterOptions) { o.proxy = &url } }

// UpdateWithoutProxy uses no proxy, also if the system has one.
func UpdateWithoutProxy() UpdaterOption { return func(o *updaterOptions) { o.noProxy = true } }

// UpdateIf decides whether a release is an update. Without it a later version is one.
func UpdateIf(wanted func(current string, offer UpdateOffer) bool) UpdaterOption {
	return func(o *updaterOptions) { o.wanted = wanted }
}

// UpdateInstallerArgs adds arguments for the installer of Windows.
func UpdateInstallerArgs(args ...string) UpdaterOption {
	return func(o *updaterOptions) { o.installerArgs = append(o.installerArgs, args...) }
}

// UpdateWithoutZip disables ZIP installers on Windows and compressed
// AppImages on Linux. macOS application bundles still use tar.gz.
func UpdateWithoutZip() UpdaterOption { return func(o *updaterOptions) { o.noZip = true } }

// UpdateWithoutRestart leaves the application closed after an update on Windows.
func UpdateWithoutRestart() UpdaterOption { return func(o *updaterOptions) { o.noRestart = true } }

// BeforeUpdateExit is called on Windows before the installer ends the application, in the place of the clean end that
// Updater does itself.
func BeforeUpdateExit(fn func()) UpdaterOption { return func(o *updaterOptions) { o.beforeExit = fn } }

// UpdateExecutable names the program that is replaced, for one that does not run from its installed place.
func UpdateExecutable(path string) UpdaterOption {
	return func(o *updaterOptions) { o.executable = &path }
}

// UpdateTransport changes the client of the requests, for example its certificates. The proxy is that of UpdateProxy.
func UpdateTransport(fn func(*http.Transport)) UpdaterOption {
	return func(o *updaterOptions) { o.transport = fn }
}
