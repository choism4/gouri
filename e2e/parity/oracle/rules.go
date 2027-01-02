package oracle

import (
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Rule is one allowed difference (allowed.json). No kind drops an event or a
// value altogether: each one says which observations are equivalent, and
// anything else stays a difference.
type Rule struct {
	ID string `json:"id"`
	OS string `json:"os"` // GOOS, or "*"
	// At lists "scenario/step", or is "*". Within a name "*" matches any
	// characters, but it never reaches beyond the "/".
	At []string `json:"at"`
	// Keys may contain "*" for one member name: it matches neither a member of
	// that member nor an event field. Keys are fact keys ("native.main.class"), event fields
	// ("events.<stream>.<event>:<field>") or, for the event kinds,
	// "<stream>.<event>".
	Keys []string `json:"keys"`
	Kind string   `json:"kind"`
	// Tolerance is the allowed absolute difference (kind "tolerance").
	Tolerance float64 `json:"tolerance,omitempty"`
	// Tauri and Gouri are the only two values allowed to differ (kind "pair").
	Tauri any `json:"tauri,omitempty"`
	Gouri any `json:"gouri,omitempty"`
	// Observed lists what Tauri was seen to do. Kind "values": one tuple per
	// observation with a value for each key, null for JSON null and "(absent)"
	// for a missing key. Kinds "sequences" and "sampled": one event list per observation. Kind
	// "skipped": for each step in At a list of three events in a row.
	Values    [][]any   `json:"values,omitempty"`
	Sequences [][]Event `json:"sequences,omitempty"`
	// Before names an event of the same stream that all events of a sequence
	// must precede, so it has to be there if one of them is (kind "sequences").
	Before string `json:"before,omitempty"`
	// Max is the largest number of occurrences that is still normal (kinds
	// "burst" and "settled"). For "sequences", identical events in a row count as
	// one up to this number: some sources repeat a state for as long as it lasts.
	Max    int    `json:"max,omitempty"`
	Reason string `json:"reason"`

	used     bool
	at       []*regexp.Regexp
	re       []*regexp.Regexp
	recorded *Recorded // kind "skipped"
}

// Rule kinds.
const (
	// KindTolerance allows numbers to differ by Tolerance.
	KindTolerance = "tolerance"
	// KindPair allows exactly the Tauri value on one side and the Gouri value on the other.
	KindPair = "pair"
	// KindValues allows any two of the observed tuples, all keys taken together.
	KindValues = "values"
	// KindCascade accepts a different Windows CW_USEDEFAULT outer origin (anchor
	// keys[0], keys[1]) when every relative offset matches exactly and both x
	// values are non-negative multiples of the 26px cascade step.
	KindCascade = "cascade"
	// KindSequences allows any two of the observed sequences of the named events.
	KindSequences = "sequences"
	// KindSampled compares how often each exact, ordered stream occurred.
	KindSampled = "sampled"
	// KindSampledOptional sends an exact single-event absence/presence diff to
	// a repetition when all runs disagree, while keeping agreeing runs same.
	KindSampledOptional = "sampled-optional"
	// KindSkipped allows the middle one of three events in a row to be missing.
	// Everything else is compared in its place. See Recorded for how often.
	KindSkipped = "skipped"
	// KindReordered compares the occurrences of one event regardless of their
	// order. Every payload still has to be there.
	KindReordered = "reordered"
	// KindUnordered compares when an event fired relative to its own kind only,
	// not to other events. For events of two independent sources in one stream.
	KindUnordered = "unordered"
	// KindBurst folds a run of repeated events to one at the first position with
	// the first and the last payload and whether it fired once or repeatedly. Payloads in between must
	// lie between the first and the last one.
	KindBurst = "burst"
	// KindSettled keeps only the last payload of an event in a step, wherever it
	// came. For values an OS animation passes through on its own clock.
	KindSettled = "settled"
)

// Rules is the parsed allowed-differences file.
type Rules struct {
	List []*Rule

	skipped []*Rule // of every OS
}

// pattern compiles p, in which "*" stands for any characters but separators.
func pattern(p, separators string) *regexp.Regexp {
	parts := strings.Split(p, "*")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	return regexp.MustCompile("^" + strings.Join(parts, "[^"+regexp.QuoteMeta(separators)+"]*") + "$")
}

// literal turns a value of a list file into a trace value.
func literal(v any) any {
	if v == string(Absent) {
		return Absent
	}
	return v
}

// ParseRules reads allowed.json for goos and rejects rules that are not narrow
// or give no reason.
func ParseRules(data []byte, goos string) (*Rules, error) {
	var list []*Rule
	if err := decode(data, &list, true); err != nil {
		return nil, fmt.Errorf("allowed differences: %w", err)
	}
	seen := map[string]bool{}
	out := &Rules{}
	for _, r := range list {
		if r.ID == "" || seen[r.ID] {
			return nil, fmt.Errorf("allowed differences: missing or duplicate id %q", r.ID)
		}
		seen[r.ID] = true
		r.Tauri, r.Gouri = numbers(r.Tauri), numbers(r.Gouri)
		for _, tuple := range r.Values {
			numbers(tuple)
		}
		for _, seq := range r.Sequences {
			for _, e := range seq {
				numbers(e.Data)
			}
		}
		if err := r.check(); err != nil {
			return nil, fmt.Errorf("%s: %w", r.ID, err)
		}
		for _, k := range r.Keys {
			r.re = append(r.re, pattern(k, ".:>"))
		}
		for _, a := range r.At {
			if a == "*" {
				a = "*/*"
			}
			r.at = append(r.at, pattern(a, "/"))
		}
		if r.Kind == KindSkipped {
			out.skipped = append(out.skipped, r)
		}
		if r.OS == "*" || r.OS == goos {
			out.List = append(out.List, r)
		}
	}
	return out, nil
}

func (r *Rule) check() error {
	switch {
	case len(strings.TrimSpace(r.Reason)) < 20:
		return fmt.Errorf("a reason is required")
	case r.OS != "*" && r.OS != "darwin" && r.OS != "windows":
		return fmt.Errorf("unknown os %q", r.OS)
	case len(r.Keys) == 0 || len(r.At) == 0:
		return fmt.Errorf("keys and at are required")
	}
	// Only an exact pair of values may apply to every step or to a key pattern
	// without a fixed end; the other kinds accept values they do not list.
	for _, a := range r.At {
		if r.Kind != KindPair && !strings.Contains(a, "/") {
			return fmt.Errorf("at %q must name a scenario and a step", a)
		}
	}
	for _, k := range r.Keys {
		if strings.HasSuffix(k, "*") || len(strings.ReplaceAll(k, "*", "")) < 6 {
			return fmt.Errorf("key %q is too wide; name the value it is about", k)
		}
	}
	exact := func() error {
		for _, k := range r.Keys {
			if strings.Contains(k, "*") {
				return fmt.Errorf("key %q must be exact for kind %s", k, r.Kind)
			}
		}
		return nil
	}
	switch r.Kind {
	case KindTolerance:
		if r.Tolerance <= 0 {
			return fmt.Errorf("tolerance must be positive")
		}
	case KindPair:
		if render(literal(r.Tauri)) == render(literal(r.Gouri)) {
			return fmt.Errorf("a pair needs two different values")
		}
	case KindValues:
		if len(r.Values) < 2 {
			return fmt.Errorf("list at least two observed values")
		}
		for _, v := range r.Values {
			if len(v) != len(r.Keys) {
				return fmt.Errorf("an observation needs one value per key")
			}
		}
		return exact()
	case KindCascade:
		if len(r.Keys) < 4 || len(r.Keys)%2 != 0 {
			return fmt.Errorf("cascade needs even number of keys (anchor x, y then pairs)")
		}
		return exact()
	case KindSampledOptional:
		if len(r.Keys) != 1 || len(r.steps()) != 1 || len(r.At) != 1 || len(r.Sequences) < 2 {
			return fmt.Errorf("sample one optional event at one exact step with at least two sequences")
		}
		hasEmpty := false
		for _, seq := range r.Sequences {
			if len(seq) == 0 {
				hasEmpty = true
				continue
			}
			if len(seq) != 1 {
				return fmt.Errorf("sampled-optional non-empty sequences must have length 1")
			}
		}
		if !hasEmpty {
			return fmt.Errorf("sampled-optional must include the empty sequence")
		}
		return r.checkSequences()
	case KindSampled:
		if len(r.Keys) != 1 || len(r.steps()) != 1 || len(r.At) != 1 || len(r.Sequences) < 2 {
			return fmt.Errorf("sample one event at one exact step with at least two sequences")
		}
		for _, seq := range r.Sequences {
			if len(seq) == 0 || shown(seq[len(seq)-1]) != shown(r.Sequences[0][len(r.Sequences[0])-1]) {
				return fmt.Errorf("sampled sequences must agree on the final event")
			}
		}
		fallthrough
	case KindSequences:
		return r.checkSequences()
	case KindSkipped:
		if len(r.Keys) != 1 || len(r.Sequences) != len(r.At) || len(r.At) > 2 {
			return fmt.Errorf("name one key and, for each of at most two steps, one sequence")
		}
		if len(r.steps()) != len(r.At) {
			return fmt.Errorf("at must name different steps of one scenario")
		}
		_, name, _ := strings.Cut(r.Keys[0], ".")
		for _, three := range r.Sequences {
			if len(three) != 3 || slices.ContainsFunc(three, func(e Event) bool { return e.Name != name }) {
				return fmt.Errorf("a sequence must be three events %q", name)
			}
			if shown(three[1]) == shown(three[2]) {
				return fmt.Errorf("the last event must differ from the one that may be missing")
			}
		}
		return exact()
	case KindBurst, KindSettled:
		if r.Max < 2 {
			return fmt.Errorf("max must say how many occurrences are normal")
		}
	case KindReordered, KindUnordered:
		return exact()
	default:
		return fmt.Errorf("unknown kind %q", r.Kind)
	}
	return nil
}

func (r *Rule) checkSequences() error {
	if len(r.Sequences) < 2 {
		return fmt.Errorf("list at least two observed sequences")
	}
	stream := ""
	for i, k := range r.Keys {
		s, _, _ := strings.Cut(k, ".")
		if i > 0 && s != stream {
			return fmt.Errorf("all events must be of one stream")
		}
		stream = s
	}
	for _, seq := range r.Sequences {
		for _, e := range seq {
			if !slices.Contains(r.Keys, stream+"."+e.Name) {
				return fmt.Errorf("event %q of a sequence is not among the keys", e.Name)
			}
		}
	}
	for _, k := range r.Keys {
		if strings.Contains(k, "*") {
			return fmt.Errorf("key %q must be exact for kind %s", k, r.Kind)
		}
	}
	return nil
}

func (r *Rule) applies(place string) bool {
	return slices.ContainsFunc(r.at, func(re *regexp.Regexp) bool { return re.MatchString(place) })
}

// steps are the names in At if they are different steps of one scenario.
func (r *Rule) steps() []string {
	var out []string
	of, _, _ := strings.Cut(r.At[0], "/")
	for _, a := range r.At {
		if scenario, step, _ := strings.Cut(a, "/"); scenario == of && !strings.Contains(a, "*") && !slices.Contains(out, step) {
			out = append(out, step)
		}
	}
	return out
}

func (r *Rule) covers(key string) bool {
	return slices.ContainsFunc(r.re, func(re *regexp.Regexp) bool { return re.MatchString(key) })
}

// of returns the rules of a kind that apply at place ("scenario/step").
func (r *Rules) of(kind, place string) []*Rule {
	var out []*Rule
	for _, rule := range r.List {
		if rule.Kind == kind && rule.applies(place) {
			out = append(out, rule)
		}
	}
	return out
}

// Unused lists rules for this OS that allowed nothing, so they can be removed.
// places are the steps that were compared; nothing is concluded about others.
func (r *Rules) Unused(places []string) []string {
	var out []string
	for _, rule := range r.List {
		if !rule.used && slices.ContainsFunc(places, rule.applies) {
			out = append(out, rule.ID)
		}
	}
	return out
}

// same reports whether the subject value b is allowed against reference a.
func (r *Rules) same(place, key string, a, b any) bool {
	ra, rb := render(a), render(b)
	if ra == rb {
		return true
	}
	fa, okA := a.(float64)
	fb, okB := b.(float64)
	if okA && okB {
		for _, rule := range r.of(KindTolerance, place) {
			if d := fa - fb; rule.covers(key) && d <= rule.Tolerance && d >= -rule.Tolerance {
				rule.used = true
				return true
			}
		}
	}
	for _, rule := range r.of(KindPair, place) {
		if rule.covers(key) && ra == render(literal(rule.Tauri)) && rb == render(literal(rule.Gouri)) {
			rule.used = true
			return true
		}
	}
	return false
}

// view is one side of a step as the event rules left it.
type view struct {
	facts   map[string]any
	streams map[string][]Event
}

// value finds a rule key: an event field ("events.<stream>.<event>:<field>", of
// the first such event) or a fact.
func (v view) value(key string) any {
	rest, ok := strings.CutPrefix(key, "events.")
	if !ok {
		return lookup(v.facts, key)
	}
	for stream, events := range v.streams {
		name, ok := strings.CutPrefix(rest, stream+".")
		if !ok {
			continue
		}
		for _, e := range events {
			if field, ok := strings.CutPrefix(name, e.Name+":"); ok {
				return lookup(e.Data, field)
			}
		}
	}
	return Absent
}

// dropObserved applies the "values" rules: if both sides show one of the
// observed tuples, the differences inside it are natural.
func (r *Rules) dropObserved(place string, a, b view, diffs []Diff) []Diff {
	if len(diffs) == 0 {
		return diffs
	}
	for _, rule := range r.of(KindValues, place) {
		observed := func(v view) bool {
			return slices.ContainsFunc(rule.Values, func(tuple []any) bool {
				for i, k := range rule.Keys {
					if render(v.value(k)) != render(literal(tuple[i])) {
						return false
					}
				}
				return true
			})
		}
		if !observed(a) || !observed(b) {
			continue
		}
		kept := diffs[:0]
		for _, d := range diffs {
			if slices.Contains(rule.Keys, d.Key) {
				rule.used = true
				continue
			}
			kept = append(kept, d)
		}
		diffs = kept
	}
	for _, rule := range r.of(KindCascade, place) {
		if !rule.matchesCascade(a, b) {
			continue
		}
		kept := diffs[:0]
		for _, d := range diffs {
			if slices.Contains(rule.Keys, d.Key) {
				rule.used = true
				continue
			}
			kept = append(kept, d)
		}
		diffs = kept
	}
	return diffs
}

// matchesCascade accepts two views when every key is numeric, both anchor
// coordinates are non-negative integers on a 26px Windows CW_USEDEFAULT cascade
// step (or the CI screen's clamped corner 108,89), every relative offset from
// the anchor matches exactly on both sides, and window size keys (width/height
// when present on either view) match exactly.
func (r *Rule) matchesCascade(a, b view) bool {
	const cascadeStep = 26
	num := func(v view, key string) (float64, bool) {
		f, ok := v.value(key).(float64)
		return f, ok && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	isCascadePos := func(x, y float64) bool {
		if x < 0 || y < 0 || math.Trunc(x) != x || math.Trunc(y) != y {
			return false
		}
		return int64(x)%cascadeStep == 0 || (int64(x) == 108 && int64(y) == 89)
	}
	ax, ok1 := num(a, r.Keys[0])
	ay, ok2 := num(a, r.Keys[1])
	bx, ok3 := num(b, r.Keys[0])
	by, ok4 := num(b, r.Keys[1])
	if !ok1 || !ok2 || !ok3 || !ok4 || !isCascadePos(ax, ay) || !isCascadePos(bx, by) {
		return false
	}
	for i := 2; i < len(r.Keys); i += 2 {
		ax1, ok1 := num(a, r.Keys[i])
		ay1, ok2 := num(a, r.Keys[i+1])
		bx1, ok3 := num(b, r.Keys[i])
		by1, ok4 := num(b, r.Keys[i+1])
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return false
		}
		if (ax1-ax) != (bx1-bx) || (ay1-ay) != (by1-by) {
			return false
		}
	}
	for _, sizeKey := range []string{
		"native.main.outer[2]", "native.main.outer[3]",
		"native.main.client[2]", "native.main.client[3]",
		"native.main.frame[2]", "native.main.frame[3]",
		"page.main.api.window.innerSize.width", "page.main.api.window.innerSize.height",
		"page.main.api.window.outerSize.width", "page.main.api.window.outerSize.height",
	} {
		av, aok := a.facts[sizeKey]
		bv, bok := b.facts[sizeKey]
		if (aok || bok) && (aok != bok || !reflect.DeepEqual(av, bv)) {
			return false
		}
	}
	return true
}

// sampledStream requires the entire stream on both sides to match a
// recorded sequence. This retains order, multiplicity and every payload.
func (r *Rules) sampledStream(place, stream string, want, got []Event) *Rule {
	for _, rule := range r.of(KindSampled, place) {
		key, _, _ := strings.Cut(rule.Keys[0], ".")
		observed := func(events []Event) bool {
			return slices.ContainsFunc(rule.Sequences, func(seq []Event) bool { return reflect.DeepEqual(seq, events) })
		}
		if key == stream && observed(want) && observed(got) {
			return rule
		}
	}
	return nil
}

// markSampledOptional marks exact absence/presence diffs of a
// "sampled-optional" event so a repetition judges its rate instead of failing
// at once when all three runs disagree. Both sides' occurrences of that event
// must match sequences listed in the rule.
func (r *Rules) markSampledOptional(place, stream string, want, got []Event, diffs []Diff) {
	if len(diffs) == 0 {
		return
	}
	for _, rule := range r.of(KindSampledOptional, place) {
		ruleStream, evName, _ := strings.Cut(rule.Keys[0], ".")
		if ruleStream != stream {
			continue
		}
		filter := func(events []Event) []Event {
			var out []Event
			for _, e := range events {
				if e.Name == evName {
					out = append(out, e)
				}
			}
			return out
		}
		matches := func(events []Event) bool {
			filtered := filter(events)
			return slices.ContainsFunc(rule.Sequences, func(seq []Event) bool {
				return len(seq) == len(filtered) && (len(seq) == 0 || reflect.DeepEqual(seq, filtered))
			})
		}
		if !matches(want) || !matches(got) {
			continue
		}
		eventKey := "events." + stream + "." + evName
		absent := render(Absent)
		for i := range diffs {
			if diffs[i].Key == eventKey && (diffs[i].Tauri == absent || diffs[i].Gouri == absent) {
				diffs[i].sampled = true
				rule.used = true
			}
		}
	}
}

// loosen brings both sides of a stream into the form the event rules compare.
func (r *Rules) loosen(place, stream string, want, got []Event) (a, b []Event) {
	for _, rule := range r.of(KindSequences, place) {
		restA, takenA, okA := rule.takeSequence(stream, want)
		restB, takenB, okB := rule.takeSequence(stream, got)
		if okA && okB {
			rule.used = rule.used || takenA != takenB
			want, got = restA, restB
		}
	}
	for _, rule := range r.of(KindSkipped, place) {
		restA, sentA, okA := rule.skip(place, stream, want)
		restB, sentB, okB := rule.skip(place, stream, got)
		if okA && okB {
			rule.used = rule.used || sentA != sentB
			want, got = restA, restB
		}
	}
	return r.fold(place, stream, want), r.fold(place, stream, got)
}

// takeSequence removes the events a "sequences" rule is about, if together they
// are one of the observed sequences. what is that sequence as text.
func (r *Rule) takeSequence(stream string, events []Event) (rest []Event, what string, ok bool) {
	var taken []Event
	passed, repeats := false, 1
	for _, e := range events {
		if e.Name == r.Before {
			passed = true
		}
		if slices.Contains(r.Keys, stream+"."+e.Name) {
			if passed {
				return events, "", false
			}
			if n := len(taken); n > 0 && repeats < r.Max && taken[n-1].Name == e.Name && shown(taken[n-1]) == shown(e) {
				repeats++
				continue
			}
			repeats = 1
			taken = append(taken, e)
			continue
		}
		rest = append(rest, e)
	}
	key := func(list []Event) string {
		var b strings.Builder
		for _, e := range list {
			fmt.Fprintf(&b, "%s%s\n", e.Name, shown(e))
		}
		return b.String()
	}
	if r.Before != "" && len(taken) > 0 && !passed {
		return events, "", false // nothing came that they could precede
	}
	for _, seq := range r.Sequences {
		if key(seq) == key(taken) {
			return rest, key(seq), true
		}
	}
	return events, "", false
}

// skip takes the middle one of the three events of a "skipped" rule out of a
// stream and says whether it was there. ok is false if the stream has neither the
// three in a row nor the outer two.
func (r *Rule) skip(place, stream string, events []Event) (rest []Event, sent, ok bool) {
	step := slices.Index(r.At, place)
	if key, _, _ := strings.Cut(r.Keys[0], "."); key != stream || step < 0 {
		return events, false, false
	}
	find := func(row ...Event) int {
		for at := range events {
			if at+len(row) <= len(events) && slices.EqualFunc(events[at:at+len(row)], row, func(a, b Event) bool {
				return a.Name == b.Name && shown(a) == shown(b)
			}) {
				return at
			}
		}
		return -1
	}
	three := r.Sequences[step]
	if at := find(three...); at >= 0 {
		return slices.Delete(slices.Clone(events), at+1, at+2), true, true
	}
	return events, false, find(three[0], three[2]) >= 0
}

func (r *Rules) forEvent(kind, place, name string) *Rule {
	for _, rule := range r.of(kind, place) {
		if rule.covers(name) {
			return rule
		}
	}
	return nil
}

// fold applies the other event rules to one side.
func (r *Rules) fold(place, stream string, events []Event) []Event {
	var kept, moved []Event
	settled := map[string]int{}
	count := map[string]int{}
	for _, e := range events {
		name := stream + "." + e.Name
		if rule := r.forEvent(KindSettled, place, name); rule != nil {
			rule.used = true
			count[e.Name]++
			e = e.with("fired", often(count[e.Name], rule.Max))
			if at, ok := settled[e.Name]; ok {
				moved[at] = e
				continue
			}
			settled[e.Name] = len(moved)
			moved = append(moved, e)
			continue
		}
		if rule := r.forEvent(KindUnordered, place, name); rule != nil {
			rule.used = true
			moved = append(moved, e)
			continue
		}
		kept = append(kept, e)
	}
	kept = r.foldBursts(place, stream, kept)
	sort.SliceStable(moved, func(i, j int) bool { return moved[i].Name < moved[j].Name })
	out := append(kept, moved...)

	for _, rule := range r.of(KindReordered, place) {
		for _, key := range rule.Keys {
			var at []int
			var same []Event
			for i, e := range out {
				if stream+"."+e.Name == key {
					at, same = append(at, i), append(same, e)
				}
			}
			if len(at) < 2 {
				continue
			}
			rule.used = true
			sort.SliceStable(same, func(i, j int) bool { return shown(same[i]) < shown(same[j]) })
			for i := range at {
				out[at[i]] = same[i]
			}
		}
	}
	return out
}

// foldBursts collapses, between two other events, all occurrences of a burst
// event into its first position with its first and its last payload. How many
// intermediate sizes a drag reports depends on timing; that it reported, where
// it began and ended and that it went there without leaving the way do not.
func (r *Rules) foldBursts(place, stream string, events []Event) []Event {
	var out []Event
	type run struct {
		at, n int
		steps []Event
	}
	open := map[string]*run{}
	for _, e := range events {
		rule := r.forEvent(KindBurst, place, stream+"."+e.Name)
		if rule == nil {
			open = map[string]*run{}
			out = append(out, e)
			continue
		}
		b := open[e.Name]
		if b == nil {
			b = &run{at: len(out)}
			open[e.Name] = b
			out = append(out, e)
		}
		b.n++
		b.steps = append(b.steps, e)
		folded := e.with("fired", often(b.n, rule.Max))
		for k, v := range b.steps[0].Data {
			folded.Data["~first."+k] = v
		}
		if b.n > 1 {
			rule.used = true
			if stray := strayField(b.steps); stray != "" {
				folded = folded.with("strayed", stray)
			}
		}
		out[b.at] = folded
	}
	return out
}

// strayField names a field whose value in the middle of a burst is not between
// the first and the last one, or not of the same kind.
func strayField(burst []Event) string {
	first, last := burst[0].Data, burst[len(burst)-1].Data
	for _, e := range burst[1:] {
		for _, k := range keys(e.Data, last) {
			a, okA := lookup(first, k).(float64)
			b, okB := lookup(last, k).(float64)
			v, okV := lookup(e.Data, k).(float64)
			if okA && okB && okV {
				if v < min(a, b) || v > max(a, b) {
					return k
				}
			} else if render(lookup(e.Data, k)) != render(lookup(last, k)) {
				return k
			}
		}
	}
	return ""
}

func often(n, most int) string {
	switch {
	case n == 1:
		return "once"
	case n > most:
		return fmt.Sprintf("more than %d times", most)
	}
	return "repeatedly"
}

// with returns a copy of e that carries a remark of the harness. The leading
// "~" keeps it apart from every field an app can send.
func (e Event) with(k, v string) Event {
	data := make(map[string]any, len(e.Data)+1)
	for name, value := range e.Data {
		data[name] = value
	}
	data["~"+k] = v
	return Event{Name: e.Name, Data: data}
}

// Known is one group of real differences (known_differences.json). It never
// makes a scenario pass: the report shows the scenario as different, and CI
// only uses the file to tell a new difference from a tracked one.
type Known struct {
	ID    string `json:"id"`
	OS    string `json:"os"`
	Title string `json:"title"`
	// Compatibility marks a difference by design that an app can still notice.
	Compatibility bool `json:"compatibility,omitempty"`
	// Scenarios lists the scenario names where this difference appeared in the baseline report.
	Scenarios []string `json:"scenarios,omitempty"`
	// Upstream names the crate, version, file and function that produces Tauri's value.
	Upstream string `json:"upstream,omitempty"`
	// Ledger cites the port-ledger TSV row, status and Go function, or says HOLE/none.
	Ledger string `json:"ledger,omitempty"`
	// Adoption names the port/ADOPTION.md step delivering this behavior, or says HOLE/none.
	Adoption string `json:"adoption,omitempty"`
	// Decision marks a difference kept on purpose under the public Gouri contract,
	// naming the hook; it is never counted as equal.
	Decision string `json:"decision,omitempty"`
	// Match are the parts of the difference. At each step it only counts if all
	// parts that belong there show at once: a part alone is another difference.
	Match []*KnownMatch `json:"match"`
}

// KnownMatch selects differences by exact place, exact key and exact values, so
// a difference that changes, or a new one next to it, is new.
type KnownMatch struct {
	// At lists each "scenario/step" where it was measured, or "@name" for a set
	// of them. There are no patterns.
	At  []string `json:"at"`
	Key string   `json:"key"`
	// Values lists the observed [tauri, gouri] pairs as the report renders them.
	Values [][2]string `json:"values,omitempty"`
	// Delta is the exact offset (Gouri minus Tauri) of a number that is off by
	// the same amount everywhere.
	Delta *float64 `json:"delta,omitempty"`
	// Flaky marks a difference that does not show in every run; its absence is
	// then not reported as stale.
	Flaky bool `json:"flaky,omitempty"`

	hit      []bool // per At
	hitValue []bool // per Values
}

type knownList []*Known

// ParseKnown reads known_differences.json for goos.
func ParseKnown(data []byte, goos string) (knownList, error) {
	var file struct {
		// Places are the sets that several matches share, by name.
		Places      map[string][]string `json:"places"`
		Differences []*Known            `json:"differences"`
	}
	if err := decode(data, &file, true); err != nil {
		return nil, fmt.Errorf("known differences: %w", err)
	}
	list := file.Differences
	seen := map[string]bool{}
	var out knownList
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
			if m.Key == "" || strings.Contains(m.Key, "*") {
				return nil, fmt.Errorf("%s: key %q must be exact", k.ID, m.Key)
			}
			if (len(m.Values) == 0) == (m.Delta == nil) {
				return nil, fmt.Errorf("%s: %s needs either the observed values or a delta", k.ID, m.Key)
			}
			var at []string
			for _, a := range m.At {
				if name, ok := strings.CutPrefix(a, "@"); ok {
					if len(file.Places[name]) == 0 {
						return nil, fmt.Errorf("%s: %s: no set of places %q", k.ID, m.Key, name)
					}
					at = append(at, file.Places[name]...)
				} else {
					at = append(at, a)
				}
			}
			if m.At = at; len(at) == 0 {
				return nil, fmt.Errorf("%s: %s says not where", k.ID, m.Key)
			}
			for _, a := range m.At {
				scenario, step, _ := strings.Cut(a, "/")
				if scenario == "" || step == "" || strings.Contains(a, "*") {
					return nil, fmt.Errorf("%s: %s: %q is not a place", k.ID, m.Key, a)
				}
			}
			m.hit, m.hitValue = make([]bool, len(m.At)), make([]bool, len(m.Values))
		}
		if k.OS == goos {
			out = append(out, k)
		}
	}
	return out, nil
}

