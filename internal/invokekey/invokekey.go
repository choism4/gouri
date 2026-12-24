// Package invokekey holds the key that ties a call to the script the runtime
// injected. The key is random and new on every application start. Only the
// injected script knows it, and it sends it with every request and message, so
// a navigation, an image or a frame of another site cannot make a call. Tauri
// uses the same rule (Tauri-Invoke-Key).
package invokekey

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

// Field is the name of the key in a message; requests use a header.
const Field = "__GOURI_INVOKE_KEY__"

// Placeholder stands for the key in the script sources.
const Placeholder = "__GOURI_INVOKE_KEY_VALUE__"

var (
	// ErrMissing also tells a page with an older copy of the bridge script what
	// to do; such a copy sends no key.
	ErrMissing = errors.New("the call carries no invoke key; the page uses an outdated copy of the bridge script, " +
		"remove the copy and call window.__GOURI__ or @tauri-apps/api, which the runtime connects")
	// ErrWrong is returned for a key of another application start.
	ErrWrong = errors.New("the call carries a wrong invoke key; reload the page")
)

// Value returns the key of this application start.
var Value = sync.OnceValue(func() string {
	var raw [16]byte
	// crypto/rand.Read never fails; it ends the program instead.
	_, _ = rand.Read(raw[:])
	return hex.EncodeToString(raw[:])
})

// Check compares the key a call carries.
func Check(got string) error {
	if got == "" {
		return ErrMissing
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(Value())) != 1 {
		return ErrWrong
	}
	return nil
}

// CheckMessage compares the key of a message, a JSON object.
func CheckMessage(raw []byte) error {
	var message struct {
		Key string `json:"__GOURI_INVOKE_KEY__"`
	}
	if err := json.Unmarshal(raw, &message); err != nil {
		return ErrMissing
	}
	return Check(message.Key)
}

// Script puts the key into a script source.
func Script(source string) string {
	return strings.ReplaceAll(source, Placeholder, Value())
}

// Message adds the key to a message, as the injected script does. Tests use it.
func Message(raw string) []byte {
	return []byte(strings.Replace(raw, "{", `{"`+Field+`":"`+Value()+`",`, 1))
}
