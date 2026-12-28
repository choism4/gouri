//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"context"
	"encoding/json"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauripluginupdater"
	"github.com/choism4/gouri/pkg/core"
)

// Updater is tauri-plugin-updater. Its settings are in plugins.updater of gouri.conf.json.
func Updater(opts ...UpdaterOption) Plugin {
	return plugin(tauripluginupdater.Init(collect(opts).configure))
}

func (o updaterOptions) configure(b *tauripluginupdater.UpdaterBuilder) error {
	if o.target != nil {
		b.Target(*o.target)
	}
	if o.key != nil {
		b.Pubkey(*o.key)
	}
	if o.endpoints != nil {
		if err := b.Endpoints(o.endpoints...); err != nil {
			return err
		}
	}
	for _, h := range o.headers {
		if err := b.Header(h[0], h[1]); err != nil {
			return err
		}
	}
	if o.timeout != nil {
		b.Timeout(*o.timeout)
	}
	if o.proxy != nil {
		if err := b.Proxy(*o.proxy); err != nil {
			return err
		}
	}
	if o.noProxy {
		b.NoProxy()
	}
	if o.wanted != nil {
		b.VersionComparator(func(current tauripluginupdater.Version, r *tauripluginupdater.RemoteRelease) bool {
			offer := UpdateOffer{Version: r.Version.String()}
			if r.Notes != nil {
				offer.Notes = *r.Notes
			}
			if r.PubDate != nil {
				offer.Date = *r.PubDate
			}
			return o.wanted(current.String(), offer)
		})
	}
	b.InstallerArgs(o.installerArgs...)
	if o.noZip {
		b.NoZip()
	}
	if o.noRestart {
		b.RestartAfterInstall(false)
	}
	if o.beforeExit != nil {
		b.OnBeforeExit(o.beforeExit)
	}
	if o.executable != nil {
		b.ExecutablePath(*o.executable)
	}
	if o.transport != nil {
		b.ConfigureClient(o.transport)
	}
	return nil
}

func updater(app core.App, opts []UpdaterOption) (*tauripluginupdater.Updater, error) {
	_, handle, err := find[tauripluginupdater.State](app, "updater")
	if err != nil {
		return nil, err
	}
	b, err := tauripluginupdater.NewUpdaterBuilder(handle)
	if err != nil {
		return nil, err
	}
	if err := collect(opts).configure(b); err != nil {
		return nil, err
	}
	return b.Build()
}

// CheckUpdate asks the server for an update with the plugin Updater. It returns nil if there is none.
func CheckUpdate(ctx context.Context, app core.App, opts ...UpdaterOption) (*Update, error) {
	u, err := updater(app, opts)
	if err != nil {
		return nil, err
	}
	return found(u.Check(ctx))
}

// RestoreUpdate makes an update of an Update.RawJSON that the application has kept, without a request. It returns nil if
// the application has that version by now. The answer is not signed, so the signature of the package has to name the
// version, as gouri build does it.
func RestoreUpdate(app core.App, rawJSON []byte, opts ...UpdaterOption) (*Update, error) {
	u, err := updater(app, opts)
	if err != nil {
		return nil, err
	}
	return found(u.RestoreUpdate(rawJSON))
}

func found(u *tauripluginupdater.Update, err error) (*Update, error) {
	if err != nil || u == nil {
		return nil, err
	}
	raw, err := serdejson.Marshal(u.RawJSON)
	if err != nil {
		return nil, err
	}
	out := &Update{Version: u.Version, CurrentVersion: u.CurrentVersion, DownloadURL: u.DownloadURL.String(), Signature: u.Signature, RawJSON: json.RawMessage(raw), update: u}
	if u.Body != nil {
		out.Notes = *u.Body
	}
	if u.Date != nil {
		out.Date = *u.Date
	}
	return out, nil
}

// UpdatePlatform is the name of this platform in the answer of a server, for example "windows-x86_64".
func UpdatePlatform() string { return tauripluginupdater.Target() }
