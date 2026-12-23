package oracle

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Info describes a scenario to the report. All of it is taken from the scenario
// in the source and nothing from a trace.
type Info struct {
	Name  string
	Title string
	Plan  []Planned
	// Shard is the part of the recording the scenario belongs to, from 1.
	Shard int
}

// Planned is one step and what Tauri must have shown after it.
type Planned struct {
	Name string
	// Silent: a native loop keeps the page from answering.
	Silent bool
	// Windows that exist after the step. None means the app has ended.
	Windows []string
}

// Required lists what a recording always contains on one system
// (required.json). "<window>" stands for each planned window. If the reference
// lacks one of them, nobody looked, and an equal gap in the subject is no match.
type Required struct {
	// Launch are the events of the first step, as "<stream>.<event>".
	Launch []string `json:"launch"`
	// Step are the facts of every step the app survives, Window those of every
	// window in it, and Page what the page of the window answers.
	Step   []string `json:"step"`
	Window []string `json:"window"`
	Page   []string `json:"page"`
}

// ParseRequired reads required.json for goos.
func ParseRequired(data []byte, goos string) (*Required, error) {
	var list map[string]*Required
	if err := decode(data, &list, true); err != nil {
		return nil, fmt.Errorf("required observations: %w", err)
	}
	r := list[goos]
	if r == nil || len(r.Launch) == 0 || len(r.Step) == 0 || len(r.Window) == 0 || len(r.Page) == 0 {
		return nil, fmt.Errorf("required observations: nothing for %q", goos)
	}
	return r, nil
}

// Expected is what the caller knows about the recordings without looking at
// them.
type Expected struct {
	OS string
	// Runs of each runtime.
	Runs int
	// Builds are the hashes of the two apps, from the job that built them.
	Builds map[string]string
	// Shards is the number of recordings the scenarios were divided into.
	Shards int
	// Everything says that no scenario was left out.
	Everything bool
	Required   *Required
	// Screenshot opens an image next to the traces and says why it cannot.
	Screenshot func(name string) error
}

func (ex *Expected) check() error {
	switch {
	case ex.OS != "darwin" && ex.OS != "windows":
		return fmt.Errorf("unknown system %q", ex.OS)
	case ex.Runs < 1:
		return fmt.Errorf("at least one run is needed, not %d", ex.Runs)
	case ex.Shards < 1:
		return fmt.Errorf("at least one shard is needed, not %d", ex.Shards)
	case ex.Builds["tauri"] == "" || ex.Builds["gouri"] == "" || ex.Builds["tauri"] == ex.Builds["gouri"]:
		return fmt.Errorf("the hashes of two different builds are needed")
	case ex.Required == nil || ex.Screenshot == nil:
		return fmt.Errorf("the required observations and the screenshots are needed")
	}
	return nil
}

// recordings finds which recording made each shard. Scenarios of one shard must
// share one, and no two shards may; otherwise nothing says which one is right.
func recordings(order []Info, traces map[string]map[string][]*Trace) (problems map[int]string) {
	of := map[int]map[string]bool{}
	shards := map[string]map[int]bool{}
	for _, info := range order {
		for _, side := range traces[info.Name] {
			for _, t := range side {
				if of[info.Shard] == nil {
					of[info.Shard] = map[string]bool{}
				}
				if shards[t.Recording] == nil {
					shards[t.Recording] = map[int]bool{}
				}
				of[info.Shard][t.Recording], shards[t.Recording][info.Shard] = true, true
			}
		}
	}
	problems = map[int]string{}
	for shard, ids := range of {
		for id := range ids {
			switch {
			case id == "":
				problems[shard] = "a trace does not say which recording it is from"
			case len(ids) > 1:
				problems[shard] = fmt.Sprintf("part %d mixes %d recordings", shard, len(ids))
			case len(shards[id]) > 1:
				problems[shard] = fmt.Sprintf("part %d is from the recording of another part", shard)
			}
		}
	}
	return problems
}

