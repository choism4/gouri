package oracle

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Recorded holds the Tauri runs of earlier jobs for a "skipped" rule
// (recorded.json). Judged run by run, an app that never sends the event is like
// Tauri, and the few runs of one job cannot show that it is not.
type Recorded struct {
	Rule string `json:"rule"`
	// Image and WebView are the runner image and the version in the user agent of
	// the page. All jobs of a record share them.
	Image   string `json:"image"`
	WebView string `json:"webview"`
	// Runs counts the runs, and Sent for each step those that sent the event, so
	// that a job that gets lost is noticed.
	Runs int            `json:"runs"`
	Sent map[string]int `json:"sent"`
	Jobs []struct {
		Run    string `json:"run"`
		Commit string `json:"commit"`
		// Tauri has a word per run with a digit per step of the rule: 1 if the
		// run sent the event there, 0 if it left it out.
		Tauri string `json:"tauri"`
	} `json:"jobs"`

	words []string
}

// Rate compares how often the event of a "skipped" rule came in the runs of this
// job with the recorded ones. The runs are words as in Recorded.
type Rate struct {
	Rule     string    `json:"rule"`
	Event    string    `json:"event"`
	Steps    []string  `json:"steps"`
	Recorded *Recorded `json:"recorded"`
	Image    string    `json:"image"`
	WebView  string    `json:"webview"`
	Tauri    []string  `json:"tauri"`
	Gouri    []string  `json:"gouri"`
	// TauriChance and GouriChance are the chances of the runs, see chance.
	TauriChance float64 `json:"tauriChance"`
	GouriChance float64 `json:"gouriChance"`
	// Beside is the chance of the Gouri runs compared with the Tauri runs of the same job.
	// It decides in a repetition. It is nil if a complete loss would not stand out.
	Beside *float64 `json:"beside,omitempty"`
	// Counts are what Beside judges: the events of each step and, for more than one, of all.
	Counts []Count `json:"counts,omitempty"`

	tauriOdd int // runs with another sequence than the rule describes
}

// Count is how many runs of each app sent the event in a step, or the sum of that
// over all steps.
type Count struct {
	Step  string `json:"step"`
	Tauri int    `json:"tauri"`
	Gouri int    `json:"gouri"`
	// Chance is that of equal apps to have any count of the rule stand out this
	// much, so the least one of a rule is that of the rule.
	Chance float64 `json:"chance"`

	more bool // Gouri sent it more often than Tauri
	most bool // it stands out the most
}

const (
	// unlikely is the chance below which runs do not fit the recorded ones.
	unlikely = 0.01
	// fewest runs a record needs.
	fewest = 30
)

var (
	jobLink  = regexp.MustCompile(`^https://github\.com/[^/]+/[^/]+/actions/runs/[0-9]+$`)
	commitID = regexp.MustCompile(`^[0-9a-f]{40}$`)
	webView  = regexp.MustCompile(` Edg/([0-9.]+)`)
)

// Record adds recorded.json to the rules.
func (r *Rules) Record(data []byte) error {
	var list []*Recorded
	if err := decode(data, &list, true); err != nil {
		return fmt.Errorf("recorded runs: %w", err)
	}
	for _, rec := range list {
		at := slices.IndexFunc(r.skipped, func(rule *Rule) bool { return rule.ID == rec.Rule })
		if at < 0 || r.skipped[at].recorded != nil {
			return fmt.Errorf("recorded runs: %q is no skipped rule without a record", rec.Rule)
		}
		if err := rec.check(r.skipped[at].steps()); err != nil {
			return fmt.Errorf("recorded runs of %s: %w", rec.Rule, err)
		}
		r.skipped[at].recorded = rec
	}
	return nil
}

func (rec *Recorded) check(steps []string) error {
	if rec.Image == "" || rec.WebView == "" {
		return fmt.Errorf("image and webview are required")
	}
	sent := map[string]int{}
	seen := map[string]bool{}
	for _, j := range rec.Jobs {
		if !jobLink.MatchString(j.Run) || seen[j.Run] || !commitID.MatchString(j.Commit) {
			return fmt.Errorf("%q at %q is no job, or is there twice", j.Run, j.Commit)
		}
		seen[j.Run] = true
		for _, word := range strings.Fields(j.Tauri) {
			if len(word) != len(steps) || strings.Trim(word, "01") != "" {
				return fmt.Errorf("%s: %q must have 0 or 1 for each of %d steps", j.Run, word, len(steps))
			}
			for i, step := range steps {
				sent[step] += int(word[i] - '0')
			}
			rec.words = append(rec.words, word)
		}
	}
	if len(rec.words) != rec.Runs || rec.Runs < fewest || len(rec.Sent) != len(steps) {
		return fmt.Errorf("the jobs have %d runs, runs says %d, at least %d are required", len(rec.words), rec.Runs, fewest)
	}
	for step, n := range sent {
		if rec.Sent[step] != n {
			return fmt.Errorf("the runs sent the event %d times at %s, sent says %d", n, step, rec.Sent[step])
		}
	}
	return nil
}

