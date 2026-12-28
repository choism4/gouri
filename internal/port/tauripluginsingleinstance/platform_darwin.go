//go:build darwin && !ios

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-single-instance 2.5.5, src/platform_impl/macos.rs.

package tauripluginsingleinstance

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"syscall"

	"github.com/choism4/gouri/internal/port/tauri"
)

type macOSInstanceLock struct {
	socketPath string
	listener   net.Listener
}

func (l *macOSInstanceLock) ResourceName() string { return "single-instance-lock" }

func (l *macOSInstanceLock) Close() {
	if l.listener != nil {
		_ = l.listener.Close()
	}
	socketCleanup(l.socketPath)
}

func socketPath(identifier string) string {
	id := strings.NewReplacer(".", "_", "-", "_").Replace(identifier)
	// Use /tmp as socket path must be shorter than 100 chars.
	return "/tmp/" + id + "_si.sock"
}

func socketCleanup(p string) {
	_ = os.Remove(p)
}

func notifySingleton(sockPath string) error {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	return notifySingletonWithData(sockPath, os.Args, cwd)
}

func notifySingletonWithData(sockPath string, args []string, cwd string) error {
	conn, err := net.Dial("unix", sockPath)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	payload := cwd + "\x00\x00" + strings.Join(args, "\x00")
	_, err = io.WriteString(conn, payload)
	return err
}

func decodeMacOSPayload(raw string) (args []string, cwd string) {
	cwd, argStr, ok := strings.Cut(raw, "\x00\x00")
	if !ok {
		return []string{""}, ""
	}
	return strings.Split(argStr, "\x00"), cwd
}

func isNotFoundOrRefused(err error) bool {
	return errors.Is(err, os.ErrNotExist) ||
		errors.Is(err, syscall.ENOENT) ||
		errors.Is(err, syscall.ECONNREFUSED)
}

func platformInit(cb Callback, options instanceOptions) *tauri.Plugin {
	return &tauri.Plugin{
		Name: "single-instance",
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			sock := socketPath(app.Config().Identifier + options.suffix(app))
			err := notifySingleton(sock)
			if err == nil {
				os.Exit(0)
			}
			if isNotFoundOrRefused(err) {
				socketCleanup(sock)
				ln, listenErr := net.Listen("unix", sock)
				if listenErr != nil {
					slog.Error("single_instance failed to listen to other processes - launching normally", "error", listenErr)
					return nil
				}
				manageInstanceLock(app, &macOSInstanceLock{socketPath: sock, listener: ln})
				go listenForOtherInstances(ln, app, cb)
			} else {
				slog.Debug("single_instance failed to notify - launching normally", "error", err)
			}
			return nil
		},
	}
}

func listenForOtherInstances(ln net.Listener, app *tauri.AppHandle, cb Callback) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			slog.Debug("single_instance failed to be notified", "error", err)
			continue
		}
		data, err := io.ReadAll(conn)
		_ = conn.Close()
		if err != nil {
			slog.Debug("single_instance failed to be notified", "error", err)
			continue
		}
		args, cwd := decodeMacOSPayload(string(data))
		cb(app, args, cwd)
	}
}
