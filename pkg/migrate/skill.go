package migrate

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// SkillName is the canonical name of the Tauri-to-Gouri coding-agent skill.
	SkillName = "tauri-to-gouri"
	// SkillFileName is the skill markdown filename expected by coding agents.
	SkillFileName = "SKILL.md"
	// SkillInstallCommand is the CLI command that installs the built-in skill.
	SkillInstallCommand = "gouri skill install"
	// DefaultSkillAgentPrompt is the example slash command printed after install.
	DefaultSkillAgentPrompt = "/tauri-to-gouri ./your-tauri-app"
)

//go:embed skill_assets/SKILL.md
var embeddedSkillMD []byte

// SkillInstallOptions configures where the embedded tauri-to-gouri SKILL.md is written.
type SkillInstallOptions struct {
	// Target selects which agent skill directories receive SKILL.md:
	// "all" (default), "claude", or "agents". Ignored when Dir is set.
	Target string
	// Local writes into WorkDir instead of HomeDir.
	Local bool
	// Dir overrides Target/Local and writes directly to <Dir>/tauri-to-gouri/SKILL.md.
	Dir string
	// HomeDir overrides HOME/os.UserHomeDir for global installs.
	HomeDir string
	// WorkDir overrides os.Getwd for --local installs.
	WorkDir string
}

// SkillInstallReport summarizes an installation of the embedded SKILL.md.
type SkillInstallReport struct {
	Skill          string   `json:"skill"`
	Target         string   `json:"target"`
	Scope          string   `json:"scope"`
	InstalledPaths []string `json:"installedPaths"`
	BytesWritten   int      `json:"bytesWritten"`
	AgentPrompt    string   `json:"agentPrompt"`
}

// SkillContent returns a copy of the embedded tauri-to-gouri SKILL.md bytes.
func SkillContent() []byte {
	return append([]byte(nil), embeddedSkillMD...)
}

// IsSkillInstalled checks the standard global agent skill directories under homeDir
// (defaulting to the current HOME) and returns the installed SKILL.md paths.
func IsSkillInstalled(homeDir string) (installedPaths []string) {
	resolvedHome, err := resolveSkillHomeDir(homeDir)
	if err != nil {
		return nil
	}
	for _, candidate := range skillTargetPaths(resolvedHome, "all") {
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			installedPaths = append(installedPaths, candidate)
		}
	}
	return installedPaths
}

// InstallSkill writes the embedded tauri-to-gouri SKILL.md to the configured
// global, local, or custom skill directories.
func InstallSkill(opts SkillInstallOptions) (SkillInstallReport, error) {
	customDir := strings.TrimSpace(opts.Dir)
	if customDir != "" && opts.Local {
		return SkillInstallReport{}, fmt.Errorf("cannot combine --dir with --local")
	}

	target := strings.ToLower(strings.TrimSpace(opts.Target))
	if target == "" {
		target = "all"
	}
	switch target {
	case "all", "claude", "agents":
	default:
		return SkillInstallReport{}, fmt.Errorf("invalid --target %q (expected all, claude, or agents)", opts.Target)
	}

	var (
		scope     string
		destFiles []string
	)

	if customDir != "" {
		absDir, err := filepath.Abs(customDir)
		if err != nil {
			return SkillInstallReport{}, fmt.Errorf("resolve custom skill dir %q: %w", customDir, err)
		}
		scope = "custom"
		target = "custom"
		destFiles = []string{filepath.Join(absDir, SkillName, SkillFileName)}
	} else {
		var baseDir string
		var err error
		if opts.Local {
			scope = "local"
			baseDir, err = resolveSkillWorkDir(opts.WorkDir)
			if err != nil {
				return SkillInstallReport{}, err
			}
		} else {
			scope = "global"
			baseDir, err = resolveSkillHomeDir(opts.HomeDir)
			if err != nil {
				return SkillInstallReport{}, err
			}
		}
		destFiles = skillTargetPaths(baseDir, target)
	}

	for _, destFile := range destFiles {
		if err := writeSkillFile(destFile, embeddedSkillMD); err != nil {
			return SkillInstallReport{}, err
		}
	}

	return SkillInstallReport{
		Skill:          SkillName,
		Target:         target,
		Scope:          scope,
		InstalledPaths: destFiles,
		BytesWritten:   len(embeddedSkillMD),
		AgentPrompt:    DefaultSkillAgentPrompt,
	}, nil
}

func resolveSkillHomeDir(explicit string) (string, error) {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return "", fmt.Errorf("resolve home dir %q: %w", trimmed, err)
		}
		return abs, nil
	}
	if envHome := strings.TrimSpace(os.Getenv("HOME")); envHome != "" {
		abs, err := filepath.Abs(envHome)
		if err != nil {
			return "", fmt.Errorf("resolve HOME %q: %w", envHome, err)
		}
		return abs, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine home directory: %w", err)
	}
	return home, nil
}

func resolveSkillWorkDir(explicit string) (string, error) {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return "", fmt.Errorf("resolve work dir %q: %w", trimmed, err)
		}
		return abs, nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("determine working directory: %w", err)
	}
	return wd, nil
}

func skillTargetPaths(baseDir, target string) []string {
	claudePath := filepath.Join(baseDir, ".claude", "skills", SkillName, SkillFileName)
	agentsPath := filepath.Join(baseDir, ".agents", "skills", SkillName, SkillFileName)
	switch target {
	case "claude":
		return []string{claudePath}
	case "agents":
		return []string{agentsPath}
	default:
		return []string{claudePath, agentsPath}
	}
}

func writeSkillFile(destFile string, content []byte) error {
	skillDir := filepath.Dir(destFile)
	// Replace an existing symlinked skill dir rather than writing through to a repo checkout.
	if info, err := os.Lstat(skillDir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if rmErr := os.Remove(skillDir); rmErr != nil {
			return fmt.Errorf("remove symlinked skill dir %q: %w", skillDir, rmErr)
		}
	}
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		return fmt.Errorf("create skill dir %q: %w", skillDir, err)
	}
	if info, err := os.Lstat(destFile); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if rmErr := os.Remove(destFile); rmErr != nil {
			return fmt.Errorf("remove symlinked skill file %q: %w", destFile, rmErr)
		}
	}
	if err := os.WriteFile(destFile, content, 0o644); err != nil {
		return fmt.Errorf("write skill file %q: %w", destFile, err)
	}
	return nil
}
