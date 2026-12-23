package oracle

import (
	"fmt"
	"sort"
	"strings"
)

// Status of a scenario.
const (
	Same        = "same"
	Different   = "different"
	CouldNotRun = "could not run"
	TauriVaries = "Tauri unstable"
)

// Info describes a scenario to the report.
type Info struct {
	Name  string
	Title string
}

// Result is the outcome of one scenario.
type Result struct {
	Info
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"` // why it could not run
	TauriRuns int    `json:"tauriRuns"`
	GouriRuns int    `json:"gouriRuns"`
	Variance  []Diff `json:"variance,omitempty"`
	Diffs     []Diff `json:"diffs,omitempty"`
	// Repeated counts Diffs an earlier scenario already showed with the same
	// values (a wrong style flag shows in every scenario).
	Repeated int `json:"repeated"`
	New      int `json:"new"`
}

// Report is the whole comparison for one OS.
type Report struct {
	OS      string   `json:"os"`
	Results []Result `json:"results"`
	Stale   []string `json:"stale,omitempty"`
	Unused  []string `json:"unused,omitempty"`
	known   []*Known
}

// Build compares every scenario in order. traces is what LoadTraces returns.
func Build(goos string, order []Info, traces map[string]map[string][]*Trace, rules *Rules, known []*Known) *Report {
	rep := &Report{OS: goos, known: known}
	shown := map[string]bool{}
	for _, info := range order {
		tauri, gouri := traces[info.Name]["tauri"], traces[info.Name]["gouri"]
		res := Result{Info: info, TauriRuns: len(tauri), GouriRuns: len(gouri)}
		res.Reason = blocked(tauri, gouri)
		if res.Reason != "" {
			res.Status = CouldNotRun
			rep.Results = append(rep.Results, res)
			continue
		}
		res.Variance = Variance(rules, tauri)
		res.Diffs = Compare(rules, tauri, gouri)
		for i := range res.Diffs {
			d := &res.Diffs[i]
			for _, k := range known {
				if k.matches(*d) {
					d.Known = k.ID
					k.hits++
					break
				}
			}
			if d.Known == "" {
				res.New++
			}
			sig := d.Key + "\x00" + d.Tauri + "\x00" + d.Gouri
			if shown[sig] {
				res.Repeated++
			}
		}
		for _, d := range res.Diffs {
			shown[d.Key+"\x00"+d.Tauri+"\x00"+d.Gouri] = true
		}
		switch {
		case len(res.Diffs) > 0:
			res.Status = Different
		case len(Unstable(res.Variance)) > 0:
			res.Status = TauriVaries
		default:
			res.Status = Same
		}
		rep.Results = append(rep.Results, res)
	}
	for _, k := range known {
		if k.hits == 0 && !k.Flaky {
			rep.Stale = append(rep.Stale, k.ID)
		}
	}
	rep.Unused = rules.Unused()
	return rep
}

func blocked(tauri, gouri []*Trace) string {
	if len(tauri) == 0 || len(gouri) == 0 {
		return fmt.Sprintf("no trace recorded (tauri runs: %d, gouri runs: %d)", len(tauri), len(gouri))
	}
	for _, t := range append(append([]*Trace{}, tauri...), gouri...) {
		if t.CouldNotRun != "" {
			return t.CouldNotRun
		}
	}
	return ""
}

