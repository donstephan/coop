package skills

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var codexNames = []string{"brainstorm", "debug", "init", "ledger", "plan", "sdd", "tdd", "work"}

func TestWriteCodexSkills(t *testing.T) {
	home := t.TempDir()
	skipped, err := WriteCodexSkills(home)
	if err != nil || len(skipped) != 0 {
		t.Fatalf("err=%v skipped=%v", err, skipped)
	}
	linkDir := filepath.Join(home, ".agents", "skills")
	ents, err := os.ReadDir(linkDir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range ents {
		got = append(got, e.Name())
	}
	var want []string
	for _, n := range codexNames {
		want = append(want, "coop-"+n)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("links = %v, want %v", got, want)
	}
	for _, n := range codexNames {
		b, err := os.ReadFile(filepath.Join(linkDir, "coop-"+n, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "\nname: coop-"+n+"\n") {
			t.Errorf("%s: frontmatter name not rewritten", n)
		}
	}
	old := regexp.MustCompile(`/coop:[a-z]`)
	root := filepath.Join(home, ".local", "state", "coop", "codex-skills")
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		b, _ := os.ReadFile(p)
		if old.Match(b) {
			t.Errorf("%s still names a /coop: skill", p)
		}
		// Claude Code fills this in; Codex would show it as it is.
		if strings.Contains(string(b), "$ARGUMENTS") {
			t.Errorf("%s still holds $ARGUMENTS", p)
		}
		return nil
	})
	if b, _ := os.ReadFile(filepath.Join(root, "coop-ledger", "SKILL.md")); !strings.Contains(string(b), "Arguments: the text after the skill's name.\n") {
		t.Error("coop-ledger does not say where its arguments come from")
	}
	for _, f := range []string{"coop-brainstorm/builder-check-prompt.md", "coop-init/references/toolbox.md"} {
		if _, err := os.Stat(filepath.Join(root, f)); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
}

func TestWriteCodexSkillsTwice(t *testing.T) {
	home := t.TempDir()
	if _, err := WriteCodexSkills(home); err != nil {
		t.Fatal(err)
	}
	skipped, err := WriteCodexSkills(home)
	if err != nil || len(skipped) != 0 {
		t.Fatalf("err=%v skipped=%v", err, skipped)
	}
	ents, _ := os.ReadDir(filepath.Join(home, ".local", "state", "coop"))
	for _, e := range ents {
		if e.Name() != "codex-skills" {
			t.Errorf("leftover %s", e.Name())
		}
	}
}

func TestWriteCodexSkillsLeavesOthers(t *testing.T) {
	home := t.TempDir()
	linkDir := filepath.Join(home, ".agents", "skills")
	if err := os.MkdirAll(filepath.Join(linkDir, "coop-plan"), 0o755); err != nil {
		t.Fatal(err)
	}
	elsewhere := t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(linkDir, "coop-sdd")); err != nil {
		t.Fatal(err)
	}
	skipped, err := WriteCodexSkills(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 2 {
		t.Fatalf("skipped = %v", skipped)
	}
	if fi, err := os.Lstat(filepath.Join(linkDir, "coop-plan")); err != nil || !fi.IsDir() {
		t.Errorf("coop-plan was touched")
	}
	if tgt, _ := os.Readlink(filepath.Join(linkDir, "coop-sdd")); tgt != elsewhere {
		t.Errorf("coop-sdd now points at %q", tgt)
	}
	for _, n := range []string{"brainstorm", "debug", "init", "ledger", "tdd"} {
		if _, err := os.Readlink(filepath.Join(linkDir, "coop-"+n)); err != nil {
			t.Errorf("coop-%s not linked: %v", n, err)
		}
	}
}

func TestWriteCodexSkillsDropsStaleLinks(t *testing.T) {
	home := t.TempDir()
	linkDir := filepath.Join(home, ".agents", "skills")
	root := filepath.Join(home, ".local", "state", "coop", "codex-skills")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "coop-old"), filepath.Join(linkDir, "coop-old")); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := os.Symlink(other, filepath.Join(linkDir, "other-skill")); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteCodexSkills(home); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(linkDir, "coop-old")); !os.IsNotExist(err) {
		t.Errorf("coop-old survived: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(linkDir, "other-skill")); err != nil {
		t.Errorf("other-skill removed: %v", err)
	}
}

func TestWriteCodexSkillsUnwritable(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".agents"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteCodexSkills(home); err == nil {
		t.Fatal("expected an error")
	}
}

func TestSDDWithoutSubagents(t *testing.T) {
	b, err := pluginFS.ReadFile("plugin/skills/sdd/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "No subagent tool?") {
		t.Error("sdd/SKILL.md lacks the no-subagent fallback")
	}
}
