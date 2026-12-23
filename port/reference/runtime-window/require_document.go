// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import "github.com/choism4/gouri/port/reference/runtime-window/document"

func init() { scenarios[scenarioNames["document"]] = documentSteps }

// documentSteps are those of document/steps.json, which both programs read. A page of Tauri may ask from
// everywhere if it has the invoke key. The port asks for the document as well, so the same request can have
// another answer there.
func documentSteps(string) []needed {
	loads := []event{{"page load Started", nil}, {"page load Finished", nil}}
	out := []needed{{name: "launch", events: loads}}
	for _, s := range document.Steps() {
		w := needed{name: s.Name, calls: []string{"eval"}, events: loads}
		if !s.Loads {
			w.events, w.exact, w.departs = []event{{"report", nil}}, object{"commit": true}, map[string]departure{}
			tauri, port := s.Want(false), s.Want(true)
			for name, value := range tauri {
				if s.Refused != nil && name != "commit" {
					w.departs[name] = departure{value, port[name]}
				} else {
					w.exact[name] = value
				}
			}
		}
		out = append(out, w)
	}
	return append(out, needed{name: "exit", calls: []string{"exit"}, events: []event{{"ExitRequested", 7}}, exact: object{"exit code": 7},
		// One value for each of the two documents. A third would say that one lost its value and made another.
		departs: map[string]departure{"values": {0, document.Values}}})
}
