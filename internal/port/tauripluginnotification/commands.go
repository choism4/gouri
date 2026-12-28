// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/commands.rs.

package tauripluginnotification

import (
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

type activeID struct {
	ID int32 `json:"id"`
}

func (a *activeID) UnmarshalJSON(data []byte) error { return decodeStruct(data, "ActiveId", a) }

func (n *Notification) extendAPI() tauri.InvokeHandler {
	return func(i ipc.Invoke) bool {
		cmd := i.Message.Command()
		switch cmd {
		case "is_permission_granted", "request_permission", "notify":
		case "register_action_types", "remove_active", "register_listener", "remove_listener":
			if n.basicCommands {
				return false
			}
		default:
			return false
		}
		// register_listener and remove_listener are sync fn in upstream commands.rs.
		if cmd == "register_listener" || cmd == "remove_listener" {
			n.handleSyncCommand(cmd, i)
			return true
		}
		i.Resolver.RespondAsyncSerialized(func() (ipc.InvokeResponseBody, *ipc.InvokeError) {
			return n.handleAsyncCommand(cmd, i)
		})
		return true
	}
}

func (n *Notification) handleAsyncCommand(cmd string, i ipc.Invoke) (ipc.InvokeResponseBody, *ipc.InvokeError) {
	item := ipc.CommandItem{Name: cmd, Message: &i.Message}
	arg := func(key string, dst any) *ipc.InvokeError {
		item.Key = key
		return ipc.CommandArgFromJSON(item, dst)
	}
	fail := func(err error) (ipc.InvokeResponseBody, *ipc.InvokeError) {
		e := ipc.InvokeErrorFromString(err.Error())
		return ipc.InvokeResponseBody{}, &e
	}
	okVal := func(v any) (ipc.InvokeResponseBody, *ipc.InvokeError) {
		b, err := ipc.MarshalIpcResponse(v)
		if err != nil {
			return fail(err)
		}
		return b, nil
	}

	switch cmd {
	case "is_permission_granted":
		state, err := n.PermissionState()
		if err != nil {
			return fail(err)
		}
		switch state {
		case PermissionStateGranted:
			t := true
			return okVal(&t)
		case PermissionStateDenied:
			f := false
			return okVal(&f)
		default:
			return okVal(nil)
		}

	case "request_permission":
		state, err := n.RequestPermission()
		if err != nil {
			return fail(err)
		}
		return okVal(state)

	case "notify":
		var options NotificationData
		var target any = &options
		if n.beforeChronometer {
			target = (*originalNotificationData)(&options)
		}
		if err := arg("options", target); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		b := n.Builder()
		b.data = options
		if err := b.Show(); err != nil {
			return fail(err)
		}
		return okVal(nil)

	case "register_action_types":
		var types []ActionType
		if err := arg("types", &types); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		if err := n.RegisterActionTypes(types); err != nil {
			return fail(err)
		}
		return okVal(nil)

	case "remove_active":
		var notifications *[]activeID
		if err := arg("notifications", &notifications); err != nil {
			return ipc.InvokeResponseBody{}, err
		}
		if notifications != nil {
			ids := make([]int32, 0, len(*notifications))
			for _, a := range *notifications {
				ids = append(ids, a.ID)
			}
			if err := n.RemoveActive(ids); err != nil {
				return fail(err)
			}
		} else {
			if err := n.RemoveAllActive(); err != nil {
				return fail(err)
			}
		}
		return okVal(nil)
	}
	return okVal(nil)
}

func (n *Notification) handleSyncCommand(cmd string, i ipc.Invoke) {
	item := ipc.CommandItem{Name: cmd, Message: &i.Message}
	arg := func(key string, dst any) *ipc.InvokeError {
		item.Key = key
		return ipc.CommandArgFromJSON(item, dst)
	}

	switch cmd {
	case "register_listener":
		var event string
		if err := arg("event", &event); err != nil {
			i.Resolver.Reject(*err)
			return
		}
		item.Key = "handler"
		ch, err := ipc.ChannelFromCommand(item)
		if err != nil {
			i.Resolver.Reject(*err)
			return
		}
		wvLabel, winLabel := "", ""
		if w, ok := i.Message.Webview().(*tauri.Webview); ok && w != nil {
			wvLabel = w.Label()
			winLabel = w.WindowLabel()
		}
		n.registerListener(event, ch, wvLabel, winLabel)
		body, merr := ipc.MarshalIpcResponse(nil)
		if merr != nil {
			i.Resolver.Reject(ipc.InvokeErrorFromString(merr.Error()))
			return
		}
		i.Resolver.Resolve(body)

	case "remove_listener":
		var event string
		if err := arg("event", &event); err != nil {
			i.Resolver.Reject(*err)
			return
		}
		var channelID uint32
		if err := arg("channelId", &channelID); err != nil {
			i.Resolver.Reject(*err)
			return
		}
		n.removeListener(event, channelID)
		body, merr := ipc.MarshalIpcResponse(nil)
		if merr != nil {
			i.Resolver.Reject(ipc.InvokeErrorFromString(merr.Error()))
			return
		}
		i.Resolver.Resolve(body)
	}
}
