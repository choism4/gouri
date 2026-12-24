package oracle

import (
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

func committedRules(t *testing.T, goos string) *Rules {
	t.Helper()
	data, err := os.ReadFile("../allowed.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := ParseRules(data, goos)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func resized(w, h float64) Event {
	return Event{Name: "resize", Data: facts{"w": w, "h": h, "trusted": true}}
}

// scaled is a run of native-view-dpi that saw these events when the scale rose.
func scaled(runtime string, n int, events ...Event) *Trace {
	s := step("scale-up", facts{"native.main.nativeViews.own.rect[0]": 75.0})
	s.Streams["dom:main"] = events
	t := traceOf(runtime, n, s)
	t.Scenario = "native-view-dpi"
	return t
}

// TestOnlyTheMiddleResizeMayBeMissing plants everything but that beside each of
// the two forms that Tauri has.
func TestOnlyTheMiddleResizeMayBeMissing(t *testing.T) {
	first, middle, last := resized(952, 669), resized(952, 670), resized(762, 536)
	focus := Event{Name: "window-focus", Data: facts{"trusted": true}}
	forms := [][]Event{{first, middle, last}, {first, last}}
	r := committedRules(t, "windows")
	for _, tauri := range forms {
		ref := scaled("tauri", 1, tauri...)
		for _, gouri := range forms {
			if d := diffs(r, ref, scaled("gouri", 1, gouri...)); len(d) != 0 {
				t.Errorf("tauri %v, gouri %v: %v", tauri, gouri, d)
			}
		}
		for name, gouri := range map[string][]Event{
			"twice":                     {first, middle, middle, last},
			"another height":            {first, resized(952, 671), last},
			"another width":             {first, resized(951, 670), last},
			"the first one twice":       {first, first, last},
			"not trusted":               {first, {Name: "resize", Data: facts{"w": 952.0, "h": 670.0, "trusted": false}}, last},
			"the middle one too early":  {middle, first, last},
			"the middle one at the end": {first, last, middle},
			"no first one":              {middle, last},
			"no last one":               {first, middle},
			"another last one":          {first, middle, resized(762, 535)},
			"another last one alone":    {first, resized(762, 535)},
			"the last one twice":        {first, middle, last, last},
			"a focus in between":        {first, middle, focus, last},
			"none":                      {},
		} {
			if d := diffs(r, ref, scaled("gouri", 1, gouri...)); len(d) == 0 {
				t.Errorf("%s was accepted beside %v", name, tauri)
			}
		}
		moved := scaled("gouri", 1, forms[1]...)
		moved.Steps[0].Facts["native.main.nativeViews.own.rect[0]"] = 76.0
		if d := diffs(r, ref, moved); len(d) != 1 || d[0].Key != "native.main.nativeViews.own.rect[0]" {
			t.Errorf("a native view at another place: %v", d)
		}
	}
	// The place among other events is compared as well.
	if d := diffs(r, scaled("tauri", 1, first, middle, last, focus), scaled("gouri", 1, focus, first, last)); len(d) == 0 {
		t.Error("another event before the resizes instead of after them was accepted")
	}
	elsewhere := scaled("tauri", 1, forms[0]...)
	elsewhere.Steps[0].Name = "click-own"
	other := scaled("gouri", 1, forms[1]...)
	other.Steps[0].Name = "click-own"
	if d := diffs(r, elsewhere, other); len(d) == 0 {
		t.Error("a missing resize in another step was accepted")
	}
}

// TestAnEventThatNeverComesIsNoticed: run by run it may be missing, but Gouri has
// to send it about as often as Tauri.
func TestAnEventThatNeverComesIsNoticed(t *testing.T) {
	up := []Event{resized(952, 669), resized(952, 670), resized(762, 536)}
	back := []Event{resized(608, 448), resized(608, 448), resized(760, 560)}
	// Each letter is a run: "b" sent the event in both steps, "u" when the scale
	// rose, "d" when it fell, "-" never.
	runs := func(runtime, sent string) []*Trace {
		var out []*Trace
		events := func(three []Event, there bool) []Event {
			if there {
				return three
			}
			return []Event{three[0], three[2]}
		}
		for i, c := range sent {
			s1, s2 := step("scale-up", nil), step("scale-back", nil)
			s1.Streams["dom:main"] = events(up, c == 'b' || c == 'u')
			s2.Streams["dom:main"] = events(back, c == 'b' || c == 'd')
			r := traceOf(runtime, i+1, s1, s2)
			r.Scenario = "native-view-dpi"
			out = append(out, r)
		}
		return out
	}
	for _, c := range []struct {
		tauri, gouri string
		steps        []string // that differ
	}{
		{"bbb", "---", nil},
		{"bbbbb", "-----", []string{"scale-up", "scale-back", "scale-up + scale-back"}},
		{"bbuuudddd--", "-----------", []string{"scale-up + scale-back"}},
		{"bbbbbbbbud", "dddddddddd", []string{"scale-up", "scale-up + scale-back"}},
		{"bbbbbbbbud", "bbbbbbbbud", nil},
		{"bbbbbuuddd", "bbbbbbuu--", nil},
		{"----------", "bbbbbbbbbb", []string{"scale-up", "scale-back", "scale-up + scale-back"}},
	} {
		res := Result{}
		res.compare(committedRules(t, "windows"), nil, runs("tauri", c.tauri), runs("gouri", c.gouri), map[string]bool{})
		var steps []string
		for _, d := range res.Diffs {
			steps = append(steps, d.Step)
		}
		want := Same
		if len(c.steps) > 0 {
			want = Different
		}
		if res.Status != want || !slices.Equal(steps, c.steps) {
			t.Errorf("%s against %s is %s: %v", c.tauri, c.gouri, res.Status, res.Diffs)
		}
	}
	res := Result{Name: "native-view-dpi"}
	res.compare(committedRules(t, "windows"), nil, runs("tauri", "bbuuudddd-"), runs("gouri", "bbbbbbu---"), map[string]bool{})
	md := (&Report{OS: "windows", Results: []Result{res}}).Markdown()
	for _, row := range []string{
		"| native-view-dpi | scale-up | `dom:main.resize` | 5 of 10 | 7 of 10 | 0.650 |",
		"| native-view-dpi | scale-back | `dom:main.resize` | 6 of 10 | 6 of 10 | 1.000 |",
		"| native-view-dpi | scale-up + scale-back | `dom:main.resize` | 11 of 20 | 13 of 20 | ",
	} {
		if !strings.Contains(md, row) {
			t.Errorf("no row %q in\n%s", row, md)
		}
	}
}

func TestChanceIsExact(t *testing.T) {
	runs := func(ones, n int) []int { return append(slices.Repeat([]int{1}, ones), make([]int, n-ones)...) }
	for _, c := range []struct {
		a, b []int
		want float64
	}{
		// Fisher's exact test.
		{runs(3, 3), runs(0, 3), 0.1}, {runs(7, 10), runs(0, 10), 0.003096}, {runs(6, 10), runs(0, 10), 0.010836},
		{runs(5, 10), runs(10, 10), 0.032508}, {runs(8, 10), runs(6, 10), 0.628483}, {runs(4, 9), runs(4, 9), 1}, {runs(0, 4), runs(0, 4), 1},
		// Eight runs with something and twelve without: 2 * C(12,2) / C(20,10).
		{[]int{2, 2, 1, 1, 1, 1, 1, 1, 0, 0}, runs(0, 10), 132.0 / 184756},
	} {
		if got := chance(c.a, c.b); math.Abs(got-c.want) > 1e-5 {
			t.Errorf("%v against %v: %f, want %f", c.a, c.b, got, c.want)
		}
	}
}

// TestSkippedRulesNameThreeEvents: the rule needs a neighbour on both sides.
func TestSkippedRulesNameThreeEvents(t *testing.T) {
	event := func(w string) string { return `{"name":"resize","data":{"w":` + w + `}}` }
	parse := func(keys, sequences string) error {
		_, err := ParseRules([]byte(`[{"id":"X","os":"*","at":["s/a"],"keys":`+keys+`,"kind":"skipped","sequences":`+sequences+`,`+reason+`}]`), "darwin")
		return err
	}
	if err := parse(`["page.resize"]`, `[[`+event("1")+`,`+event("1")+`,`+event("2")+`]]`); err != nil {
		t.Error(err)
	}
	for name, c := range map[string][2]string{
		"two events":            {`["page.resize"]`, `[[` + event("1") + `,` + event("2") + `]]`},
		"four events":           {`["page.resize"]`, `[[` + strings.Join(slices.Repeat([]string{event("1")}, 4), ",") + `]]`},
		"two sequences":         {`["page.resize"]`, `[[` + event("1") + `,` + event("1") + `,` + event("2") + `],[` + event("1") + `,` + event("1") + `,` + event("3") + `]]`},
		"a last one like it":    {`["page.resize"]`, `[[` + event("1") + `,` + event("2") + `,` + event("2") + `]]`},
		"a foreign event":       {`["page.resize"]`, `[[` + event("1") + `,{"name":"blur"},` + event("2") + `]]`},
		"another key beside it": {`["page.resize","page.blur"]`, `[[` + event("1") + `,` + event("1") + `,` + event("2") + `]]`},
		"a pattern":             {`["page*.resize"]`, `[[` + event("1") + `,` + event("1") + `,` + event("2") + `]]`},
	} {
		if parse(c[0], c[1]) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
