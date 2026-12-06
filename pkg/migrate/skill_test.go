package migrate

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestEmbeddedSkillMatchesRepo(t *testing.T) {
	skillsCopyPath := filepath.Join("..", "..", "skills", "tauri-to-gouri", "SKILL.md")
	claudeCopyPath := filepath.Join("..", "..", ".claude", "skills", "tauri-to-gouri", "SKILL.md")
	embeddedDiskPath := filepath.Join("skill_assets", "SKILL.md")

	skillsBytes, err := os.ReadFile(skillsCopyPath)
	if err != nil {
		t.Fatalf("read %s: %v", skillsCopyPath, err)
	}
	claudeBytes, err := os.ReadFile(claudeCopyPath)
	if err != nil {
		t.Fatalf("read %s: %v", claudeCopyPath, err)
	}
	embeddedDiskBytes, err := os.ReadFile(embeddedDiskPath)
	if err != nil {
		t.Fatalf("read %s: %v", embeddedDiskPath, err)
	}

	if len(skillsBytes) == 0 {
		t.Fatalf("expected non-empty %s", skillsCopyPath)
	}
	if !bytes.Equal(skillsBytes, claudeBytes) {
		t.Fatalf("%s drifted from %s", claudeCopyPath, skillsCopyPath)
	}
	if !bytes.Equal(skillsBytes, embeddedDiskBytes) {
		t.Fatalf("%s drifted from %s", embeddedDiskPath, skillsCopyPath)
	}

	content := SkillContent()
	if !bytes.Equal(skillsBytes, content) {
		t.Fatalf("SkillContent() drifted from %s", skillsCopyPath)
	}

	// Mutating the returned slice must not affect subsequent calls.
	content[0] ^= 0xff
	if !bytes.Equal(skillsBytes, SkillContent()) {
		t.Fatalf("SkillContent() did not return a defensive copy")
	}
}

func TestInstallSkillTargetsAndIsSkillInstalled(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	if got := IsSkillInstalled(""); len(got) != 0 {
		t.Fatalf("expected no installed skill in fresh HOME, got %v", got)
	}

	// 1. Default global install (--target all).
	rep, err := InstallSkill(SkillInstallOptions{})
	if err != nil {
		t.Fatalf("InstallSkill default failed: %v", err)
	}
	wantAll := []string{
		filepath.Join(tmpHome, ".claude", "skills", "tauri-to-gouri", "SKILL.md"),
		filepath.Join(tmpHome, ".agents", "skills", "tauri-to-gouri", "SKILL.md"),
	}
	if !reflect.DeepEqual(rep.InstalledPaths, wantAll) {
		t.Fatalf("InstalledPaths = %v, want %v", rep.InstalledPaths, wantAll)
	}
	if rep.Scope != "global" || rep.Target != "all" || rep.BytesWritten != len(SkillContent()) {
		t.Fatalf("unexpected report metadata: %+v", rep)
	}
	for _, p := range wantAll {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read installed skill %s: %v", p, err)
		}
		if !bytes.Equal(data, SkillContent()) {
			t.Fatalf("installed skill %s is not byte-identical to embedded SKILL.md", p)
		}
	}
	if got := IsSkillInstalled(""); !reflect.DeepEqual(got, wantAll) {
		t.Fatalf("IsSkillInstalled(\"\") = %v, want %v", got, wantAll)
	}

	// 2. Single target in separate home dir.
	claudeHome := t.TempDir()
	repClaude, err := InstallSkill(SkillInstallOptions{
		Target:  "claude",
		HomeDir: claudeHome,
	})
	if err != nil {
		t.Fatalf("InstallSkill claude failed: %v", err)
	}
	wantClaude := []string{filepath.Join(claudeHome, ".claude", "skills", "tauri-to-gouri", "SKILL.md")}
	if !reflect.DeepEqual(repClaude.InstalledPaths, wantClaude) {
		t.Fatalf("claude InstalledPaths = %v, want %v", repClaude.InstalledPaths, wantClaude)
	}
	if got := IsSkillInstalled(claudeHome); !reflect.DeepEqual(got, wantClaude) {
		t.Fatalf("IsSkillInstalled(claudeHome) = %v, want %v", got, wantClaude)
	}

	// 3. Local install (--local --target agents).
	workDir := t.TempDir()
	repLocal, err := InstallSkill(SkillInstallOptions{
		Target:  "agents",
		Local:   true,
		WorkDir: workDir,
	})
	if err != nil {
		t.Fatalf("InstallSkill local failed: %v", err)
	}
	wantLocal := []string{filepath.Join(workDir, ".agents", "skills", "tauri-to-gouri", "SKILL.md")}
	if !reflect.DeepEqual(repLocal.InstalledPaths, wantLocal) || repLocal.Scope != "local" {
		t.Fatalf("unexpected local report: %+v", repLocal)
	}

	// 4. Custom dir (--dir).
	customDir := filepath.Join(t.TempDir(), "custom-skills")
	repCustom, err := InstallSkill(SkillInstallOptions{Dir: customDir})
	if err != nil {
		t.Fatalf("InstallSkill custom dir failed: %v", err)
	}
	wantCustom := []string{filepath.Join(customDir, "tauri-to-gouri", "SKILL.md")}
	if !reflect.DeepEqual(repCustom.InstalledPaths, wantCustom) || repCustom.Scope != "custom" {
		t.Fatalf("unexpected custom report: %+v", repCustom)
	}

	// 5. Existing symlinked skill dir is replaced safely without touching symlink target.
	symlinkHome := t.TempDir()
	symlinkTargetDir := filepath.Join(t.TempDir(), "repo-skill")
	if err := os.MkdirAll(symlinkTargetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := []byte("do-not-overwrite-repo-copy")
	if err := os.WriteFile(filepath.Join(symlinkTargetDir, "SKILL.md"), sentinel, 0o644); err != nil {
		t.Fatal(err)
	}
	claudeParent := filepath.Join(symlinkHome, ".claude", "skills")
	if err := os.MkdirAll(claudeParent, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(symlinkTargetDir, filepath.Join(claudeParent, "tauri-to-gouri")); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallSkill(SkillInstallOptions{Target: "claude", HomeDir: symlinkHome}); err != nil {
		t.Fatalf("InstallSkill over symlink failed: %v", err)
	}
	gotSentinel, err := os.ReadFile(filepath.Join(symlinkTargetDir, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotSentinel, sentinel) {
		t.Fatalf("InstallSkill wrote through symlink and mutated target file")
	}

	// 6. Error handling.
	if _, err := InstallSkill(SkillInstallOptions{Target: "unknown"}); err == nil {
		t.Fatal("expected error for invalid target")
	}
	if _, err := InstallSkill(SkillInstallOptions{Local: true, Dir: customDir}); err == nil {
		t.Fatal("expected error when combining --local and --dir")
	}
}