// Problems lists why the comparison must fail CI. Tracked differences are not
// among them, but they still show as "different" in the table.
func (r *Report) Problems() []string {
	var out []string
	for _, res := range r.Results {
		if res.New > 0 {
			out = append(out, fmt.Sprintf("%s: %d difference(s) not in known_differences.json", res.Name, res.New))
		}
		if n := len(Unstable(res.Variance)); n > 0 {
			out = append(out, fmt.Sprintf("%s: Tauri does not match itself (%d value(s))", res.Name, n))
		}
		if res.TauriRuns == 0 || res.GouriRuns == 0 {
			out = append(out, fmt.Sprintf("%s: %s", res.Name, res.Reason))
		}
	}
	for _, id := range r.Stale {
		out = append(out, fmt.Sprintf("%s no longer shows; remove it from known_differences.json", id))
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
	counts := map[string]int{}
	for _, res := range r.Results {
		counts[res.Status]++
	}
	fmt.Fprintf(&b, "## Tauri versus Gouri on %s\n\n", r.OS)
	fmt.Fprintf(&b, "%d same, %d different, %d could not run", counts[Same], counts[Different], counts[CouldNotRun])
	if counts[TauriVaries] > 0 {
		fmt.Fprintf(&b, ", %d with unstable Tauri runs", counts[TauriVaries])
	}
	b.WriteString("\n\n| Scenario | Result | Differences | First seen here | Not yet tracked | Tauri vs Tauri |\n| --- | --- | ---: | ---: | ---: | --- |\n")
	for _, res := range r.Results {
		status := "**" + res.Status + "**"
		if res.Status == Same {
			status = Same
		}
		if res.Status == CouldNotRun {
			fmt.Fprintf(&b, "| %s | %s | | | | %s |\n", cell(res.Title), status, cell(res.Reason))
			continue
		}
		self := fmt.Sprintf("stable over %d runs", res.TauriRuns)
		if n := len(res.Variance); n > 0 {
			self = fmt.Sprintf("%d value(s) differ in one of %d runs", n, res.TauriRuns)
			if u := len(Unstable(res.Variance)); u > 0 {
				self = fmt.Sprintf("**%d value(s) vary**", u)
			}
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %d | %d | %s |\n", cell(res.Title), status, len(res.Diffs), len(res.Diffs)-res.Repeated, res.New, self)
	}

	b.WriteString("\n### Known differences\n\n")
	any := false
	for _, k := range r.known {
		where := map[string]bool{}
		example := ""
		for _, res := range r.Results {
			for _, d := range res.Diffs {
				if d.Known == k.ID {
					where[res.Name] = true
					if example == "" {
						example = fmt.Sprintf("`%s` tauri=`%s` gouri=`%s`", cell(d.Key), cell(d.Tauri), cell(d.Gouri))
					}
				}
			}
		}
		if len(where) == 0 {
			continue
		}
		any = true
		fmt.Fprintf(&b, "- **%s** %s. Seen in: %s. Example: %s\n", k.ID, k.Title, strings.Join(sorted(where), ", "), example)
	}
	if !any {
		b.WriteString("None observed.\n")
	}

	section := func(title string, pick func(Result) []Diff) {
		var lines []string
		for _, res := range r.Results {
			for _, d := range pick(res) {
				lines = append(lines, fmt.Sprintf("| %s | %s | `%s` | `%s` | `%s` | %d/%d |", res.Name, cell(d.Step), cell(d.Key), cell(d.Tauri), cell(d.Gouri), d.Seen, d.Runs))
			}
		}
		if len(lines) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n### %s\n\n| Scenario | Step | What | Tauri | Gouri | Runs |\n| --- | --- | --- | --- | --- | --- |\n", title)
		const limit = 200 // the job summary is size-limited; report.json has everything
		for i, l := range lines {
			if i == limit {
				fmt.Fprintf(&b, "\n%d more in report.json.\n", len(lines)-limit)
				break
			}
			b.WriteString(l + "\n")
		}
	}
	section("Differences not yet tracked", func(res Result) []Diff {
		var out []Diff
		for _, d := range res.Diffs {
			if d.Known == "" {
				out = append(out, d)
			}
		}
		return out
	})
	section("Values that vary between Tauri runs", func(res Result) []Diff { return res.Variance })
	if len(r.Stale) > 0 {
		fmt.Fprintf(&b, "\n### Stale known differences\n\n%s no longer show.\n", strings.Join(r.Stale, ", "))
	}
	if len(r.Unused) > 0 {
		sort.Strings(r.Unused)
		fmt.Fprintf(&b, "\nAllowed-difference rules that matched nothing in this run: %s.\n", strings.Join(r.Unused, ", "))
	}
	return b.String()
}
