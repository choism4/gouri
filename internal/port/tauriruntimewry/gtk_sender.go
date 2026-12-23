// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/serdejson"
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
	document     string
	used         map[string]bool
}

const gtkReadyMarker = "__GOURI_GTK_READY_PREFIX__"

func newGTKSender(system System, label string, scripts []tauriruntime.InitializationScript) *gtkSender {
	source, ok := system.(gtkDocumentSource)
	if !ok {
		return nil
	}
	marked := false
	for _, s := range scripts {
		if s.InvokeKeyScript {
			if !s.ForMainFrameOnly || marked || strings.Count(s.Script, gtkReadyMarker) != 1 {
				return nil
			}
			marked = true
		}
	}
	if !marked {
		return nil
	}
	var prefix [16]byte
	rand.Read(prefix[:])
	return &gtkSender{source: source, label: label, token: hex.EncodeToString(prefix[:]), used: make(map[string]bool)}
}

// The marked script generates a fresh document value inside its closure.
// The private prefix identifies a ready message for this view. The URL
// can veto readiness but cannot supply an address to the policy.
func (s *gtkSender) script(script tauriruntime.InitializationScript) string {
	if s == nil || !script.InvokeKeyScript {
		return script.Script
	}
	return strings.Replace(script.Script, gtkReadyMarker, s.token, 1)
}

func validDocument(value string) bool {
	if len(value) != 32 {
		return false
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Only the first matching ready signal can bind a generation. WebKitGTK
// cannot identify a first-ever delivery of an unseen ready for the exact
// same URL. Values already accepted never bind again, including on Back.
func (s *gtkSender) receive(ext *http.Extensions, body string) bool {
	if s == nil {
		return false
	}
	if ready, ok := strings.CutPrefix(body, s.token); ok {
		if ext != nil {
			url, gen, current := s.source.committedGTK(ext)
			doc, href, split := strings.Cut(ready, ":")
			if split && validDocument(doc) && gen != 0 && gen > s.ready && !s.used[doc] && href == url && url != "" && current != nil && current() {
				doc = strings.Clone(doc) // Do not keep the full address in the history.
				s.used[doc] = true
				s.ready, s.document = gen, doc
			}
		}
		return true
	}
	// Keep the original payload for IPC. A missing sender is refused by
	// the shared policy, just as for a request before the first commit.
	if s.ready != 0 && strings.HasPrefix(strings.TrimSpace(body), "{") {
		const key = "__TAURI_DOCUMENT__"
		fields, err := serdejson.DecodeStruct([]byte(body), serdejson.Field{Name: key})
		if err == nil && fields[key] == s.document {
			s.attach(ext)
		}
	}
	return false
}

// The scheme route uses the browser Origin checked by the shared protocol.
// Never interpret an empty message as a scheme request.
func (s *gtkSender) attach(ext *http.Extensions) {
	if s == nil || ext == nil || s.ready == 0 {
		return
	}
	url, gen, current := s.source.committedGTK(ext)
	if gen == s.ready && url != "" && current != nil && current() {
		ext.Insert(tauriruntime.CommittedSender{Label: s.label, URL: url, FrameUnknown: true, TopFrameOnly: true, IsCurrent: current})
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