// rates compares the runs with the record of each "skipped" rule of the scenario.
// A Gouri run that has the event neither sent nor left out as the rule describes
// is not counted: it is a difference already.
func rates(rules *Rules, tauri, gouri []*Trace) []Rate {
	var out []Rate
	for _, rule := range rules.List {
		scenario, _, _ := strings.Cut(rule.At[0], "/")
		if rule.Kind != KindSkipped || scenario != tauri[0].Scenario {
			continue
		}
		rate := Rate{Rule: rule.ID, Event: rule.Keys[0], Steps: rule.steps(), Recorded: rule.recorded,
			Image: tauri[0].Image, WebView: tauri[0].webView(), Tauri: rule.words(tauri), Gouri: rule.words(gouri)}
		rate.tauriOdd = len(tauri) - len(rate.Tauri)
		rate.TauriChance = chance(rule.recorded.words, rate.Tauri)
		rate.GouriChance = chance(rule.recorded.words, rate.Gouri)
		rate.beside()
		out = append(out, rate)
	}
	return out
}

func (r *Rate) beside() {
	never := slices.Repeat([]string{strings.Repeat("0", len(r.Steps))}, len(r.Gouri))
	if r.tauriOdd > 0 || len(r.Tauri) == 0 || len(never) == 0 {
		return
	}
	if chance(r.Tauri, never) >= unlikely {
		return
	}
	r.Counts = counts(r.Tauri, r.Gouri)
	for i := range r.Counts {
		r.Counts[i].Step = r.place(i)
	}
	p := least(r.Counts)
	r.Beside = &p
}

// place names a count: a step, or all of them.
func (r *Rate) place(i int) string {
	if i < len(r.Steps) {
		return r.Steps[i]
	}
	return strings.Join(r.Steps, " + ")
}

func (t *Trace) webView() string {
	for _, s := range t.Steps {
		for key, v := range s.Facts {
			if agent, ok := v.(string); ok && strings.HasSuffix(key, ".dom.userAgent") {
				if m := webView.FindStringSubmatch(agent); m != nil {
					return m[1]
				}
			}
		}
	}
	return ""
}

// words says of each run in which steps of the rule it sent the event.
func (r *Rule) words(runs []*Trace) (out []string) {
	for _, t := range runs {
		if word, _ := r.word(t); len(word) == len(r.At) {
			out = append(out, word)
		}
	}
	return out
}

// word has a digit for each step of the rule, and odd the steps with another sequence.
func (r *Rule) word(t *Trace) (word string, odd []string) {
	stream, _, _ := strings.Cut(r.Keys[0], ".")
	for _, step := range r.steps() {
		for _, s := range t.Steps {
			if s.Name != step {
				continue
			}
			if _, sent, ok := r.skip(t.Scenario+"/"+step, stream, s.Streams[stream]); ok && sent {
				word += "1"
			} else if ok {
				word += "0"
			} else {
				odd = append(odd, step)
			}
		}
	}
	return word, odd
}

// odd are the Tauri runs in which a "skipped" rule does not describe the events, and why.
// The page hears only of the last size, for example, if it is held up while the scale
// changes. Such a run cannot say how often Tauri sends the event.
func (r *Rules) odd(tauri []*Trace) map[*Trace][]string {
	out := map[*Trace][]string{}
	for _, t := range tauri {
		for _, rule := range r.List {
			if scenario, _, _ := strings.Cut(rule.At[0], "/"); rule.Kind != KindSkipped || scenario != t.Scenario {
				continue
			}
			if _, steps := rule.word(t); len(steps) > 0 {
				out[t] = append(out[t], fmt.Sprintf("tauri run %d: %s: another sequence of %s than the %d recorded runs of %s",
					t.Run, strings.Join(steps, ", "), rule.Keys[0], rule.recorded.Runs, rule.ID))
			}
		}
	}
	return out
}

// diffs are the differences of a rate that does not fit. Each step that stands out
// is one with its own direction, so that a listed one covers no other step. Where the
// sum stands out more than any step, it is the only one: it belongs to no step alone.
// There is at least one if Beside is unlikely, and none if not. The values are the
// same in every job, so they can be tracked.
func (r *Rate) diffs(scenario string, runs int) (out []Diff) {
	for i, c := range r.Counts {
		sum := i == len(r.Steps)
		if c.Chance >= unlikely || sum && !c.most {
			continue
		}
		if sum {
			out = nil
		}
		often := "less often"
		if c.more {
			often = "more often"
		}
		out = append(out, Diff{Scenario: scenario, Step: c.Step, Key: "events." + r.Event + ":~sent", unit: "rate." + r.Event,
			Tauri: "same job", Gouri: often, Seen: runs, Runs: runs, Numbers: r.numbers(c)})
	}
	return out
}

