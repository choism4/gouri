// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build darwin && !ios

package main

import (
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/port/reference/runtime-window/document"
)

type documentRecorder struct{ *recorder }

func (r documentRecorder) Event(name string, data any)            { r.event(name, data) }
func (r documentRecorder) Fact(name string, value any, err error) { r.fact(name, value, err) }
func (r documentRecorder) Cut(next string)                        { r.cut(next) }
func (r documentRecorder) Settle(name string)                     { r.settle(event{name, nil}) }

func init() {
	recordDocument = func(rec *recorder) int32 {
		// Like the other program, which has no feature custom-protocol.
		debug := func(c *tauri.Context) { c.Dev = true }
		return must(document.Run(tauriruntimewry.Type{System: tauriruntimewry.NativeSystem()}, debug, documentRecorder{rec}))
	}
}
