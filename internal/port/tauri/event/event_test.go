// Tests written for the Go translation; upstream has none for these rules.

package event

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

var candidates = []Target{
	{Kind: KindAny}, {Kind: KindApp},
	{Kind: KindAnyLabel, Label: "a"}, {Kind: KindWindow, Label: "a"}, {Kind: KindWebview, Label: "a"}, {Kind: KindWebviewWindow, Label: "a"},
	{Kind: KindAnyLabel, Label: "b"}, {Kind: KindWindow, Label: "b"}, {Kind: KindWebview, Label: "b"}, {Kind: KindWebviewWindow, Label: "b"},
}

// Which listeners an event reaches. A listener without a target (Any) is always one.
func TestFilters(t *testing.T) {
	for _, c := range []struct {
		name   string
		filter Filter
		want   string
	}{
		{"emit", nil, "Any App AnyLabel:a Window:a Webview:a WebviewWindow:a AnyLabel:b Window:b Webview:b WebviewWindow:b"},
		{"to app", ToTarget(Target{Kind: KindApp}), "Any App"},
		{"to label", ToTarget(Target{Kind: KindAnyLabel, Label: "a"}), "Any AnyLabel:a Window:a Webview:a WebviewWindow:a"},
		{"to window", ToTarget(Target{Kind: KindWindow, Label: "a"}), "Any AnyLabel:a Window:a"},
		{"to webview", ToTarget(Target{Kind: KindWebview, Label: "a"}), "Any AnyLabel:a Webview:a"},
		{"to webview window", ToTarget(Target{Kind: KindWebviewWindow, Label: "a"}), "Any AnyLabel:a WebviewWindow:a"},
		{"window event", ToWindow("a"), "Any Window:a WebviewWindow:a"},
	} {
		var got []string
		for _, target := range candidates {
			if matchAnyOrFilter(target, c.filter) {
				s := string(target.Kind)
				if target.Label != "" {
					s += ":" + target.Label
				}
				got = append(got, s)
			}
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s reaches %s, want %s", c.name, s, c.want)
		}
	}
}

func TestNames(t *testing.T) {
	for _, ok := range []string{"a", "tauri://focus", "a-b/c:d_e", "Ä"} {
		if _, err := NewName(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"a b", "a'b", "a.b", `a\`, "a\n", "a]"} {
		if _, err := NewName(bad); err == nil {
			t.Errorf("%q is accepted; it ends up inside a script", bad)
		}
	}
}

func TestTargetJSON(t *testing.T) {
	for _, target := range candidates {
		b, err := json.Marshal(target)
		if err != nil {
			t.Fatal(err)
		}
		var got Target
		if err := json.Unmarshal(b, &got); err != nil || got != target {
			t.Errorf("%s became %+v, %v", b, got, err)
		}
	}
	var got Target
	if err := json.Unmarshal([]byte(`{"kind":"Nowhere"}`), &got); err == nil {
		t.Error("an unknown kind is accepted")
	}
}

func TestListeners(t *testing.T) {
	var scripts []string
	page := func(label string) Webview {
		return Webview{Label: label, Eval: func(js string) error { scripts = append(scripts, label+" "+js); return nil }}
	}
	var l Listeners
	name, _ := NewName("news")
	listen := func(w Webview, target Target) ID {
		t.Helper()
		id, err := l.Listen(w, name, target, 7)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := page("a"), page("b")
	first := listen(a, Target{Kind: KindAny})
	second := listen(a, Target{Kind: KindWindow, Label: "b"})
	listen(b, Target{Kind: KindWindow, Label: "a"})
	if len(scripts) != 3 || !strings.Contains(scripts[1], `target: {"kind":"Window","label":"b"}`) || !strings.Contains(scripts[1], "handlerId: 7") {
		t.Fatalf("scripts = %q", scripts)
	}

	emit := func(filter Filter) string {
		t.Helper()
		scripts = nil
		if err := l.EmitJS([]Webview{a, b}, EmitArgs{Event: name, Payload: "\"\u2028\""}, filter); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range scripts {
			if strings.Contains(s, "\u2028") {
				t.Errorf("a line separator is left in %q", s)
			}
			got = append(got, s[:1]+s[strings.LastIndex(s, "["):strings.LastIndex(s, "]")+1])
		}
		return strings.Join(got, " ")
	}
	if got := emit(nil); got != "a[0,1] b[2]" {
		t.Errorf("emit ran %s", got)
	}
	if got := emit(ToWindow("b")); got != "a[0,1]" {
		t.Errorf("event of window b ran %s", got)
	}
	if got := emit(ToWindow("c")); got != "a[0]" {
		t.Errorf("event of window c ran %s", got)
	}
	l.Unlisten(name, first)
	if got := emit(ToWindow("c")); got != "" {
		t.Errorf("a page without a matching listener ran %s", got)
	}
	if !l.HasJSListener(name, ToWindow("b")) {
		t.Error("the second listener is gone too")
	}
	l.Unlisten(name, second)
	l.RemoveWebview("b")
	if got := emit(nil); got != "" {
		t.Errorf("after everybody left: %s", got)
	}

	// A page that cannot run the script is not registered.
	broken := Webview{Label: "x", Eval: func(string) error { return errors.New("gone") }}
	if _, err := l.Listen(broken, name, Target{Kind: KindAny}, 1); err == nil || l.HasJSListener(name, func(Target) bool { return true }) {
		t.Errorf("err = %v, registered anyway", err)
	}
}
