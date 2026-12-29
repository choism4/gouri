// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-updater 2.14.1, src/commands.rs.

package tauripluginupdater

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
)

type header = plugincommand.StringPair

// downloadEvent is DownloadEvent.
type downloadEvent struct {
	Event string `json:"event"`
	Data  any    `json:"data,omitempty"`
}

type startedEvent struct {
	ContentLength *uint64 `json:"contentLength"`
}

type progressEvent struct {
	ChunkLength int `json:"chunkLength"`
}

// metadata is Metadata.
type metadata struct {
	RID            resources.ResourceId `json:"rid"`
	CurrentVersion string               `json:"currentVersion"`
	Version        string               `json:"version"`
	Date           *string              `json:"date"`
	Body           *string              `json:"body"`
	RawJSON        any                  `json:"rawJson"`
}

// downloadedBytes is DownloadedBytes.
type downloadedBytes []byte

func (downloadedBytes) ResourceName() string {
	return "tauri_plugin_updater::commands::DownloadedBytes"
}
func (downloadedBytes) Close() {}

func milliseconds(n uint64) *time.Duration {
	// A duration of Go ends after 292 years.
	d := time.Duration(min(n, uint64(1<<63-1)/uint64(time.Millisecond))) * time.Millisecond
	return &d
}

// check is check.
func check(b *UpdaterBuilder, table *resources.ResourceTable, headers *[]header, timeout *uint64, proxy, target *string) (any, error) {
	if headers != nil {
		for _, h := range *headers {
			if err := b.Header(h[0], h[1]); err != nil {
				return nil, err
			}
		}
	}
	if timeout != nil {
		b.timeout = milliseconds(*timeout)
	}
	if proxy != nil {
		if err := b.Proxy(*proxy); err != nil {
			return nil, err
		}
	}
	if target != nil {
		b.target = target
	}
	updater, err := b.Build()
	if err != nil {
		return nil, err
	}
	update, err := updater.Check(context.Background())
	if err != nil {
		return nil, err
	}
	return checkMetadata(b.context.api, table, update), nil
}

// Until 2.7 the guest tested the available flag even for an empty
// response. From 2.7 it tests for null and expects RFC 3339 dates.
func checkMetadata(api updaterAPI, table *resources.ResourceTable, update *Update) any {
	if api.before(7) {
		m := map[string]any{"available": update != nil, "rid": nil, "currentVersion": "", "version": "", "date": nil, "body": nil}
		if !api.before(4) {
			m["rawJson"] = nil
		}
		if update != nil {
			m["rid"] = table.Add(update)
			m["currentVersion"], m["version"], m["body"] = update.CurrentVersion, update.Version, update.Body
			if !api.before(4) {
				m["rawJson"] = update.RawJSON
			}
			if date := update.Date; date != nil {
				// time::OffsetDateTime's Display includes an unpadded hour,
				// at least one decimal digit and offset seconds.
				frac := date.Format(".999999999")
				if frac == "" {
					frac = ".0"
				}
				m["date"] = fmt.Sprintf("%s %d:%s%s %s", date.Format("2006-01-02"), date.Hour(), date.Format("04:05"), frac, date.Format("-07:00:00"))
			}
		}
		return m
	}
	if update == nil {
		return nil
	}
	m := metadata{CurrentVersion: update.CurrentVersion, Version: update.Version, Body: update.Body, RawJSON: update.RawJSON}
	if update.Date != nil {
		date := update.Date.Format(time.RFC3339Nano)
		m.Date = &date
	}
	m.RID = table.Add(update)
	return m
}

// request gives the update of a page with what one command asks for instead.
func (u *Update) request(headers *[]header, timeout *uint64) (*Update, error) {
	update := *u
	if headers != nil {
		update.headers = http.Header{}
		for _, h := range *headers {
			name, value, err := u.context.api.parseHeader(h[0], h[1])
			if err != nil {
				return nil, err
			}
			update.headers.Add(name, value)
		}
	}
	if timeout != nil {
		update.timeout = milliseconds(*timeout)
	}
	return &update, nil
}

// sendTo gives the events of a download to the page, which may be gone.
func sendTo(onEvent ipc.Channel) (onChunk func(int, *uint64), onDownloadFinish func()) {
	first := true
	return func(length int, contentLength *uint64) {
			if first {
				first = false
				_ = onEvent.SendValue(downloadEvent{"Started", startedEvent{contentLength}})
			}
			_ = onEvent.SendValue(downloadEvent{"Progress", progressEvent{length}})
		}, func() {
			_ = onEvent.SendValue(downloadEvent{Event: "Finished"})
		}
}

// download is download.
func download(table *resources.ResourceTable, rid resources.ResourceId, onEvent ipc.Channel, headers *[]header, timeout *uint64) (any, error) {
	update, err := resources.Get[*Update](table, rid)
	if err != nil {
		return nil, err
	}
	if update, err = update.request(headers, timeout); err != nil {
		return nil, err
	}
	onChunk, onDownloadFinish := sendTo(onEvent)
	data, err := update.Download(context.Background(), onChunk, onDownloadFinish)
	if err != nil {
		return nil, err
	}
	return table.Add(downloadedBytes(data)), nil
}

