package oracle

import (
	"fmt"
	"slices"
	"strings"
)

// Info describes a scenario to the report.
type Info struct {
	Name  string
	Title string
	// Plan is the complete ordered list of steps, taken from the scenario
	// itself and never from a trace.
	Plan []string
	// MayBlock says that machines without the hardware for this scenario are
	// expected. A scenario that is blocked without it fails the comparison.
	MayBlock bool
}

// evidence returns why the traces of a scenario do not allow a verdict, or the
// machine constraint that blocks it. Everything a comparison relies on is
// checked here: which runs exist, that they belong together, and that each one
// went through the whole plan.
func evidence(goos string, want int, info Info, tauri, gouri []*Trace) (blocked string, problems []string) {
	problem := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	for _, t := range tauri {
		if t.Blocked != "" && blocked == "" {
			blocked = t.Blocked
		}
	}
	if blocked != "" {
		// The runner asks Tauri once and records that single answer.
		if len(tauri) != 1 || len(gouri) != 0 || len(tauri[0].Steps) != 0 {
			problem("blocked (%s), but there are other traces as well", blocked)
		}
		if tauri[0].OS != goos {
			problem("the blocked trace is from %q, not %q", tauri[0].OS, goos)
		}
		return blocked, problems
	}

	ids := map[string]string{}
	builds := map[string]string{}
	recording := ""
	for _, side := range []struct {
		runtime string
		traces  []*Trace
	}{{"tauri", tauri}, {"gouri", gouri}} {
		if len(side.traces) != want {
			problem("%d of %d %s runs were recorded", len(side.traces), want, side.runtime)
		}
		runs := map[int]bool{}
		for _, t := range side.traces {
			name := fmt.Sprintf("%s run %d", side.runtime, t.Run)
			if t.Run < 1 || t.Run > want || runs[t.Run] {
				problem("%s is a repeated or unexpected run number", name)
			}
			runs[t.Run] = true
			if t.Blocked != "" {
				problem("%s claims a machine constraint Tauri does not have: %s", name, t.Blocked)
			}
			if t.Runtime != side.runtime || t.Scenario != info.Name || t.OS != goos {
				problem("%s is a trace of %s on %s, scenario %s", name, t.Runtime, t.OS, t.Scenario)
			}
			if t.RunID == "" || ids[t.RunID] != "" {
				problem("%s has no run ID of its own (shared with %q)", name, ids[t.RunID])
			}
			ids[t.RunID] = name
			if recording == "" {
				recording = t.Recording
			}
			if t.Recording == "" || t.Recording != recording {
				problem("%s is from another recording", name)
			}
			if builds[side.runtime] == "" {
				builds[side.runtime] = t.Build
			}
			if t.Build == "" || t.Build != builds[side.runtime] {
				problem("%s used another build of the app", name)
			}
			for _, p := range checkSteps(info.Plan, t, side.runtime == "tauri") {
				problem("%s: %s", name, p)
			}
		}
	}
	if builds["tauri"] != "" && builds["tauri"] == builds["gouri"] {
		problem("both runtimes ran the same binary")
	}
	return "", problems
}

// checkSteps compares one trace with the plan. Only the subject may end early,
// and only because the app did not do what the last recorded step asked for.
func checkSteps(plan []string, t *Trace, reference bool) []string {
	var out []string
	if len(plan) < 2 || plan[0] != LaunchStep || plan[len(plan)-1] != EndStep {
		return []string{"the scenario has no plan"}
	}
	names := make([]string, len(t.Steps))
	for i := range t.Steps {
		names[i] = t.Steps[i].Name
	}
	switch {
	case t.Complete && t.Stopped != "":
		out = append(out, "is both complete and stopped")
	case t.Complete:
		if !slices.Equal(names, plan) {
			out = append(out, fmt.Sprintf("recorded the steps [%s], planned were [%s]", strings.Join(names, " "), strings.Join(plan, " ")))
		}
	case t.Stopped == "":
		out = append(out, "was cut off by the harness")
	case reference:
		out = append(out, "stopped: "+t.Stopped)
	case len(names) == 0 || len(names) > len(plan) || !slices.Equal(names, plan[:len(names)]):
		out = append(out, fmt.Sprintf("recorded the steps [%s], which do not begin the plan", strings.Join(names, " ")))
	}
	for i := range t.Steps {
		s := &t.Steps[i]
		last := i == len(t.Steps)-1
		if s.Problem != "" {
			out = append(out, s.Name+": "+s.Problem)
		}
		action, _ := s.Facts["action"].(string)
		if action != "ok" && !(t.Stopped != "" && last && action == t.Stopped) {
			out = append(out, fmt.Sprintf("%s: the action is recorded as %s", s.Name, render(lookup(s.Facts, "action"))))
		}
		alive, ok := s.Facts["process.alive"].(bool)
		if !ok {
			out = append(out, s.Name+": nothing was observed")
		}
		if !reference {
			continue
		}
		if alive && s.Name != EndStep && s.Facts["native.read"] != "ok" {
			out = append(out, s.Name+": the native state was not read")
		}
		if i == 0 {
			for _, stream := range []string{"host", "native", "runtime:main"} {
				if len(s.Streams[stream]) == 0 {
					out = append(out, fmt.Sprintf("the observer %s saw no launch", stream))
				}
			}
		}
		if !s.Silent {
			for k := range s.Facts {
				if strings.HasSuffix(k, unanswered) {
					out = append(out, fmt.Sprintf("%s: %s: %v", s.Name, strings.TrimSuffix(k, unanswered), s.Facts[k]))
				}
			}
		}
	}
	return out
}

// unanswered ends the key of a page query that failed. The page cannot send
// such a member itself: app.js escapes a leading "$".
const unanswered = ".$error"

// Unanswered is the fact key for a page query that got no answer.
func Unanswered(query string) string { return query + unanswered }
