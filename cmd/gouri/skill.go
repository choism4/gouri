package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/choism4/gouri/pkg/migrate"
)

// RunSkill executes the `gouri skill` subcommand (`install` and `print`).
func RunSkill(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printSkillUsage(stdout)
		return nil
	}

	sub := args[0]
	if sub == "-h" || sub == "--help" || sub == "help" {
		printSkillUsage(stdout)
		return nil
	}

	switch sub {
	case "install":
		return runSkillInstall(args[1:], stdout, stderr)
	case "print":
		return runSkillPrint(args[1:], stdout, stderr)
	default:
		printSkillUsage(stderr)
		return fmt.Errorf("unknown skill subcommand %q (expected install or print)", sub)
	}
}

func printSkillUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  gouri skill install [--target all|claude|agents] [--local] [--dir <custom-dir>] [--json]")
	fmt.Fprintln(w, "  gouri skill print")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  install    Install the embedded tauri-to-gouri SKILL.md for AI coding agents")
	fmt.Fprintln(w, "  print      Print the embedded tauri-to-gouri SKILL.md to stdout")
}

func runSkillInstall(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("skill install", flag.ContinueOnError)
	fs.SetOutput(stderr)

	target := fs.String("target", "all", "Agent skill directories to install into: all, claude, or agents")
	local := fs.Bool("local", false, "Install into the current working directory (.claude/skills and .agents/skills) instead of HOME")
	dir := fs.String("dir", "", "Install directly into <dir>/tauri-to-gouri/SKILL.md")
	jsonOut := fs.Bool("json", false, "Emit structured JSON installation report to stdout")

	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: gouri skill install [--target all|claude|agents] [--local] [--dir <custom-dir>] [--json]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Installs the built-in tauri-to-gouri SKILL.md into ~/.claude/skills and ~/.agents/skills by default.")
		fs.PrintDefaults()
	}

	reordered := reorderFlagsFirst(args, map[string]bool{
		"target": true,
		"dir":    true,
	})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if len(fs.Args()) > 0 {
		return fmt.Errorf("unexpected extra arguments: %s", strings.Join(fs.Args(), " "))
	}

	report, err := migrate.InstallSkill(migrate.SkillInstallOptions{
		Target: *target,
		Local:  *local,
		Dir:    *dir,
	})
	if err != nil {
		return err
	}

	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}

	printSkillInstallSummary(stdout, report)
	return nil
}

func runSkillPrint(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("skill print", flag.ContinueOnError)
	fs.SetOutput(stderr)

	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: gouri skill print")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Prints the embedded tauri-to-gouri SKILL.md to stdout.")
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if len(fs.Args()) > 0 {
		return fmt.Errorf("unexpected extra arguments: %s", strings.Join(fs.Args(), " "))
	}

	_, err := stdout.Write(migrate.SkillContent())
	return err
}

func printSkillInstallSummary(w io.Writer, r migrate.SkillInstallReport) {
	fmt.Fprintf(w, "Installed %s skill (%s, target=%s):\n", r.Skill, r.Scope, r.Target)
	for _, p := range r.InstalledPaths {
		fmt.Fprintf(w, "  - %s\n", p)
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Run in your coding agent:")
	fmt.Fprintf(w, "  %s\n", r.AgentPrompt)
}