func (r *Rate) numbers(c Count) string {
	return fmt.Sprintf("%s: Tauri %d of %d, Gouri %d of %d, chance %.4f", c.Step, c.Tauri, len(r.Tauri), c.Gouri, len(r.Gouri), c.Chance)
}

// repairable says that only the machine of this job is unlike those of the record. A
// repetition has enough Tauri runs on its own machine to judge Gouri.
func (r Rate) repairable() bool { return r.tauriOdd == 0 && len(r.Tauri) > 0 }

// outdated says why Gouri cannot be judged by the recorded runs.
func (r Rate) outdated() string {
	recorded := fmt.Sprintf("the %d recorded runs of %s (%s, WebView2 %s; this job: %s, WebView2 %s). If a repetition does not fit either, record it anew, see the README",
		r.Recorded.Runs, r.Rule, r.Recorded.Image, r.Recorded.WebView, r.Image, r.WebView)
	switch {
	case r.tauriOdd > 0:
		return fmt.Sprintf("%d Tauri run(s) have another sequence of %s than %s", r.tauriOdd, r.Event, recorded)
	case r.TauriChance < unlikely:
		return fmt.Sprintf("how often Tauri sent %s does not fit %s", r.Event, recorded)
	}
	return ""
}

// chance is an exact permutation test: if all runs came from equal apps, how
// often would as many runs as these, drawn from all of them, stand out from the
// rest at least as much. What stands out is the number of events in one step, or
// in all steps together, whichever is less likely. Whole runs are drawn, so the
// steps of a run may depend on each other.
func chance(recorded, runs []string) float64 { return least(counts(recorded, runs)) }

func least(counts []Count) float64 {
	p := 1.0
	for _, c := range counts {
		p = min(p, c.Chance)
	}
	return p
}

// counts makes that test for each step and, if there are more, for their sum. Each
// chance is that of any of them to be as unlikely, so it needs no other correction.
func counts(recorded, runs []string) []Count {
	pool := map[string]int{}
	for _, word := range slices.Concat(recorded, runs) {
		pool[word]++
	}
	words := keys(pool, nil)
	// count adds n runs that are word to the events of each step and of all.
	count := func(sent []int, word string, n int) []int {
		sent = slices.Clone(sent)
		for i, digit := range word {
			sent[i] += n * int(digit-'0')
			sent[len(word)] += n * int(digit-'0')
		}
		return sent
	}
	// A single step is its own sum.
	many := len(words[0])
	if many > 1 {
		many++
	}
	none := make([]int, len(words[0])+1)
	total, own := none, none
	for _, word := range words {
		total = count(total, word, pool[word])
	}
	for _, word := range runs {
		own = count(own, word, 1)
	}
	type draw struct {
		ways float64
		sent []int
	}
	var draws []draw
	var choose func(from []string, left int, d draw)
	choose = func(from []string, left int, d draw) {
		if len(from) == 0 {
			if left == 0 {
				draws = append(draws, d)
			}
			return
		}
		ways := 1.0
		for n := range min(left, pool[from[0]]) + 1 {
			if n > 0 {
				ways = ways * float64(pool[from[0]]-n+1) / float64(n)
			}
			choose(from[1:], left-n, draw{d.ways * ways, count(d.sent, from[0], n)})
		}
	}
	choose(words, len(runs), draw{1, none})

	excess := func(sent []int, i int) int {
		return sent[i]*(len(recorded)+len(runs)) - total[i]*len(runs)
	}
	apart := func(sent []int, i int) int { return max(excess(sent, i), -excess(sent, i)) }
	var every float64
	for _, d := range draws {
		every += d.ways
	}
	// far[i][a] is the chance that count i is at least a apart.
	far := make([]map[int]float64, len(none))
	for i := range far {
		sort.Slice(draws, func(a, b int) bool { return apart(draws[a].sent, i) > apart(draws[b].sent, i) })
		far[i] = map[int]float64{}
		var sum float64
		for _, d := range draws {
			sum += d.ways
			far[i][apart(d.sent, i)] = sum / every
		}
	}
	rarest := func(sent []int) float64 {
		least := 1.0
		for i := range far {
			least = min(least, far[i][apart(sent, i)])
		}
		return least
	}
	limit := rarest(own)
	out := make([]Count, many)
	most := false
	for i := range out {
		alone := far[i][apart(own, i)]
		out[i] = Count{Tauri: total[i] - own[i], Gouri: own[i], more: excess(own, i) > 0, most: !most && alone <= limit}
		most = most || out[i].most
		for _, d := range draws {
			if rarest(d.sent) <= alone*(1+1e-9) {
				out[i].Chance += d.ways / every
			}
		}
		out[i].Chance = min(out[i].Chance, 1)
	}
	return out
}