// evidence returns why the traces of a scenario do not allow a verdict, or the
// machine constraint that blocks it. Everything a comparison relies on is
// checked here: which runs exist, that they are of the expected builds, and
// that each one went through the whole plan and was observed on the way.
func evidence(ex *Expected, info Info, tauri, gouri []*Trace) (blocked string, problems []string) {
	problem := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	ids := map[string]string{}
	identify := func(t *Trace, runtime string) (name string) {
		name = fmt.Sprintf("%s run %d", runtime, t.Run)
		if t.Runtime != runtime || t.Scenario != info.Name || t.OS != ex.OS {
			problem("%s is a trace of %s on %q, scenario %s", name, t.Runtime, t.OS, t.Scenario)
		}
		if t.RunID == "" || ids[t.RunID] != "" {
			problem("%s has no run ID of its own (shared with %q)", name, ids[t.RunID])
		}
		ids[t.RunID] = name
		if t.Build != ex.Builds[runtime] {
			problem("%s is of the build %.12q, expected was %.12q", name, t.Build, ex.Builds[runtime])
		}
		return name
	}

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
		identify(tauri[0], "tauri")
		return blocked, problems
	}

	for _, side := range []struct {
		runtime string
		traces  []*Trace
	}{{"tauri", tauri}, {"gouri", gouri}} {
		if len(side.traces) != ex.Runs {
			problem("%d of %d %s runs were recorded", len(side.traces), ex.Runs, side.runtime)
		}
		runs := map[int]bool{}
		for _, t := range side.traces {
			name := identify(t, side.runtime)
			if t.Run < 1 || t.Run > ex.Runs || runs[t.Run] {
				problem("%s is a repeated or unexpected run number", name)
			}
			runs[t.Run] = true
			if t.Blocked != "" {
				problem("%s claims a machine constraint Tauri does not have: %s", name, t.Blocked)
			}
			for _, p := range checkSteps(ex, info.Plan, t, side.runtime == "tauri") {
				problem("%s: %s", name, p)
			}
		}
	}
	return "", problems
}

// checkSteps compares one trace with the plan. Only the subject may end early,
// and only because the app did not do what the last recorded step asked for.
// What the subject did not show is a difference as long as the reference did.
func checkSteps(ex *Expected, plan []Planned, t *Trace, reference bool) (out []string) {
	problem := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if len(plan) < 2 || plan[0].Name != LaunchStep || plan[len(plan)-1].Name != EndStep {
		return []string{"the scenario has no plan"}
	}
	for i := range t.Steps {
		if i >= len(plan) || t.Steps[i].Name != plan[i].Name {
			return []string{fmt.Sprintf("recorded the steps [%s], planned were [%s]", names(t.Steps), planned(plan))}
		}
	}
	switch whole := len(t.Steps) == len(plan); {
	case t.Complete && t.Stopped != "":
		problem("is both complete and stopped")
	case t.Complete && !whole:
		problem("recorded only the steps [%s] of [%s]", names(t.Steps), planned(plan))
	case t.Complete:
	case t.Stopped == "":
		problem("was cut off by the harness")
	case reference:
		problem("stopped: %s", t.Stopped)
	case whole || len(t.Steps) == 0 || t.Steps[len(t.Steps)-1].Facts["action"] != t.Stopped:
		// The step that failed must be the last one and say the same.
		problem("claims to have stopped (%s) where no step failed", t.Stopped)
	}
	for i := range t.Steps {
		s, p := &t.Steps[i], plan[i]
		if s.Problem != "" {
			problem("%s: %s", s.Name, s.Problem)
		}
		if s.Silent != p.Silent {
			problem("%s: recorded with silent=%v, planned was %v", s.Name, s.Silent, p.Silent)
		}
		failed := t.Stopped != "" && i == len(t.Steps)-1
		if action, _ := s.Facts["action"].(string); action != "ok" && !failed {
			problem("%s: the action is recorded as %s", s.Name, render(lookup(s.Facts, "action")))
		}
		alive, ok := s.Facts["process.alive"].(bool)
		if !ok {
			problem("%s: nothing was observed", s.Name)
			continue
		}
		if alive && s.Name != EndStep {
			if want := t.ScreenshotName(i, s.Name); s.Screenshot != want {
				problem("%s: has the screenshot %q, not %q", s.Name, s.Screenshot, want)
			} else if err := ex.Screenshot(want); err != nil {
				problem("%s: screenshot: %v", s.Name, err)
			}
		}
		if reference {
			for _, text := range observed(ex.Required, p, s, i == 0) {
				problem("%s: %s", s.Name, text)
			}
		}
	}
	return out
}

