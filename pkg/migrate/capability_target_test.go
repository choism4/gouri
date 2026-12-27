package migrate

import (
	"strings"
	"testing"
)

func TestCapabilityTarget(t *testing.T) {
	for _, tc := range []struct{ id, target string }{
		{"allow-print-report", "app:print_report"}, {"allow-other", ""},
		{"deny-print-report", "app:print_report"},
		{"http:default", "plugin:http"}, {"http:allow-fetch", "plugin:http|fetch"},
		{"http:deny-fetch", "plugin:http"}, {"http:allow-not-real", ""},
		{"store:default", "plugin:store"}, {"log:default", "plugin:log"},
	} {
		target, known, note := capabilityTarget(tc.id, []string{"print_report"})
		if target != tc.target || known != (tc.target != "") || note == "" {
			t.Errorf("%s: %q %t %s", tc.id, target, known, note)
		}
		if strings.Contains(tc.id, ":deny-") && !strings.Contains(note, "Deny") {
			t.Errorf("%s: %s", tc.id, note)
		}
	}
}