func (m *KnownMatch) place(d Diff) int {
	return slices.Index(m.At, d.Scenario+"/"+d.Step)
}

func (m *KnownMatch) matches(d Diff) bool {
	if m.Key != d.Key || m.place(d) < 0 {
		return false
	}
	if m.Delta != nil {
		a, errA := strconv.ParseFloat(d.Tauri, 64)
		b, errB := strconv.ParseFloat(d.Gouri, 64)
		exact := math.Abs(a) < 1<<53 && math.Abs(b) < 1<<53
		return errA == nil && errB == nil && exact && b-a == *m.Delta
	}
	return slices.Contains(m.Values, [2]string{d.Tauri, d.Gouri})
}

// mark sets the group of each difference between two runs of one scenario.
func (l knownList) mark(diffs []Diff) {
	steps := map[string][]int{}
	for i := range diffs {
		steps[diffs[i].Step] = append(steps[diffs[i].Step], i)
	}
	for _, at := range steps {
		for _, k := range l {
			var mine []int
			whole := true
			for _, m := range k.Match {
				if m.place(diffs[at[0]]) < 0 {
					continue
				}
				hit := slices.IndexFunc(at, func(i int) bool { return m.matches(diffs[i]) })
				if hit >= 0 {
					mine = append(mine, at[hit])
				} else if !m.Flaky {
					whole = false
					break
				}
			}
			if !whole {
				continue
			}
			for _, i := range mine {
				if diffs[i].Known == "" {
					diffs[i].Known = k.ID
				}
			}
		}
	}
}