// observed checks a step of the reference: that Tauri was in the state the plan
// expects, and that everything there is to see of it was recorded.
func observed(required *Required, p Planned, s *Step, launch bool) (out []string) {
	problem := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if crash, _ := s.Facts["process.crash"].(string); crash != "" {
		problem("Tauri crashed: %.200s", crash)
	}
	if alive := s.Facts["process.alive"] == true; alive != (len(p.Windows) > 0) {
		if alive {
			problem("Tauri still runs, but this step should have ended it")
		} else {
			problem("Tauri has ended (exit code %s), but this step should not do that", render(lookup(s.Facts, "process.exitCode")))
		}
		return out
	} else if !alive {
		if _, ok := s.Facts["process.exitCode"].(float64); !ok {
			problem("the exit code was not recorded")
		}
		return out
	}
	if s.Name == EndStep {
		return out // nothing is asked any more, see the recorder
	}
	missing := func(what string, keys []string, has func(string) bool) {
		var lacks []string
		for _, k := range keys {
			if !has(k) {
				lacks = append(lacks, k)
			}
		}
		if n := len(lacks); n > 0 {
			problem("%s: %d of %d required observations are missing: %s", what, n, len(keys), strings.Join(lacks[:min(n, 3)], ", "))
		}
	}
	fact := func(k string) bool { _, ok := s.Facts[k]; return ok }
	of := func(keys []string, window string) []string {
		list := make([]string, len(keys))
		for i, k := range keys {
			list[i] = strings.ReplaceAll(k, "<window>", window)
		}
		return list
	}
	missing("the app", required.Step, fact)
	for _, w := range p.Windows {
		missing("window "+w, of(required.Window, w), fact)
		if !p.Silent {
			missing("the page of "+w, of(required.Page, w), fact)
		}
		if launch {
			missing("the launch of "+w, of(required.Launch, w), func(event string) bool {
				stream, name, _ := strings.Cut(event, ".")
				return slices.ContainsFunc(s.Streams[stream], func(e Event) bool { return e.Name == name })
			})
		}
	}
	extra := map[string]bool{}
	for k := range s.Facts {
		if query, ok := strings.CutSuffix(k, unanswered); ok && !p.Silent {
			problem("%s: %v", query, s.Facts[k])
		}
		parts := strings.SplitN(k, ".", 3)
		if parts[0] == "page" && len(parts) == 3 && !slices.Contains(p.Windows, parts[1]) {
			extra[parts[1]] = true
		}
	}
	for _, w := range slices.Sorted(maps.Keys(extra)) {
		problem("there is a window %q the plan does not know", w)
	}
	return out
}

func names(steps []Step) string {
	list := make([]string, len(steps))
	for i := range steps {
		list[i] = steps[i].Name
	}
	return strings.Join(list, " ")
}

func planned(plan []Planned) string {
	list := make([]string, len(plan))
	for i := range plan {
		list[i] = plan[i].Name
	}
	return strings.Join(list, " ")
}

// unanswered ends the key of a page query that failed. The page cannot send
// such a member itself: app.js escapes a leading "$".
const unanswered = ".$error"

// Unanswered is the fact key for a page query that got no answer.
func Unanswered(query string) string { return query + unanswered }
