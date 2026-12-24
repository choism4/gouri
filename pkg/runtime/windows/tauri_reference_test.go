package windows_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// referenceDir holds the scenarios and what Tauri did with them.
const referenceDir = "../../../port/reference/windows-window"

func referenceLines(t *testing.T, file string) []string {
	t.Helper()
	lines, err := readReference(file)
	if err != nil {
		t.Fatal(err)
	}
	return lines
}

func readReference(file string) (lines []string, err error) {
	b, err := os.ReadFile(filepath.Join(referenceDir, file))
	if err != nil {
		return nil, err
	}
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			lines = append(lines, l)
		}
	}
	return lines, nil
}

// refScenario is one line of scenarios.txt with the lines Tauri produced for it, one
// for its creation and one for every step.
type refScenario struct {
	name, options string
	steps         []string
	want          []string
}

// parseReference joins scenarios.txt and tauri.txt. Every step must have been recorded
// and every recorded line must belong to a step, in the same order.
func parseReference(scenarios, recorded []string) ([]refScenario, error) {
	var out []refScenario
	for _, line := range scenarios {
		head, steps, _ := strings.Cut(line, ": ")
		name, options, _ := strings.Cut(head, " [")
		s := refScenario{name: name, options: strings.TrimSuffix(options, "]"), steps: strings.Split(steps, " | ")}
		for _, step := range append([]string{"created"}, s.steps...) {
			prefix := name + " | " + step + " | "
			if len(recorded) == 0 {
				return nil, fmt.Errorf("the recording ends before %q", prefix)
			}
			if !strings.HasPrefix(recorded[0], prefix) {
				return nil, fmt.Errorf("the recording has %q where %q belongs", recorded[0], prefix)
			}
			s.want = append(s.want, recorded[0])
			recorded = recorded[1:]
		}
		out = append(out, s)
	}
	if len(recorded) > 0 {
		return nil, fmt.Errorf("the recording has %d lines too many, the first is %q", len(recorded), recorded[0])
	}
	return out, nil
}

// without drops the steps for which skip is true and what was recorded for them.
func (s refScenario) without(skip func(i int, step string) bool) refScenario {
	r := s
	r.steps, r.want = nil, s.want[:1:1]
	for i, step := range s.steps {
		if !skip(i, step) {
			r.steps = append(r.steps, step)
			r.want = append(r.want, s.want[i+1])
		}
	}
	return r
}

// referenceDiff lists every difference between two recordings of one scenario. A line
// that only one of them has is a difference.
func referenceDiff(got, want []string) (out []string) {
	for i := 0; i < max(len(got), len(want)); i++ {
		g, w := "(nothing)", "(nothing)"
		if i < len(got) {
			g = got[i]
		}
		if i < len(want) {
			w = want[i]
		}
		if g != w {
			out = append(out, "\nGouri "+g+"\nTauri "+w)
		}
	}
	return out
}

func TestTauriReferenceIsComplete(t *testing.T) {
	all, err := parseReference(referenceLines(t, "scenarios.txt"), referenceLines(t, "tauri.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		t.Fatal("no scenarios")
	}
}

func TestReferenceComparison(t *testing.T) {
	scenarios := []string{"a: show | hide", "b [hidden]: show"}
	recorded := []string{"a | created | 1", "a | show | 2", "a | hide | 3", "b | created | 4", "b | show | 5"}
	all, err := parseReference(scenarios, recorded)
	if err != nil || len(all) != 2 || all[1].options != "hidden" {
		t.Fatalf("parsed %+v, %v", all, err)
	}
	drop := func(l []string, i int) []string { return append(append([]string(nil), l[:i]...), l[i+1:]...) }
	for i := range recorded {
		if _, err := parseReference(scenarios, drop(recorded, i)); err == nil {
			t.Errorf("no error without %q", recorded[i])
		}
	}
	for i := range scenarios {
		if _, err := parseReference(drop(scenarios, i), recorded); err == nil {
			t.Errorf("no error without the scenario %q", scenarios[i])
		}
	}
	if _, err := parseReference([]string{"a: show", scenarios[1]}, recorded); err == nil {
		t.Error("no error without the last step of a scenario")
	}

	want := all[0].want
	if d := referenceDiff(want, want); len(d) != 0 {
		t.Errorf("equal recordings differ: %q", d)
	}
	for name, got := range map[string][]string{
		"last step missing": want[:2],
		"nothing recorded":  nil,
		"one step more":     append(append([]string(nil), want...), "a | show | 6"),
		"other state":       {want[0], "a | show | x", want[2]},
	} {
		if len(referenceDiff(got, want)) == 0 {
			t.Errorf("%s: no difference", name)
		}
	}

	short := all[0].without(func(_ int, step string) bool { return step == "show" })
	if !reflect.DeepEqual(short.steps, []string{"hide"}) || !reflect.DeepEqual(short.want, []string{recorded[0], recorded[2]}) {
		t.Errorf("without show: %+v", short)
	}
	if !reflect.DeepEqual(all[0].want, recorded[:3]) {
		t.Errorf("without changed the scenario itself: %q", all[0].want)
	}
}
