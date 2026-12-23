// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"crypto/rand"
	"strings"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// Security departure from create_ipc_handler. Neither GTK route identifies
// the initiating frame. Only the engine supplies the last committed URL,
// generation and lifetime. A request URI may already refer to the next page.
type gtkDocumentSource interface {
	committedGTK(*http.Extensions) (url string, generation uint64, current func() bool)
}

// Accessed only on the GTK thread. Only the engine's IsCurrent closure escapes
// to the asynchronous reply, after readiness has been checked at delivery.
type gtkSender struct {
	source       gtkDocumentSource
	label, token string
	ready        uint64
}

func newGTKSender(system System, label string, scripts []tauriruntime.InitializationScript) *gtkSender {
	source, ok := system.(gtkDocumentSource)
	if !ok {
		return nil
	}
	marked := false
	for _, s := range scripts {
		if s.InvokeKeyScript {
			if !s.ForMainFrameOnly || marked || s.Script == "" {
				return nil
			}
			marked = true
		}
	}
	if !marked {
		return nil
	}
	return &gtkSender{source: source, label: label, token: "__TAURI_READY_" + rand.Text() + ":"}
}

// Post only after the key script ran. The random tag is private to this
// view. The echoed address can only veto a stale ready signal, never supply
// an address to the policy. A delayed ready from a previous visit to exactly
// the same URL first delivered after a new commit is indistinguishable.
func (s *gtkSender) script(script tauriruntime.InitializationScript) string {
	if s == nil || !script.InvokeKeyScript {
		return script.Script
	}
	return script.Script + "\n;window.ipc.postMessage('" + s.token + "'+window.location.href);"
}

// receive consumes the private handshake. Other messages still go through
// the shared key and origin checks, even if no sender could be established.
func (s *gtkSender) receive(ext *http.Extensions, body string) bool {
	if s == nil || ext == nil {
		return false
	}
	url, gen, current := s.source.committedGTK(ext)
	valid := gen != 0 && url != "" && current != nil && current()
	if strings.HasPrefix(body, s.token) {
		if valid && body == s.token+url {
			s.ready = gen
		}
		return true
	}
	if valid && gen == s.ready {
		ext.Insert(tauriruntime.CommittedSender{Label: s.label, URL: url, FrameUnknown: true, TopFrameOnly: true, IsCurrent: current})
	}
	return false
}
