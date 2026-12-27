package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

type exitCodeError struct {
	code int
	err  error
}

func (e exitCodeError) Error() string { return e.err.Error() }
func (e exitCodeError) Unwrap() error { return e.err }
func (e exitCodeError) ExitCode() int { return e.code }

const cliVersion = "v0.8.0"

// defaultGouriRepo can be injected at link time via:
// -ldflags "-X main.defaultGouriRepo=/abs/path/to/gouri"
var defaultGouriRepo string

type subcommandHandler func(args []string, stdout, stderr io.Writer) error

var subcommands = map[string]subcommandHandler{
	"migrate": RunMigrate,
	"init":    RunInit,
	"dev":     RunDev,
	"build":   RunBuild,
	"signer":  RunSigner,
	"skill":   RunSkill,
	"version": RunVersion,
}

func main() {
	handled, err := runnerEntry()
	if !handled {
		err = dispatch(os.Args[1:], os.Stdout, os.Stderr)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "gouri: %v\n", err)
		var ec interface{ ExitCode() int }
		if errors.As(err, &ec) {
			os.Exit(ec.ExitCode())
		}
		os.Exit(1)
	}
}

func dispatch(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printUsage(stdout)
		return nil
	}

	cmd := args[0]
	if cmd == "-h" || cmd == "--help" || cmd == "help" {
		printUsage(stdout)
		return nil
	}

	handler, ok := subcommands[cmd]
	if !ok {
		printUsage(stderr)
		return exitCodeError{code: 2, err: fmt.Errorf("unknown subcommand %q", cmd)}
	}
	return handler(args[1:], stdout, stderr)
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, "Gouri CLI (%s)\n", cliVersion)
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  gouri <command> [arguments]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Available commands:")
	fmt.Fprintln(w, "  migrate    Migrate a Tauri project (config, capabilities, commands) to Gouri")
	fmt.Fprintln(w, "  init       Scaffold a new buildable Gouri desktop application")
	fmt.Fprintln(w, "  dev        Build and run a Gouri application with watch reload or --smoke-test")
	fmt.Fprintln(w, "  build      Compile a Zero-Cgo binary and package a native desktop bundle")
	fmt.Fprintln(w, "  signer     Generate updater signing keys and sign files (tauri signer compatible)")
	fmt.Fprintln(w, "  skill      Install or print the built-in tauri-to-gouri coding-agent skill")
	fmt.Fprintln(w, "  version    Print Gouri CLI version and built-in repository path")
}

// RunVersion executes the `gouri version` subcommand.
func RunVersion(_ []string, stdout, _ io.Writer) error {
	fmt.Fprintf(stdout, "gouri %s\n", cliVersion)
	if repo := strings.TrimSpace(defaultGouriRepo); repo != "" {
		fmt.Fprintf(stdout, "defaultGouriRepo: %s\n", repo)
	}
	return nil
}
