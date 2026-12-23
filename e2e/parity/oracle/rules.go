package oracle

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Rule is one allowed difference (allowed.json). A rule is as narrow as its key
// pattern: there is no way to allow everything in a scenario or a stream.
type Rule struct {
	ID       string   `json:"id"`
	OS       string   `json:"os"`                 // GOOS, or "*"
	Scenario string   `json:"scenario,omitempty"` // pattern "scenario" or "scenario/step", default all
	Keys     []string `json:"keys"`               // patterns; "*" matches any run of characters
	Kind     string   `json:"kind"`
	// Tolerance is the allowed absolute difference (kind "tolerance").
	Tolerance float64 `json:"tolerance,omitempty"`
	// Tauri and Gouri are the only two values allowed to differ (kind "pair").
	Tauri  string `json:"tauri,omitempty"`
	Gouri  string `json:"gouri,omitempty"`
	Reason string `json:"reason"`

	used bool
	re   []*regexp.Regexp
	reSc *regexp.Regexp
}

// Rule kinds.
const (
	// KindTolerance allows numbers to differ by Tolerance.
	KindTolerance = "tolerance"
	// KindPair allows exactly the Tauri value on one side and the Gouri value on the other.
	KindPair = "pair"
	// KindUnstable drops a value that is a handle, a clock, a machine state or an
	// internal name, and so means nothing across two processes. A key that names
	// an event without a payload field drops the event.
	KindUnstable = "unstable"
	// KindBurst folds a run of repeated events to the first position, the last
	// payload and whether it fired once or repeatedly.
	KindBurst = "burst"
	// KindUnordered compares when an event fired relative to its own kind only,
	// not to other events. For events of two independent sources in one stream.
	KindUnordered = "unordered"
	// KindSettled keeps only the last payload of an event in a step, wherever it
	// came. For values an OS animation passes through on its own clock.
	KindSettled = "settled"
)

// Rules is the parsed allowed-differences file.
type Rules struct {
	List []*Rule
	os   string
}

func pattern(p string) *regexp.Regexp {
	parts := strings.Split(p, "*")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	return regexp.MustCompile("^" + strings.Join(parts, ".*") + "$")
}

