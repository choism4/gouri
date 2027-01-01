package oracle

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Status of a scenario. Only Same says that Gouri did what Tauri did.
const (
	Same      = "same"
	Different = "different"
	// Inconclusive: the evidence is missing, partial or contradictory.
	Inconclusive = "inconclusive"
	// Blocked: this machine cannot perform the scenario, as Tauri confirmed.
	Blocked = "blocked"
)

// Result is the outcome of one scenario.
type Result struct {
	Name      string `json:"name"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	TauriRuns int    `json:"tauriRuns"`
	GouriRuns int    `json:"gouriRuns"`
	// TauriVariants counts the Tauri runs that differ from each other, and
	// TauriVaries lists the steps in which they do. Variance has only the runs
	// that no other one equals.
	TauriVariants int      `json:"tauriVariants,omitempty"`
	TauriVaries   []string `json:"tauriVaries,omitempty"`
	// Reasons says what blocked the scenario or left it without a verdict. A
	// scenario with a proven difference stays different and still lists them.
	Reasons  []string `json:"reasons,omitempty"`
	Variance []Diff   `json:"variance,omitempty"`
	Diffs    []Diff   `json:"diffs,omitempty"`
	// Rates say how often events came that single runs may leave out.
	Rates []Rate `json:"rates,omitempty"`
	// Mixed values match only a combination of several Tauri runs.
	Mixed []Diff `json:"mixed,omitempty"`
	// Repeated counts Diffs an earlier scenario already showed with the same
	// values (a wrong style flag shows in every scenario).
	Repeated int `json:"repeated"`
	New      int `json:"new"`
	// Again requests a repetition for intermittent differences or a known
	// variable rate, even if all runs of this job happened to agree.
	Again bool `json:"again,omitempty"`
	// Repeat is the verdict of such a repetition.
	Repeat *Repeat `json:"repeat,omitempty"`
	// DecisionOnly is true when Status is Different and every difference is
	// explained solely by known_differences.json entries carrying a Decision.
	// Such scenarios are never counted as equal.
	DecisionOnly bool `json:"decisionOnly,omitempty"`
}

// Report is the whole comparison for one OS.
type Report struct {
	OS      string         `json:"os"`
	Counts  map[string]int `json:"counts"`
	Results []Result       `json:"results"`
	Stale   []string       `json:"stale,omitempty"`
	Unused  []string       `json:"unused,omitempty"`
	known   knownList
}

// Build compares every scenario in order. traces is what LoadTraces returns.
func Build(ex *Expected, order []Info, traces map[string]map[string][]*Trace, rules *Rules, known knownList) (*Report, error) {
	if err := ex.check(); err != nil {
		return nil, err
	}
	if len(order) == 0 {
		return nil, fmt.Errorf("no scenario was selected")
	}
	if len(traces) == 0 {
		return nil, fmt.Errorf("there are no traces")
	}
	for _, rule := range rules.skipped {
		if rule.recorded == nil {
			return nil, fmt.Errorf("there are no recorded runs for %s", rule.ID)
		}
	}
	rep := &Report{OS: ex.OS, known: known, Counts: map[string]int{}}
	shown := map[string]bool{}
	compared := map[string]bool{}
	var places []string
	mixed := recordings(order, traces)
	for _, info := range order {
		tauri, gouri := traces[info.Name]["tauri"], traces[info.Name]["gouri"]
		res := Result{Name: info.Name, Title: info.Title, TauriRuns: len(tauri), GouriRuns: len(gouri)}
		blocked, problems, bad := evidence(ex, info, tauri, gouri)
		if p := mixed[info.Shard]; p != "" {
			problems = append(problems, p)
		}
		var lost []string // why one Tauri run does not count, which happens by chance
		if !ex.Rates {
			if odd := rules.odd(tauri); len(bad) == 0 && len(odd) == 1 {
				bad = odd // with more of them, compare finds no verdict but a certain difference
			}
			var why []string
			for _, t := range slices.Concat(tauri, gouri) {
				why = append(why, bad[t]...)
			}
			others := slices.DeleteFunc(slices.Clone(tauri), func(t *Trace) bool { return bad[t] != nil })
			if len(problems) == 0 && len(bad) == 1 && len(others) == len(tauri)-1 && len(others) > 1 {
				tauri, lost = others, why
			} else {
				problems = append(problems, why...)
			}
		}
		res.Reasons = problems
		switch {
		case len(problems) > 0:
			res.Status = Inconclusive
		case blocked != "":
			res.Status = Blocked
			res.Reasons = []string{blocked}
		default:
			if ex.Rates && !res.compareRates(rules, known, tauri, gouri, bad, shown) {
				break // so nothing is concluded about what did not show
			}
			compared[info.Name] = true
			for _, p := range info.Plan {
				places = append(places, info.Name+"/"+p.Name)
			}
			if !ex.Rates {
				res.compare(rules, known, tauri, gouri, shown)
			}
			if lost != nil {
				res.without(lost)
			}
		}
		rep.Counts[res.Status]++
		rep.Results = append(rep.Results, res)
	}
	rep.Stale = known.stale(compared)
	rep.Unused = rules.Unused(places)
	return rep, nil
}

func (res *Result) compare(rules *Rules, known knownList, tauri, gouri []*Trace, shown map[string]bool) {
	res.TauriVariants, res.TauriVaries = variants(rules, tauri)
	res.Variance = Variance(rules, tauri)
	res.Diffs, res.Mixed = Compare(rules, known, tauri, gouri)
	res.Again = res.again()
	res.judge(rules, known, tauri, gouri, shown)
}

// without says why one Tauri run was left out. Unless something is certain already,
// a repetition has to judge.
func (res *Result) without(lost []string) {
	if res.Again || res.New == 0 && len(res.Reasons) == 0 {
		res.Again, res.Status = true, Inconclusive
	}
	res.Reasons = append(res.Reasons, lost...)
}

// judge turns what was found into a status.
func (res *Result) judge(rules *Rules, known knownList, tauri, gouri []*Trace, shown map[string]bool) {
	res.Rates = rates(rules, tauri, gouri)
	var often []Diff
	// The historical runs describe the variation. Only a repetition of both
	// apps on the same machine decides its rate, even when all three agree.
	if res.Repeat == nil && !slices.ContainsFunc(res.Diffs, certain) {
		for _, rule := range rules.List {
			if rule.Kind == KindSampled && strings.HasPrefix(rule.At[0], res.Name+"/") {
				res.Again = true
			}
		}
	}
	for _, r := range res.Rates {
		switch {
		case !r.repairable():
			res.Reasons = append(res.Reasons, r.outdated())
			res.Again = false
		case res.Repeat == nil:
			if why := r.outdated(); why != "" {
				res.Reasons = append(res.Reasons, why)
			}
			res.Again = !slices.ContainsFunc(res.Diffs, certain)
		case r.Beside == nil:
			res.Reasons = append(res.Reasons, fmt.Sprintf("too few %s events in Tauri to detect complete loss (%s)", r.Event, r.Rule))
		case *r.Beside < unlikely:
			often = append(often, r.diffs(res.Name, len(gouri))...)
		}
	}
	known.mark(often)
	if slices.ContainsFunc(often, func(d Diff) bool { return d.Known == "" }) {
		res.Again = false
	}
	res.Diffs = append(res.Diffs, often...)
	sig := func(d Diff) string { return d.Key + "\x00" + d.Tauri + "\x00" + d.Gouri }
	for _, d := range res.Diffs {
		if d.Known == "" {
			res.New++
		}
		known.hit(d)
		if shown[sig(d)] {
			res.Repeated++
		}
	}
	for _, d := range res.Diffs {
		shown[sig(d)] = true
	}
	if n := len(Unstable(res.Variance)); n > 0 {
		res.Reasons = append(res.Reasons, fmt.Sprintf("Tauri does not match itself (%d value(s))", n))
	}
	if n := len(res.Mixed); n > 0 {
		res.Reasons = append(res.Reasons, fmt.Sprintf("%d value(s) match only a mix of Tauri runs, not one run", n))
	}
	switch {
	case res.Again:
		res.Status = Inconclusive
		res.Reasons = append(res.Reasons, "a repetition with many runs has to judge")
	case len(res.Diffs) > 0:
		res.Status = Different
		res.DecisionOnly = allByDecision(known, res.Diffs)
	case len(res.Reasons) > 0:
		res.Status = Inconclusive
	default:
		res.Status = Same
	}
}

func allByDecision(known knownList, diffs []Diff) bool {
	if len(diffs) == 0 {
		return false
	}
	hasDecision := map[string]bool{}
	for _, k := range known {
		if k.Decision != "" {
			hasDecision[k.ID] = true
		}
	}
	for _, d := range diffs {
		if d.Known == "" || !hasDecision[d.Known] {
			return false
		}
	}
	return true
}

func (r *Report) decisionCount() int {
	n := 0
	for _, res := range r.Results {
		if res.Status == Different && res.DecisionOnly {
			n++
		}
	}
	return n
}

func summaryCounts(equal, measured, notMeasured, byDecision int) string {
	return fmt.Sprintf("equal %d of %d measured, %d not measured, %d different by decision",
		equal, measured, notMeasured, byDecision)
}

// Findings lists what the comparison found and the lists do not say: new
// differences, and listed ones that are gone. Tracked differences are not among
// them, but they still show as "different" in the table.
func (r *Report) Findings() []string {
	var out []string
	for _, res := range r.Results {
		if res.New > 0 && !res.Again {
			out = append(out, fmt.Sprintf("%s: %d difference(s) not in known_differences.json", res.Name, res.New))
		}
	}
	for _, s := range r.Stale {
		out = append(out, fmt.Sprintf("%s no longer shows; remove it from known_differences.json", s))
	}
	return out
}

// Gaps lists what the comparison could not find out, whether that was to be
// expected or not.
func (r *Report) Gaps() []string {
	var out []string
	for _, res := range r.Results {
		for _, reason := range res.Reasons {
			out = append(out, fmt.Sprintf("%s: %s: %s", res.Name, res.Status, reason))
		}
	}
	return out
}

func cell(s string) string {
	s = strings.NewReplacer("|", "\\|", "\n", " ", "`", "'").Replace(s)
	if r := []rune(s); len(r) > 160 {
		s = string(r[:160]) + "…"
	}
	return s
}

