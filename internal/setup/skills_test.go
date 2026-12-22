package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/skills"
)

func TestInstallSkillsRespectsDryRunAndProtectsEditedFiles(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Dry run writes nothing.
	dry, err := InstallSkills(InstallSkillsOptions{
		Home:   home,
		Agents: []Agent{Claude},
		Names:  []string{"port-http-service", "verify-json-ids"},
		DryRun: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(dry.Changes) != 2 || dry.Changes[0].Action != "added" || dry.Changes[1].Action != "added" {
		t.Fatalf("dry run changes: %+v", dry.Changes)
	}
	targetFile := filepath.Join(home, ".claude", "skills", "port-http-service", "SKILL.md")
	if _, err := os.Stat(targetFile); !os.IsNotExist(err) {
		t.Fatalf("dry run unexpectedly created %s", targetFile)
	}

	// Real install writes the files.
	rep, err := InstallSkills(InstallSkillsOptions{
		Home:   home,
		Agents: []Agent{Claude},
		Names:  []string{"port-http-service", "verify-json-ids"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Changes) != 2 || rep.Changes[0].Action != "added" {
		t.Fatalf("install changes: %+v", rep.Changes)
	}
	doc, _ := skills.Get("port-http-service")
	got, err := os.ReadFile(targetFile)
	if err != nil || string(got) != doc.Content {
		t.Fatalf("written file mismatch: err=%v", err)
	}

	// Running again with no edits reports unchanged.
	again, err := InstallSkills(InstallSkillsOptions{
		Home:   home,
		Agents: []Agent{Claude},
		Names:  []string{"port-http-service"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if again.Changes[0].Action != "unchanged" {
		t.Fatalf("expected unchanged, got %+v", again.Changes[0])
	}

	// Local edit is NEVER overwritten without --force.
	edited := doc.Content + "\n<!-- local note -->\n"
	if err := os.WriteFile(targetFile, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	protected, err := InstallSkills(InstallSkillsOptions{
		Home:   home,
		Agents: []Agent{Claude},
		Names:  []string{"port-http-service"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if protected.Changes[0].Action != "skipped" {
		t.Fatalf("expected skipped for edited file, got %+v", protected.Changes[0])
	}
	stillEdited, err := os.ReadFile(targetFile)
	if err != nil || string(stillEdited) != edited {
		t.Fatalf("edited file was modified without --force!")
	}
	if !strings.Contains(SkillsInstallText(protected), "--force") {
		t.Fatalf("expected text report to mention --force:\n%s", SkillsInstallText(protected))
	}

	// With --force, the edited file is overwritten.
	forced, err := InstallSkills(InstallSkillsOptions{
		Home:   home,
		Agents: []Agent{Claude},
		Names:  []string{"port-http-service"},
		Force:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if forced.Changes[0].Action != "updated" {
		t.Fatalf("expected updated with --force, got %+v", forced.Changes[0])
	}
	restored, err := os.ReadFile(targetFile)
	if err != nil || string(restored) != doc.Content {
		t.Fatalf("expected restored embedded content with --force")
	}
}

func TestInstallSkillsDirAndValidation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "custom-skills")
	rep, err := InstallSkills(InstallSkillsOptions{
		Home: t.TempDir(),
		Dir:  dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := len(skills.Names()); want < 16 || len(rep.Skills) != want || len(rep.Changes) != want {
		t.Fatalf("expected all %d skills (at least 16) installed to --dir, got %d skills / %d changes", want, len(rep.Skills), len(rep.Changes))
	}
	if _, err := os.Stat(filepath.Join(dir, "verify-concurrency", "SKILL.md")); err != nil {
		t.Fatalf("missing installed skill in --dir: %v", err)
	}

	// Unknown skill is rejected.
	if _, err := InstallSkills(InstallSkillsOptions{Dir: dir, Names: []string{"no-such-skill"}}); err == nil {
		t.Fatal("expected unknown skill error")
	}

	// Non-skill agent (cursor) is rejected with a clear message.
	if _, err := InstallSkills(InstallSkillsOptions{Home: t.TempDir(), Agents: []Agent{Cursor}}); err == nil {
		t.Fatal("expected error for agent without skills directory")
	}
}

func TestInstallSkillsAutoDetectsPresentAgents(t *testing.T) {
	home := t.TempDir()
	// Put empty PATH so only home directory markers detect agents.
	t.Setenv("PATH", "")
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".config", "opencode"), 0o755); err != nil {
		t.Fatal(err)
	}
	rep, err := InstallSkills(InstallSkillsOptions{
		Home:  home,
		Names: []string{"port-cli"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Targets) != 2 || rep.Targets[0] != "codex" || rep.Targets[1] != "opencode" {
		t.Fatalf("unexpected auto-detected targets: %v", rep.Targets)
	}
	for _, p := range []string{
		filepath.Join(home, ".codex", "skills", "port-cli", "SKILL.md"),
		filepath.Join(home, ".config", "opencode", "skills", "port-cli", "SKILL.md"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing expected file %s: %v", p, err)
		}
	}
}
