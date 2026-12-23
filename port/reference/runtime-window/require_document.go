// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

func init() { scenarios[scenarioNames["document"]] = documentSteps }

// documentSteps are those of document/steps.json. The page of Tauri may ask from everywhere if it has the
// invoke key. The port asks for the document as well, so the same request has another answer there.
func documentSteps(string) []needed {
	loads := []event{{"page load Started", nil}, {"page load Finished", nil}}
	report := []event{{"report", nil}}
	secret := []any{200, "ok", `"the secret"`}
	unknown := []any{412, nil, "the document that sent the request is not known"}
	channel := func(name string, value any) needed {
		return needed{name: name, calls: []string{"eval", "send"}, events: report, exact: object{"value": value, "commit": true}}
	}
	reads := func(name string, value any) needed {
		return needed{name: name, calls: []string{"eval"}, events: report, exact: object{"value": value, "commit": true}}
	}
	answered := func(name string) needed {
		return needed{name: name, calls: []string{"eval"}, events: report, exact: object{"value": secret, "ran": true, "commit": true}}
	}
	refused := func(name string, tauri, gouri any) needed {
		return needed{name: name, calls: []string{"eval"}, events: report, exact: object{"commit": true},
			departs: map[string]departure{"value": {tauri, gouri}, "ran": {true, false}}}
	}
	return []needed{
		{name: "launch", events: loads},
		channel("large JSON", []any{"string", 9000, true}),
		channel("large raw data", []any{"ArrayBuffer", 2048, true}),
		reads("second read", []any{"data not found", "data not found"}),
		refused("subframe over messages", []any{"ok", "the secret"}, []any{"error", "Command secret not allowed by ACL"}),
		refused("subframe over scheme", secret, unknown),
		refused("no document", secret, unknown),
		answered("live document"),
		{name: "navigation", calls: []string{"eval"}, events: loads},
		channel("large JSON again", []any{"string", 9000, true}),
		refused("old document", secret, unknown),
		answered("next document"),
		{name: "exit", calls: []string{"exit"}, events: []event{{"ExitRequested", 7}}, exact: object{"exit code": 7},
			// One value for each of the two documents. A third would say that one lost its value and made another.
			departs: map[string]departure{"values": {0, 2}}},
	}
}