// Markdown renders the per-scenario table and the details for the job summary.
func (r *Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Tauri versus Gouri on %s\n\n", r.OS)
	equal := r.Counts[Same]
	measured := r.Counts[Same] + r.Counts[Different]
	notMeasured := r.Counts[Inconclusive] + r.Counts[Blocked]
	fmt.Fprintf(&b, "%s\n\n", summaryCounts(equal, measured, notMeasured, r.decisionCount()))
	fmt.Fprintf(&b, "%d same, %d different, %d inconclusive, %d blocked\n\n", r.Counts[Same], r.Counts[Different], r.Counts[Inconclusive], r.Counts[Blocked])
	b.WriteString("| Scenario | Result | Differences | First seen here | Not yet tracked | Tauri vs Tauri |\n| --- | --- | ---: | ---: | ---: | --- |\n")
	for _, res := range r.Results {
		status := "**" + res.Status + "**"
		if res.Status == Same {
			status = Same
		}
		if res.Status == Blocked || (res.Status == Inconclusive && len(res.Mixed)+len(res.Variance) == 0) {
			fmt.Fprintf(&b, "| %s | %s | | | | %s |\n", cell(res.Title), status, cell(strings.Join(res.Reasons, "; ")))
			continue
		}
		self := fmt.Sprintf("stable over %d runs", res.TauriRuns)
		if res.Repeat != nil && len(res.Repeat.Values) > 0 {
			self = fmt.Sprintf("%d value(s) vary in %d and %d runs", len(res.Repeat.Values), res.TauriRuns, res.GouriRuns)
		}
		if res.TauriVariants > 1 {
			self = fmt.Sprintf("%d variants in %d runs, at %s", res.TauriVariants, res.TauriRuns, strings.Join(res.TauriVaries, ", "))
		}
		if n := len(res.Variance); n > 0 {
			self = fmt.Sprintf("%d value(s) differ in one of %d runs", n, res.TauriRuns)
			if u := len(Unstable(res.Variance)); u > 0 {
				self = fmt.Sprintf("**%d value(s) vary**", u)
			}
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %d | %d | %s |\n", cell(res.Title), status, len(res.Diffs), len(res.Diffs)-res.Repeated, res.New, self)
	}

	groups := func(title string, compatibility bool) {
		fmt.Fprintf(&b, "\n### %s\n\n", title)
		any := false
		for _, k := range r.known {
			if k.Compatibility != compatibility {
				continue
			}
			where := map[string]bool{}
			example := ""
			for _, res := range r.Results {
				for _, d := range res.Diffs {
					if d.Known == k.ID {
						where[res.Name] = true
						if example == "" {
							example = fmt.Sprintf("`%s` tauri=`%s` gouri=`%s`", cell(d.Key), cell(d.Tauri), cell(d.Gouri))
							if d.Numbers != "" {
								example += " (" + cell(d.Numbers) + ")"
							}
						}
					}
				}
			}
			if len(where) == 0 {
				continue
			}
			any = true
			fmt.Fprintf(&b, "- **%s** %s. Seen in: %s. Example: %s\n", k.ID, k.Title, strings.Join(keys(where, nil), ", "), example)
		}
		if !any {
			b.WriteString("None observed.\n")
		}
	}
	groups("Compatibility differences (by design, but an app can notice them)", true)
	groups("Known differences", false)

	section := func(title, sides string, pick func(Result) []Diff) {
		var lines []string
		for _, res := range r.Results {
			for _, d := range pick(res) {
				lines = append(lines, fmt.Sprintf("| %s | %s | `%s` | `%s` | `%s` | %d/%d |", res.Name, cell(d.Step), cell(d.Key), cell(d.Tauri), cell(d.Gouri), d.Seen, d.Runs))
			}
		}
		if len(lines) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n### %s\n\n| Scenario | Step | What | %s |\n| --- | --- | --- | --- | --- | --- |\n", title, sides)
		const limit = 200 // the job summary is size-limited; report.json has everything
		for i, l := range lines {
			if i == limit {
				fmt.Fprintf(&b, "\n%d more in report.json.\n", len(lines)-limit)
				break
			}
			b.WriteString(l + "\n")
		}
	}
	const subject = "Tauri | Gouri | Gouri runs that show it"
	section("Differences not yet tracked", subject, func(res Result) []Diff {
		var out []Diff
		for _, d := range res.Diffs {
			if d.Known == "" {
				out = append(out, d)
			}
		}
		return out
	})
	section("Values that match only a mix of Tauri runs", subject, func(res Result) []Diff { return res.Mixed })
	section("Values that vary between Tauri runs", "Other Tauri runs | Deviating Tauri run | Tauri runs that show it", func(res Result) []Diff { return res.Variance })
	var often []string
	for _, res := range r.Results {
		if res.Repeat == nil {
			continue
		}
		for _, why := range res.Repeat.Unusable {
			often = append(often, fmt.Sprintf("| %s | | unusable | %s | | | |\n", res.Name, cell(why)))
		}
		for _, o := range res.Repeat.Values {
			often = append(often, fmt.Sprintf("| %s | %s | `%s` | `%s` | %d/%d | %d/%d | %.4f |\n", res.Name, cell(o.Step), cell(o.Key), cell(o.Value),
				o.Tauri, res.Repeat.Tauri, o.Gouri, res.Repeat.Gouri, o.Chance))
		}
	}
	if len(often) > 0 {
		const limit = 100
		fmt.Fprintf(&b, "\n### How often each value came\n\nThe chance is that of equal apps to be this far apart in any value of the scenario. "+
			"Below %g, Gouri is different.\n\n| Scenario | Step | What | Value | Tauri runs | Gouri runs | Chance |\n| --- | --- | --- | --- | --- | --- | ---: |\n%s",
			unlikely, strings.Join(often[:min(len(often), limit)], ""))
		if len(often) > limit {
			fmt.Fprintf(&b, "\n%d more in report.json.\n", len(often)-limit)
		}
	}
	var rates, machines []string
	for _, res := range r.Results {
		for _, e := range res.Rates {
			var sent []string
			for _, step := range e.Steps {
				sent = append(sent, fmt.Sprintf("%s: %d", step, e.Recorded.Sent[step]))
			}
			rates = append(rates, fmt.Sprintf("| %s | %s | `%s` | %d runs, %s | %s | %.4f | %s | %.4f |\n", res.Name, e.Rule, cell(e.Event),
				e.Recorded.Runs, strings.Join(sent, ", "), strings.Join(e.Tauri, " "), e.TauriChance, strings.Join(e.Gouri, " "), e.GouriChance))
			machines = append(machines, fmt.Sprintf("- %s was recorded on %s, WebView2 %s. This job ran on %s, WebView2 %s.\n",
				e.Rule, e.Recorded.Image, e.Recorded.WebView, e.Image, e.WebView))
			if e.Beside != nil && res.Repeat != nil {
				machines = append(machines, fmt.Sprintf("- %s: the Tauri runs of this job judge Gouri, chance %.4f.\n", e.Rule, *e.Beside))
				for _, c := range e.Counts {
					machines = append(machines, fmt.Sprintf("  - %s.\n", e.numbers(c)))
				}
			}
		}
	}
	if len(rates) > 0 {
		fmt.Fprintf(&b, "\n### Events that a run may leave out\n\nEach run has a digit per step: 1 if it sent the event, 0 if not. The chance is that of equal apps "+
			"to stand out this much from the recorded Tauri runs. These columns are diagnostic. Only a chance below %g against Tauri in the repetition is a difference.\n\n"+
			"| Scenario | Rule | Event | Recorded Tauri runs that sent it | Tauri runs here | Chance | Gouri runs here | Chance |\n| --- | --- | --- | --- | --- | ---: | --- | ---: |\n%s\n%s",
			unlikely, strings.Join(rates, ""), strings.Join(machines, ""))
	}
	if len(r.Stale) > 0 {
		fmt.Fprintf(&b, "\n### Stale known differences\n\n- %s\n", strings.Join(r.Stale, "\n- "))
	}
	if len(r.Unused) > 0 {
		sort.Strings(r.Unused)
		fmt.Fprintf(&b, "\nAllowed-difference rules that matched nothing in this run: %s.\n", strings.Join(r.Unused, ", "))
	}
	return b.String()
}

// CombinedSummary renders one line summing the scenario counts across reports
// (e.g. both darwin and windows together). Each entry in missing names an
// expected report that was absent, unreadable, empty, or invalid and counts as
// not measured.
func CombinedSummary(reports []*Report, missing []string) string {
	var equal, measured, notMeasured, byDecision int
	var names []string
	for _, r := range reports {
		if r == nil {
			continue
		}
		names = append(names, r.OS)
		equal += r.Counts[Same]
		measured += r.Counts[Same] + r.Counts[Different]
		notMeasured += r.Counts[Inconclusive] + r.Counts[Blocked]
		byDecision += r.decisionCount()
	}
	notMeasured += len(missing)
	if len(names) == 0 && len(missing) == 0 {
		return "Total: " + summaryCounts(0, 0, 0, 0) + " (no report available)"
	}
	line := "Total"
	if len(names) > 0 {
		line += " (" + strings.Join(names, " + ") + ")"
	}
	line += ": " + summaryCounts(equal, measured, notMeasured, byDecision)
	if len(missing) > 0 {
		line += " (missing: " + strings.Join(missing, "; ") + ")"
	}
	return line
}