func decodeStrict(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// ParseRules reads allowed.json for goos and rejects rules that are not narrow
// or give no reason.
func ParseRules(data []byte, goos string) (*Rules, error) {
	var list []*Rule
	if err := decodeStrict(data, &list); err != nil {
		return nil, fmt.Errorf("allowed differences: %w", err)
	}
	seen := map[string]bool{}
	out := &Rules{os: goos}
	for _, r := range list {
		switch {
		case r.ID == "" || seen[r.ID]:
			return nil, fmt.Errorf("allowed differences: missing or duplicate id %q", r.ID)
		case len(strings.TrimSpace(r.Reason)) < 20:
			return nil, fmt.Errorf("%s: a reason is required", r.ID)
		case r.OS != "*" && r.OS != "darwin" && r.OS != "windows":
			return nil, fmt.Errorf("%s: unknown os %q", r.ID, r.OS)
		case len(r.Keys) == 0:
			return nil, fmt.Errorf("%s: no keys", r.ID)
		}
		for _, k := range r.Keys {
			if strings.HasSuffix(k, ".*") || len(strings.ReplaceAll(k, "*", "")) < 6 {
				// "native.*" or "*" would be a blanket ignore.
				return nil, fmt.Errorf("%s: key %q is too wide; name the value it is about", r.ID, k)
			}
			r.re = append(r.re, pattern(k))
		}
		seen[r.ID] = true
		switch r.Kind {
		case KindTolerance:
			if r.Tolerance <= 0 {
				return nil, fmt.Errorf("%s: tolerance must be positive", r.ID)
			}
		case KindPair:
			if r.Tauri == r.Gouri {
				return nil, fmt.Errorf("%s: a pair needs two different values", r.ID)
			}
		case KindUnstable, KindBurst, KindUnordered, KindSettled:
		default:
			return nil, fmt.Errorf("%s: unknown kind %q", r.ID, r.Kind)
		}
		if r.Scenario == "" {
			r.Scenario = "*"
		}
		r.reSc = pattern(r.Scenario)
		if r.OS == "*" || r.OS == goos {
			out.List = append(out.List, r)
		}
	}
	return out, nil
}

// LoadRules is ParseRules for a file.
func LoadRules(path, goos string) (*Rules, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseRules(data, goos)
}

// match returns the rules of a kind for key. place is "scenario/step".
func (r *Rules) match(kind, place, key string) []*Rule {
	scenario, _, _ := strings.Cut(place, "/")
	var out []*Rule
	for _, rule := range r.List {
		at := scenario
		if strings.Contains(rule.Scenario, "/") {
			at = place
		}
		if rule.Kind != kind || !rule.reSc.MatchString(at) {
			continue
		}
		for _, re := range rule.re {
			if re.MatchString(key) {
				out = append(out, rule)
				break
			}
		}
	}
	return out
}

// Unused lists rules for this OS that allowed nothing, so they can be removed.
func (r *Rules) Unused() []string {
	var out []string
	for _, rule := range r.List {
		if !rule.used {
			out = append(out, rule.ID)
		}
	}
	return out
}

func (r *Rules) unstable(place, key string) bool {
	hits := r.match(KindUnstable, place, key)
	for _, h := range hits {
		h.used = true
	}
	return len(hits) > 0
}

func (r *Rules) burst(place, name string) bool {
	return len(r.match(KindBurst, place, name)) > 0
}

// loosen applies the unstable, unordered and settled rules to a stream: dropped
// events go, and events without a meaningful place move to the end.
func (r *Rules) loosen(place, stream string, events []Event) []Event {
	var kept, moved []Event
	settled := map[string]int{}
	for _, e := range events {
		name := stream + "." + e.Name
		if r.unstable(place, "events."+name) {
			continue
		}
		if hits := r.match(KindSettled, place, name); len(hits) > 0 {
			hits[0].used = true
			if at, ok := settled[e.Name]; ok {
				moved[at] = e
				continue
			}
			settled[e.Name] = len(moved)
			moved = append(moved, e)
			continue
		}
		if hits := r.match(KindUnordered, place, name); len(hits) > 0 {
			hits[0].used = true
			moved = append(moved, e)
			continue
		}
		kept = append(kept, e)
	}
	sort.SliceStable(moved, func(i, j int) bool { return moved[i].Name < moved[j].Name })
	return append(kept, moved...)
}

// same reports whether the subject value b is allowed against reference a.
func (r *Rules) same(place, key string, a, b any) bool {
	if text(a) == text(b) {
		return true
	}
	fa, okA := a.(float64)
	fb, okB := b.(float64)
	if okA && okB {
		for _, rule := range r.match(KindTolerance, place, key) {
			if d := fa - fb; d <= rule.Tolerance && d >= -rule.Tolerance {
				rule.used = true
				return true
			}
		}
	}
	for _, rule := range r.match(KindPair, place, key) {
		if text(a) == rule.Tauri && text(b) == rule.Gouri {
			rule.used = true
			return true
		}
	}
	return false
}

// Known is one group of real differences (known_differences.json). It never
// makes a scenario pass: the report shows the scenario as different, and CI
// only uses the file to tell a new difference from a tracked one.
type Known struct {
	ID    string `json:"id"`
	OS    string `json:"os"`
	Title string `json:"title"`
	// Flaky marks a difference that does not show in every run; its absence is
	// then not reported as stale.
	Flaky bool         `json:"flaky,omitempty"`
	Match []KnownMatch `json:"match"`

	hits int
}

// KnownMatch selects differences by scenario, step and key pattern, and
// optionally by the exact values, so a difference that changes is new again.
type KnownMatch struct {
	Scenario string  `json:"scenario"`
	Step     string  `json:"step,omitempty"`
	Key      string  `json:"key"`
	Tauri    *string `json:"tauri,omitempty"`
	Gouri    *string `json:"gouri,omitempty"`
	// Delta is the exact offset (Gouri minus Tauri) of a number that is off by
	// the same amount everywhere, so any other offset is new.
	Delta *float64 `json:"delta,omitempty"`
}

func (m *KnownMatch) offset(d Diff) bool {
	if m.Delta == nil {
		return true
	}
	a, errA := strconv.ParseFloat(d.Tauri, 64)
	b, errB := strconv.ParseFloat(d.Gouri, 64)
	return errA == nil && errB == nil && b-a == *m.Delta
}

// ParseKnown reads known_differences.json for goos.
func ParseKnown(data []byte, goos string) ([]*Known, error) {
	var list []*Known
	if err := decodeStrict(data, &list); err != nil {
		return nil, fmt.Errorf("known differences: %w", err)
	}
	seen := map[string]bool{}
	var out []*Known
	for _, k := range list {
		if k.ID == "" || seen[k.ID] {
			return nil, fmt.Errorf("known differences: missing or duplicate id %q", k.ID)
		}
		seen[k.ID] = true
		if k.OS != "darwin" && k.OS != "windows" {
			return nil, fmt.Errorf("%s: os must be darwin or windows", k.ID)
		}
		if len(k.Title) < 10 || len(k.Match) == 0 {
			return nil, fmt.Errorf("%s: a title and at least one match are required", k.ID)
		}
		for _, m := range k.Match {
			if m.Scenario == "" || len(strings.ReplaceAll(m.Key, "*", "")) < 4 {
				return nil, fmt.Errorf("%s: match %q in %q is too wide", k.ID, m.Key, m.Scenario)
			}
			// An entry for every scenario and step must say what the value is, or
			// it would also cover whatever breaks there next.
			if m.Scenario == "*" && m.Step == "" && m.Tauri == nil && m.Gouri == nil && m.Delta == nil {
				return nil, fmt.Errorf("%s: match %q covers every scenario and needs a value", k.ID, m.Key)
			}
		}
		if k.OS == goos {
			out = append(out, k)
		}
	}
	return out, nil
}

func (k *Known) matches(d Diff) bool {
	for _, m := range k.Match {
		if pattern(m.Scenario).MatchString(d.Scenario) &&
			(m.Step == "" || pattern(m.Step).MatchString(d.Step)) &&
			pattern(m.Key).MatchString(d.Key) &&
			(m.Tauri == nil || pattern(*m.Tauri).MatchString(d.Tauri)) &&
			(m.Gouri == nil || pattern(*m.Gouri).MatchString(d.Gouri)) &&
			m.offset(d) {
			return true
		}
	}
	return false
}
