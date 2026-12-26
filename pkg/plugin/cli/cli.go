// Package cli implements a command line parser plugin compatible with
// @tauri-apps/plugin-cli (tauri-plugin-cli): the arguments the app was
// started with are parsed against plugins.cli from the app configuration
// and returned to the webview as matches.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

const (
	// PluginName is the upstream plugin identifier.
	PluginName = "cli"

	CmdCliMatches = "plugin:cli|cli_matches"
)

// ArgData is one parsed argument (upstream parser.rs ArgData).
type ArgData struct {
	// Value is a bool for flags, a string for takesValue arguments, a list
	// of strings for multiple arguments, and null when absent.
	Value       any   `json:"value"`
	Occurrences uint8 `json:"occurrences"`
}

// SubcommandMatches is the matched subcommand (upstream SubcommandMatches).
type SubcommandMatches struct {
	Name    string  `json:"name"`
	Matches Matches `json:"matches"`
}

// Matches is the parse result (upstream parser.rs Matches).
type Matches struct {
	Args       map[string]ArgData `json:"args"`
	Subcommand *SubcommandMatches `json:"subcommand"`
}

// PackageInfo is the application information clap reports: Name is the
// command name, Description is the about text used when plugins.cli has no
// description.
type PackageInfo struct {
	Name        string
	Version     string
	Description string
}

// Option configures a Plugin.
type Option func(*Plugin)

// WithArgs replaces the process arguments (os.Args), argv[0] included.
func WithArgs(args []string) Option {
	return func(p *Plugin) { p.args = append([]string(nil), args...) }
}

// WithPackageInfo sets the command name, version and fallback description.
func WithPackageInfo(info PackageInfo) Option {
	return func(p *Plugin) { p.info = info }
}

// Plugin is the cli plugin.
type Plugin struct {
	cfg  *Config
	info PackageInfo
	args []string
}

// New creates the cli plugin for the given plugins.cli configuration.
func New(cfg *Config, opts ...Option) (*Plugin, error) {
	if cfg == nil {
		return nil, fmt.Errorf("%s: plugins.cli configuration is required", plugin.ErrCodeInvalidArgs)
	}
	p := &Plugin{cfg: cfg, args: os.Args}
	for _, o := range opts {
		if o != nil {
			o(p)
		}
	}
	return p, nil
}

// FromAppConfig reads plugins.cli, productName and version from the app
// configuration, like the upstream plugin reads its config and PackageInfo.
func FromAppConfig(app core.Config, opts ...Option) (*Plugin, error) {
	cfg, err := ParseConfig(app.PluginConfig(PluginName))
	if err != nil {
		return nil, err
	}
	info := PackageInfo{Name: app.ProductName, Version: app.Version}
	return New(cfg, append([]Option{WithPackageInfo(info)}, opts...)...)
}

// Name returns "cli".
func (p *Plugin) Name() string { return PluginName }

// Register binds plugin:cli|cli_matches on app.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", plugin.ErrCodeInvalidArgs)
	}
	portcommand.Plugin{To: app}.Bind(CmdCliMatches, p.handleMatches)
	return nil
}

// RegisterOnRouter binds plugin:cli|cli_matches on r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", plugin.ErrCodeInvalidArgs)
	}
	portcommand.Plugin{To: r}.Bind(CmdCliMatches, p.handleMatches)
	return nil
}

func (p *Plugin) handleMatches(context.Context, json.RawMessage) (any, error) {
	m, err := p.Matches()
	if err != nil {
		return nil, err
	}
	return m, nil
}

// Matches parses the process arguments (upstream Cli::matches).
func (p *Plugin) Matches() (*Matches, error) { return p.MatchesFrom(p.args) }

// MatchesFrom parses args, argv[0] included (upstream Cli::matches_from).
func (p *Plugin) MatchesFrom(args []string) (*Matches, error) {
	return GetMatches(p.cfg, p.info, args)
}

// GetMatches parses args against cfg (upstream parser.rs get_matches).
// -h/--help returns matches with only "help" holding the help text, and
// -V/--version returns matches with only "version".
func GetMatches(cfg *Config, info PackageInfo, args []string) (*Matches, error) {
	about := info.Description
	if cfg.Description != nil {
		about = *cfg.Description
	}
	argv0 := ""
	if len(args) > 0 {
		argv0, args = args[0], args[1:]
	}
	bin := binName(argv0, info.Name)
	root := buildCommand(info.Name, bin, bin, &about, cfg, nil, info.Version)
	out, err := parseCommand(root, args)
	if err != nil {
		var pe *parseError
		if errors.As(err, &pe) {
			switch {
			case pe.help:
				return &Matches{Args: map[string]ArgData{"help": {Value: pe.text}}}, nil
			case pe.version:
				return &Matches{Args: map[string]ArgData{"version": {}}}, nil
			}
		}
		return nil, fmt.Errorf("failed to parse arguments: %v", err)
	}
	return out.matches(), nil
}

func (p *parsed) matches() *Matches {
	m := &Matches{Args: map[string]ArgData{}}
	for i := range p.cmd.cfg.Args {
		a := &p.cmd.cfg.Args[i]
		var st *argState
		for s, x := range p.state {
			if s.id == a.Name && x.present {
				st = x
				break
			}
		}
		d := ArgData{}
		switch {
		case a.TakesValue && a.Multiple, a.Multiple:
			if st != nil {
				vals := append([]string{}, st.vals...)
				d = ArgData{Value: vals, Occurrences: uint8(len(vals))}
			}
		case a.TakesValue || a.Index != nil:
			if st != nil && len(st.vals) > 0 {
				d = ArgData{Value: st.vals[0], Occurrences: 1}
			}
		default:
			n := 0
			if st != nil {
				n = st.count
			}
			d = ArgData{Value: n > 0, Occurrences: uint8(n)}
		}
		m.Args[a.Name] = d
	}
	if p.sub != nil {
		m.Subcommand = &SubcommandMatches{Name: p.sub.cmd.name, Matches: *p.sub.matches()}
	}
	return m
}
