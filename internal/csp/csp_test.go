package csp

import "testing"

func TestAllowCommands(t *testing.T) {
	for policy, want := range map[string]string{
		"default-src 'self' gouri: 'unsafe-inline'":                     "default-src 'self' gouri: 'unsafe-inline'; connect-src 'self' gouri: 'unsafe-inline' ipc: http://ipc.localhost",
		"default-src 'self'; Connect-Src gouri: https://a.example; x-y": "default-src 'self'; connect-src gouri: https://a.example ipc: http://ipc.localhost; x-y",
		"connect-src gouri:":                       "connect-src gouri: ipc: http://ipc.localhost",
		"connect-src gouri: IPC:":                  "connect-src gouri: IPC:",
		"default-src gouri:; connect-src 'none'":   "default-src gouri:; connect-src 'none'",
		"default-src 'self' ipc: ":                 "default-src 'self' ipc: ",
		"default-src 'self'; img-src gouri:":       "default-src 'self'; img-src gouri:",
		"script-src 'self'":                        "script-src 'self'",
		"default-src 'self' gouri://localhost; ; ": "default-src 'self' gouri://localhost; ; ",
		"": "",
	} {
		if got := AllowCommands(policy); got != want {
			t.Errorf("%q becomes %q, want %q", policy, got, want)
		}
	}
}
