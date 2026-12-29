// Package tauriguest selects the original global JS of an imported Tauri plugin.
package tauriguest

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"io"
	"strings"
	"sync"
)

// Each plugin has one gzip stream so the shared parts of its releases
// compress together. Unchanged releases use the plugin's built-in script.
//
//go:embed scripts/*.json.gz
var scripts embed.FS

var archives sync.Map // plugin name -> func() map[release]script

// Script returns the published api-iife.js, or the plugin's built-in script
// for an unchanged, unknown or unlocked release.
func Script(plugin, version, current string) string {
	if version == "" || plugin == "" || strings.Contains(plugin, "/") {
		return current
	}
	get, loaded := archives.Load(plugin)
	if !loaded {
		file := "scripts/" + plugin + ".json.gz"
		compressed, err := scripts.ReadFile(file)
		if err != nil {
			return current
		}
		get, _ = archives.LoadOrStore(plugin, sync.OnceValue(func() map[string]string {
			return readScripts(compressed)
		}))
	}
	if script, ok := get.(func() map[string]string)()[version]; ok {
		return script
	}
	return current
}

func readScripts(compressed []byte) map[string]string {
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		panic(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		panic(err)
	}
	var groups []struct {
		Versions []string
		Script   string
	}
	if err := json.Unmarshal(data, &groups); err != nil {
		panic(err)
	}
	out := make(map[string]string)
	for _, group := range groups {
		for _, v := range group.Versions {
			out[v] = group.Script
		}
	}
	return out
}
