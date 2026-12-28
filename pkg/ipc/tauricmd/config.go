package tauricmd

import (
	"context"
	"encoding/json"
)

// Config holds the JSON representation of a tauri::Config result.
// The original tauri-utils version determines which fields are present.
type Config = json.RawMessage

// CurrentConfig returns an independent snapshot for the invoking desktop
// command, corresponding to app.config() in an app using generate_context!.
// It does not register a command or send any settings to the frontend.
func CurrentConfig(ctx context.Context) (Config, error) {
	w, err := commandWindow(ctx)
	if err != nil {
		return nil, err
	}
	return w.CommandConfigJSON()
}