// hit records that a listed value is still there, also if it is not tracked
// because another part of its group is gone. Then only that part is stale.
func (l knownList) hit(d Diff) {
	for _, k := range l {
		for _, m := range k.Match {
			if (d.Known == k.ID || d.Known == "") && m.matches(d) {
				m.hit[m.place(d)] = true
				if i := slices.Index(m.Values, [2]string{d.Tauri, d.Gouri}); i >= 0 {
					m.hitValue[i] = true
				}
			}
		}
	}
}

// stale lists every place and every value of every match that no longer shows.
// compared says which scenarios were judged; nothing is concluded about the
// others.
func (l knownList) stale(compared map[string]bool) []string {
	var out []string
	for _, k := range l {
		for _, m := range k.Match {
			if m.Flaky {
				continue
			}
			all, some := true, false
			for i, a := range m.At {
				scenario, _, _ := strings.Cut(a, "/")
				judged := compared[scenario]
				if !m.hit[i] && judged {
					out = append(out, fmt.Sprintf("%s: %s at %s", k.ID, m.Key, a))
				}
				all, some = all && judged, some || m.hit[i]
			}
			for i, v := range m.Values {
				// Without any hit the places above already say it.
				if !m.hitValue[i] && all && some {
					out = append(out, fmt.Sprintf("%s: %s with tauri=%s gouri=%s", k.ID, m.Key, v[0], v[1]))
				}
			}
		}
	}
	return out
}
