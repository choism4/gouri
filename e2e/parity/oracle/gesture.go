package oracle

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// A gesture is one injected input without what may differ between two runs of the
// same trial: the time and, for the pointer, the place. "click 0 x2", "press
// Escape mod 0" and "chord c mod 2" are gestures.
var (
	recordedInput = regexp.MustCompile(`^\d+ (.+)$`)
	atPlace       = regexp.MustCompile(`^(move|(?:down|drag|up|click) \d) ` + number + `,` + number + `( x\d+)?$`)
	pointer       = regexp.MustCompile(`^(?:move|(?:down|drag|up) \d|click \d x[1-9]\d*)$`)
	keyboard      = regexp.MustCompile(`^(?:press [A-Za-z0-9]+ mod \d+|chord \S mod \d+|type "(?:[^"\\]|\\.)+")$`)
)

const number = `-?\d+(?:\.\d+)?(?:e[+-]\d+)?`

// gesture reads a line the recorder wrote. Every line must be read to its end: an
// input that failed, or one nobody understands, is no evidence of anything.
func gesture(line string) (string, bool) {
	m := recordedInput.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}
	if p := atPlace.FindStringSubmatch(m[1]); p != nil {
		g := p[1] + p[2]
		return g, pointer.MatchString(g)
	}
	return m[1], keyboard.MatchString(m[1])
}

// injected compares everything that was injected in a step with everything that
// was planned, in order. Moves in a row are one motion, and so are drags: how many
// points it has says nothing about the trial.
func (e Effect) injected(s *Step) (out []string) {
	var got []string
	for _, line := range s.Inputs {
		g, ok := gesture(line)
		if !ok {
			out = append(out, fmt.Sprintf("the input %.80q is not one the recorder completed", line))
			continue
		}
		if n := len(got); n > 0 && got[n-1] == g && (g == "move" || strings.HasPrefix(g, "drag ")) {
			continue
		}
		got = append(got, g)
	}
	if len(out) == 0 && !slices.Equal(got, e.Inputs) {
		out = append(out, fmt.Sprintf("the injected input is [%s], planned was [%s]", strings.Join(got, ", "), strings.Join(e.Inputs, ", ")))
	}
	return out
}
