package oracle

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Rate says how often each side sent an event that a "skipped" rule lets a run
// leave out. Judged run by run, an app that never sends it is like Tauri.
type Rate struct {
	Step    string  `json:"step"` // or all steps with such an event
	Event   string  `json:"event"`
	Tauri   int     `json:"tauri"`
	TauriOf int     `json:"tauriOf"`
	Gouri   int     `json:"gouri"`
	GouriOf int     `json:"gouriOf"`
	Chance  float64 `json:"chance"`
}

// unlikely is the chance below which two rates are a difference. With fewer than
// five runs of each side no two rates are.
const unlikely = 0.01

func (r Rate) diff(scenario string, runs int) Diff {
	return Diff{Scenario: scenario, Step: r.Step, Key: "events." + r.Event + ":~sent", unit: "rate." + r.Event, Seen: runs, Runs: runs,
		Tauri: fmt.Sprintf("%d of %d", r.Tauri, r.TauriOf), Gouri: fmt.Sprintf("%d of %d", r.Gouri, r.GouriOf)}
}

// rates counts for each step with a "skipped" rule, and for all of them together
// if there are several. A run that has the event neither sent nor left out as the
// rule describes is not counted: it is a difference already.
func rates(rules *Rules, tauri, gouri []*Trace) []Rate {
	if len(tauri) == 0 {
		return nil
	}
	type place struct {
		step string
		rule *Rule
	}
	var places []place
	for _, step := range tauri[0].Steps {
		for _, rule := range rules.of(KindSkipped, tauri[0].Scenario+"/"+step.Name) {
			places = append(places, place{step.Name, rule})
		}
	}
	// sent has for each run the number of these places at which the event came.
	sent := func(runs []*Trace, at []place) (out []int) {
		for _, t := range runs {
			n, counted := 0, 0
			for _, s := range t.Steps {
				for _, p := range at {
					if s.Name != p.step {
						continue
					}
					stream, _, _ := strings.Cut(p.rule.Keys[0], ".")
					if _, there, ok := p.rule.skip(stream, s.Streams[stream]); ok {
						counted++
						if there {
							n++
						}
					}
				}
			}
			if counted == len(at) {
				out = append(out, n)
			}
		}
		return out
	}
	rate := func(at ...place) Rate {
		var steps, events []string
		for _, p := range at {
			steps = append(steps, p.step)
			if !slices.Contains(events, p.rule.Keys[0]) {
				events = append(events, p.rule.Keys[0])
			}
		}
		a, b := sent(tauri, at), sent(gouri, at)
		return Rate{Step: strings.Join(steps, " + "), Event: strings.Join(events, " + "),
			Tauri: sum(a), TauriOf: len(a) * len(at), Gouri: sum(b), GouriOf: len(b) * len(at), Chance: chance(a, b)}
	}
	var out []Rate
	for _, p := range places {
		out = append(out, rate(p))
	}
	if len(places) > 1 {
		out = append(out, rate(places...))
	}
	return out
}

func sum(list []int) (total int) {
	for _, n := range list {
		total += n
	}
	return total
}

// chance is an exact permutation test, two-sided: if the runs of a and b came from
// equal apps, how often would their sums be at least as far apart. It moves whole
// runs, so the steps of a run may depend on each other. With counts of 0 and 1
// this is Fisher's exact test.
func chance(a, b []int) float64 {
	all := append(slices.Clone(a), b...)
	total := sum(all)
	// ways[n][s] counts the choices of n runs that sum up to s.
	ways := make([][]float64, len(a)+1)
	for n := range ways {
		ways[n] = make([]float64, total+1)
	}
	ways[0][0] = 1
	for _, x := range all {
		for n := len(a) - 1; n >= 0; n-- {
			for s := total - x; s >= 0; s-- {
				ways[n+1][s+x] += ways[n][s]
			}
		}
	}
	apart := func(s int) int { return max(s*len(all)-len(a)*total, len(a)*total-s*len(all)) }
	var far, every float64
	for s, n := range ways[len(a)] {
		every += n
		if apart(s) >= apart(sum(a)) {
			far += n
		}
	}
	return math.Min(far/every, 1)
}