// install is install.
func install(table *resources.ResourceTable, updateRID, bytesRID resources.ResourceId, restartAfterInstall *bool) (any, error) {
	stored, err := resources.Get[*Update](table, updateRID)
	if err != nil {
		return nil, err
	}
	data, err := resources.Get[downloadedBytes](table, bytesRID)
	if err != nil {
		return nil, err
	}
	update := *stored
	if restartAfterInstall != nil {
		update.context.restartAfterInstall = *restartAfterInstall
	}
	if err := update.Install(data); err != nil {
		return nil, err
	}
	_ = table.Close(bytesRID)
	return nil, nil
}

// downloadAndInstall is download_and_install.
func downloadAndInstall(table *resources.ResourceTable, rid resources.ResourceId, onEvent ipc.Channel, headers *[]header, timeout *uint64, restartAfterInstall *bool) (any, error) {
	update, err := resources.Get[*Update](table, rid)
	if err != nil {
		return nil, err
	}
	if update, err = update.request(headers, timeout); err != nil {
		return nil, err
	}
	if restartAfterInstall != nil {
		update.context.restartAfterInstall = *restartAfterInstall
	}
	onChunk, onDownloadFinish := sendTo(onEvent)
	return nil, update.DownloadAndInstall(context.Background(), onChunk, onDownloadFinish)
}

// arguments reads the arguments of a command. It keeps the first error, as the others are not read upstream.
type arguments struct {
	message *ipc.InvokeMessage
	err     *ipc.InvokeError
}

func (a *arguments) item(key string) ipc.CommandItem {
	return ipc.CommandItem{Name: a.message.Command(), Key: key, Message: a.message}
}

func argument[T any](a *arguments, key string) (value T) {
	if a.err == nil {
		a.err = ipc.CommandArgFromJSON(a.item(key), &value)
	}
	return value
}

func (a *arguments) channel(key string) (c ipc.Channel) {
	if a.err == nil {
		c, a.err = ipc.ChannelFromCommand(a.item(key))
	}
	return c
}

// extendAPI is tauri::generate_handler![check, download, install, download_and_install].
func extendAPI(api updaterAPI, builder func() (*UpdaterBuilder, error), i ipc.Invoke) bool {
	var run func(a *arguments, table *resources.ResourceTable) func() (any, error)
	switch i.Message.Command() {
	case "check":
		run = func(a *arguments, table *resources.ResourceTable) func() (any, error) {
			headers, timeout := argument[*[]header](a, "headers"), argument[*uint64](a, "timeout")
			proxy, target := argument[*string](a, "proxy"), argument[*string](a, "target")
			var allow *bool
			if !api.before(8) && api.before(12) {
				allow = argument[*bool](a, "allowDowngrades")
			}
			return func() (any, error) {
				b, err := builder()
				if err != nil {
					return nil, err
				}
				if allow != nil && *allow {
					b.VersionComparator(func(current Version, release *RemoteRelease) bool { return release.Version != current })
				}
				return check(b, table, headers, timeout, proxy, target)
			}
		}
	case "download":
		run = func(a *arguments, table *resources.ResourceTable) func() (any, error) {
			rid, onEvent := argument[resources.ResourceId](a, "rid"), a.channel("onEvent")
			headers, timeout := argument[*[]header](a, "headers"), argument[*uint64](a, "timeout")
			return func() (any, error) {
				defer onEvent.Close()
				return download(table, rid, onEvent, headers, timeout)
			}
		}
	case "install":
		run = func(a *arguments, table *resources.ResourceTable) func() (any, error) {
			update, bytes := argument[resources.ResourceId](a, "updateRid"), argument[resources.ResourceId](a, "bytesRid")
			var restart *bool
			if !api.before(11) {
				restart = argument[*bool](a, "restartAfterInstall")
			}
			return func() (any, error) { return install(table, update, bytes, restart) }
		}
	case "download_and_install":
		run = func(a *arguments, table *resources.ResourceTable) func() (any, error) {
			rid, onEvent := argument[resources.ResourceId](a, "rid"), a.channel("onEvent")
			headers, timeout := argument[*[]header](a, "headers"), argument[*uint64](a, "timeout")
			var restart *bool
			if !api.before(11) {
				restart = argument[*bool](a, "restartAfterInstall")
			}
			return func() (any, error) {
				defer onEvent.Close()
				return downloadAndInstall(table, rid, onEvent, headers, timeout, restart)
			}
		}
	default:
		return false
	}
	i.Resolver.RespondAsyncSerialized(func() (ipc.InvokeResponseBody, *ipc.InvokeError) {
		var table *resources.ResourceTable
		if manager, ok := i.Message.Webview().(interface {
			ResourcesTable() *resources.ResourceTable
		}); ok {
			table = manager.ResourcesTable()
		}
		a := &arguments{message: &i.Message}
		command := run(a, table)
		if a.err != nil {
			return ipc.InvokeResponseBody{}, a.err
		}
		result, err := command()
		if err == nil {
			var body ipc.InvokeResponseBody
			if body, err = ipc.MarshalIpcResponse(result); err == nil {
				return body, nil
			}
		}
		e := ipc.InvokeErrorFromString(err.Error())
		return ipc.InvokeResponseBody{}, &e
	})
	return true
}
