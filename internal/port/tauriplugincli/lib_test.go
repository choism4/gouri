// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriplugincli

import (
	"encoding/json"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/plugincommand/plugintest"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// testdata/matches.json has what the plugin with clap 4.6.10 answers. The configurations and the arguments are random.
// It is a choice of 130,000 comparisons without a difference, except for configurations in which two arguments have one
// name. "\ue000" stands for the byte 0xff, which is no UTF-8.
func TestMatches(t *testing.T) {
	data, err := os.ReadFile("testdata/matches.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Config      json.RawMessage
		Name, About string
		Args        []string
		Err         *string // of config, or of the arguments
		OK          any
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		for i, a := range c.Args {
			c.Args[i] = strings.ReplaceAll(a, "\ue000", "\xff")
		}
		var conf config
		var found any
		err := json.Unmarshal(c.Config, &conf)
		if err == nil {
			var m Matches
			if m, err = getMatches(&conf, packageInfo{c.Name, c.About}, c.Args); err == nil {
				data, _ := json.Marshal(m)
				_ = json.Unmarshal(data, &found)
			}
		}
		if c.Err != nil && (err == nil || err.Error() != *c.Err) || c.Err == nil && (err != nil || !reflect.DeepEqual(found, c.OK)) {
			t.Errorf("%s %q:\n%v, %v\nwant %v, %v", c.Config, c.Args, found, err, c.OK, c.Err)
		}
	}
}

// clap panics where a flag has values, and the plugin does with "multiple".
func TestFlagWithValues(t *testing.T) {
	var conf config
	if err := json.Unmarshal([]byte(`{"args": [{"name": "a", "multiple": true}]}`), &conf); err != nil {
		t.Fatal(err)
	}
	if _, err := getMatches(&conf, packageInfo{}, []string{"app", "--a", "1"}); err == nil || err.Error() != "failed to parse arguments: Mismatch between definition and access of `a`." {
		t.Error(err)
	}
}

func TestInApplication(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	start := func(plugins tauriutils.PluginConfig) (*tauri.Plugin, *tauri.App, error) {
		p := Init()
		b, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Plugin(p)
		if err != nil {
			t.Fatal(err)
		}
		c := &tauri.Context{PackageInfo: tauriutils.PackageInfo{Name: "App", Description: "From the application"}}
		c.Config.Identifier = "com.example.cli"
		c.Config.Plugins = plugins
		app, err := b.Build(c)
		return p, app, err
	}
	for text, plugins := range map[string]tauriutils.PluginConfig{
		"invalid type: null, expected struct Config": nil,
		"unknown field `arg`, expected one of `description`, `long-description`, `longDescription`, `before-help`, `beforeHelp`, `after-help`, `afterHelp`, `args`, `subcommands`": {"cli": json.RawMessage(`{"arg": []}`)},
	} {
		if _, _, err := start(plugins); err == nil || !strings.HasSuffix(err.Error(), "Error deserializing 'plugins.cli' within your Tauri configuration: "+text) {
			t.Error(err)
		}
	}
	p, app, err := start(tauriutils.PluginConfig{"cli": json.RawMessage(`{"args": [{"name": "file", "index": 1, "takesValue": true}]}`)})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	args := os.Args
	defer func() { os.Args = args }()
	page := &plugintest.Page{Plugin: p}
	for arg, want := range map[string]string{
		"a.txt": `{"args":{"file":{"value":"a.txt","occurrences":1}},"subcommand":null}`,
		"-h":    `{"args":{"help":{"value":"From the application\n\nUsage: app [file]\n\nArguments:\n  [file]  \n\nOptions:\n  -h, --help     Print help\n  -V, --version  Print version\n","occurrences":0}},"subcommand":null}`,
		"-V":    `{"args":{"version":{"value":null,"occurrences":0}},"subcommand":null}`,
		"--x":   "error failed to parse arguments: error: unexpected argument '--x' found\n\n  tip: to pass '--x' as a value, use '-- --x'\n\nUsage: app [file]\n\nFor more information, try '--help'.\n",
	} {
		os.Args = []string{"/usr/bin/app", arg}
		if got := page.Call(t, "cli_matches", nil); got != want {
			t.Errorf("%s: %s, want %s", arg, got, want)
		}
	}
}
