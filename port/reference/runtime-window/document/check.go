// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package document

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"time"
)

// How long nothing may happen before a step is over, and how long to wait at most.
var quiet, patience = 500 * time.Millisecond, 20 * time.Second

// checker is a Recorder for a system without a trace. It compares each step with what the port must give.
type checker struct {
	log func(string)

	mu     sync.Mutex
	steps  []Step
	name   string
	events []string
	facts  map[string]any
	last   time.Time
}

// Check writes "PASS step" or "FAIL step" with the reason for each step, and for the number of values.
func Check(log func(string)) Recorder {
	return &checker{log: log, steps: Steps(), name: "launch", facts: map[string]any{}, last: time.Now()}
}

func plain(v any) (out any) {
	if err := json.Unmarshal(must(json.Marshal(v)), &out); err != nil {
		panic(err)
	}
	return
}

func (c *checker) Event(name string, _ any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events, c.last = append(c.events, name), time.Now()
}

func (c *checker) Fact(name string, value any, err error) {
	if err != nil {
		value = "(error)"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.facts[name] = plain(value)
	if name == "values" { // the last one, as the application ends without another step
		c.verdict("values", map[string]any{"values": Values})
	}
}

func (c *checker) verdict(name string, want map[string]any) {
	for fact, value := range want {
		if got, ok := c.facts[fact]; !ok || !reflect.DeepEqual(got, plain(value)) {
			c.log(fmt.Sprintf("FAIL %s: %s is %v, not %v", name, fact, got, value))
			return
		}
	}
	c.log("PASS " + name)
}

func (c *checker) Cut(next string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	want := map[string]any{}
	if i := slices.IndexFunc(c.steps, func(s Step) bool { return s.Name == c.name }); i >= 0 {
		if want = c.steps[i].Want(true); want == nil {
			want = map[string]any{}
		}
		want["eval"] = "ok"
	}
	c.verdict(c.name, want)
	c.name, c.events, c.facts, c.last = next, nil, map[string]any{}, time.Now()
}

func (c *checker) Settle(event string) {
	for begin := time.Now(); time.Since(begin) < patience; time.Sleep(20 * time.Millisecond) {
		c.mu.Lock()
		over := slices.Contains(c.events, event) && time.Since(c.last) > quiet
		c.mu.Unlock()
		if over {
			return
		}
	}
	c.log("FAIL " + c.name + ": no " + event)
}
