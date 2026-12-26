//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauripluginclipboardmanager"
	"github.com/choism4/gouri/internal/port/tauriplugindialog"
	"github.com/choism4/gouri/internal/port/tauripluginfs"
	"github.com/choism4/gouri/internal/port/tauripluginnotification"
	"github.com/choism4/gouri/internal/port/tauripluginopener"
	"github.com/choism4/gouri/internal/port/tauripluginos"
	"github.com/choism4/gouri/internal/port/tauripluginprocess"
	"github.com/choism4/gouri/internal/port/tauripluginshell"
	"github.com/choism4/gouri/internal/port/tauripluginsingleinstance"
	"github.com/choism4/gouri/internal/port/tauripluginstore"
	"github.com/choism4/gouri/internal/port/tauripluginupdater"
	"github.com/choism4/gouri/internal/port/tauripluginwindowstate"
)

func plugin(p *tauri.Plugin) Plugin { return Plugin{Name: p.Name, Port: p} }

// ClipboardManager is tauri-plugin-clipboard-manager: text, HTML, images and secrets on the clipboard of the system.
func ClipboardManager() Plugin { return plugin(tauripluginclipboardmanager.Init()) }

// Dialog is tauri-plugin-dialog: file dialogs and messages of the system. It also makes window.alert and window.confirm
// of the pages use them, as in Tauri.
func Dialog() Plugin { return plugin(tauriplugindialog.Init()) }

// FS is tauri-plugin-fs: a page works with the files that the capabilities name, and with those that the person chose in a
// dialog of Dialog or dropped on a window. Its settings are in plugins.fs of gouri.conf.json.
func FS() Plugin { return plugin(tauripluginfs.Init()) }

// Notification is tauri-plugin-notification. It also gives the pages window.Notification.
func Notification() Plugin { return plugin(tauripluginnotification.Init()) }

// Opener is tauri-plugin-opener: it opens addresses and files with the programs of the system.
func Opener(opts ...OpenerOption) Plugin {
	return plugin(tauripluginopener.NewBuilder().OpenJSLinksOnClick(!collect(opts).keepLinks).Build())
}

// OS is tauri-plugin-os: a page can ask for the system, its version, the language and the name of the computer.
func OS() Plugin { return plugin(tauripluginos.Init()) }

// Process is tauri-plugin-process: a page can end or restart the application.
func Process() Plugin { return plugin(tauripluginprocess.Init()) }

// Shell is tauri-plugin-shell: a page can run the programs that the capabilities name.
func Shell() Plugin { return plugin(tauripluginshell.Init()) }

// SingleInstance is tauri-plugin-single-instance. When the application is started again, the second process gives its
// arguments and folder to started of the first one and ends. As in Tauri, add it before the other plugins. started does
// not run on the main thread, and it does not bring a window forward by itself.
func SingleInstance(started func(args []string, cwd string), opts ...SingleInstanceOption) Plugin {
	b := tauripluginsingleinstance.NewBuilder()
	if started != nil {
		b.Callback(func(_ *tauri.AppHandle, args []string, cwd string) { started(args, cwd) })
	}
	if id := collect(opts).dbusID; id != "" {
		b.DBusID(id)
	}
	return plugin(b.Build())
}

// Store is tauri-plugin-store: a page keeps values in files of the application's data folder.
func Store() Plugin { return plugin(tauripluginstore.NewBuilder().Build()) }

// Updater is tauri-plugin-updater. Its settings are in plugins.updater of gouri.conf.json.
func Updater() Plugin { return plugin(tauripluginupdater.Init()) }

// WindowState is tauri-plugin-window-state: each window opens where it was, and as large, when the application ended.
func WindowState(opts ...WindowStateOption) Plugin {
	o := collect(opts)
	b := tauripluginwindowstate.NewBuilder().WithFilename(o.filename).WithDenylist(o.denied) // no name is the default one
	if o.flags != nil {
		b.WithStateFlags(tauripluginwindowstate.StateFlags(*o.flags))
	}
	if o.filter != nil {
		b.WithFilter(o.filter)
	}
	if o.mapLabel != nil {
		b.MapLabel(o.mapLabel)
	}
	for _, label := range o.skipped {
		b.SkipInitialState(label)
	}
	return plugin(b.Build())
}
