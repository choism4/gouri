// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

func init() { scenarios[scenarioNames["document"]] = documentSteps }

// documentSteps are those of document/steps.json. The page of Tauri may ask from everywhere if it has the
// invoke key. The port asks for the document as well, so the same request has another answer there.
func documentSteps(string) []needed {
	loads := []event{{"page load Started", nil}, {"page load Finished", nil}}
	report := []event{{"report", nil}}
	secret, denied := []any{"ok", "the secret"}, []any{"error", "Command secret not allowed by ACL"}
	channel := func(name string, value any) needed {
		return needed{name: name, calls: []string{"eval", "send"}, events: report, exact: object{"value": value}}
	}
	reads := func(name string, value any) needed {
		return needed{name: name, calls: []string{"eval"}, events: report, exact: object{"value": value}}
	}
	answered := func(name string) needed {
		return needed{name: name, calls: []string{"eval"}, events: report, exact: object{"value": secret, "ran": true}}
	}
	refused := func(name string) needed {
		return needed{name: name, calls: []string{"eval"}, events: report,
			departs: map[string]departure{"value": {secret, denied}, "ran": {true, false}}}
	}
	return []needed{
		{name: "launch", events: loads},
		channel("large JSON", []any{"string", 9000, true}),
		channel("large raw data", []any{"ArrayBuffer", 2048, true}),
		reads("second read", []any{"data not found", "data not found"}),
		refused("subframe over messages"),
		refused("subframe over scheme"),
		refused("no document"),
		answered("live document"),
		{name: "navigation", calls: []string{"eval"}, events: loads},
		channel("large JSON again", []any{"string", 9000, true}),
		refused("old document"),
		answered("next document"),
		{name: "exit", calls: []string{"exit"}, events: []event{{"ExitRequested", 7}}, exact: object{"exit code": 7}},
	}
}
