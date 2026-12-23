// Original smoke fixture. The tiny wire format is private to this example.
package main

import (
	_ "embed"
	"encoding/json"
)

//go:embed index.html
var page string

func invoke(raw string) string {
	var req struct{ Cmd, Value string }
	if json.Unmarshal([]byte(raw), &req) != nil {
		return "invalid"
	}
	switch req.Cmd {
	case "echo":
		if req.Value == "hello" {
			return `{"result":"hello"}
{"event":"pulse","payload":42}`
		}
	case "report":
		if req.Value == "hello/42 tall" || req.Value == "hello/42 wide" {
			return "PASS " + req.Value
		}
	}
	return "invalid"
}

func main() {}
