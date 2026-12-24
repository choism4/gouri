// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"errors"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// Security departure from create_ipc_handler. WebKitGTK does not say which frame sent a message, only
// which page was committed last. ipc.Documents ties the message to its document, see port/ARCHITECTURE.md.
type gtkDocumentSource interface {
	committedGTK(*http.Extensions) (url string, current func() bool)
}

// gtkSender puts what the engine knows about its page into a message, or is nil: on another system, or
// if the key script could run in a subframe. Without a sender the shared rule refuses the message. A
// request over a custom scheme gets none, there the value of the document counts.
func gtkSender(system System, label string, scripts []tauriruntime.InitializationScript) func(*http.Extensions) {
	source, ok := system.(gtkDocumentSource)
	if !ok {
		return nil
	}
	keys := 0
	for _, s := range scripts {
		if s.InvokeKeyScript {
			if !s.ForMainFrameOnly {
				return nil
			}
			keys++
		}
	}
	if keys != 1 {
		return nil
	}
	return func(ext *http.Extensions) {
		if ext == nil {
			return
		}
		if url, current := source.committedGTK(ext); url != "" && current != nil && current() {
			ext.Insert(tauriruntime.CommittedSender{Label: label, URL: url, FrameUnknown: true, TopFrameOnly: true, IsCurrent: current})
		}
	}
}

// WebKitGTK 4.1 defaults to keeping the process across sites, as in wry.
// The property is construct-only. Refuse a different or unknown setting
// before attaching a view to the context.
func checkGTKContext(ctx any) error {
	c, ok := ctx.(interface{ SwapsProcesses() (bool, error) })
	if !ok {
		return errors.New("WebKitGTK process swap setting unavailable")
	}
	swaps, err := c.SwapsProcesses()
	if err != nil {
		return err
	}
	if swaps {
		return errors.New("WebKitGTK cross-site process swap must be disabled")
	}
	return nil
}
