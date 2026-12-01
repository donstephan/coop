package skills

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The derived skills are superpowers with coop's rules applied. The
// forbidden strings are the ways a surviving upstream sentence would send
// the model somewhere coop does not go: a git write, a worktree, a browser
// tool, a superpowers skill or directory, a coop path built inside
// $(…), which the injected grants do not match, or a `>>` onto a ledger
// file that only coop work ledger may write.
func TestDerivedSkills(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	forbidden := []string{"superpowers:", "docs/superpowers", "git commit",
		"git add", "worktree", "visual-companion", "Visual Companion",
		"browser", ".sdd/", ".ledger/", "$(coop", ">>"}
	want := map[string][]string{
		"brainstorm": {"name: brainstorm", "coop work add", "coop work path",
			"--from", "/coop:plan", "/coop:tdd", "spec.md",
			"Never implement before your partner says yes",
			"builder-check-prompt.md"},
		"plan": {"name: plan", "coop work path", "plan.md", "**Files:**",
			"**Covering tests:**", "/coop:sdd"},
		"tdd": {"name: tdd", "writing-good-tests.md", "coop work ledger add",
			"--files"},
		"debug": {"name: debug", "root-cause-tracing.md",
			"defense-in-depth.md", "condition-based-waiting.md", "/coop:tdd",
			"/coop:brainstorm", "coop work add", "NEEDS_CONTEXT"},
	}
	for name, wants := range want {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(dir, "skills", name, "SKILL.md"))
			if err != nil {
				t.Fatal(err)
			}
			skill := string(raw)
			for _, f := range forbidden {
				if strings.Contains(skill, f) {
					t.Errorf("SKILL.md contains forbidden %q", f)
				}
			}
			for _, w := range wants {
				if !strings.Contains(skill, w) {
					t.Errorf("SKILL.md is missing %q", w)
				}
			}
		})
	}
}

// Each SKILL.md names its reference by a path relative to its own
// directory, and the MIT terms require the notice to travel with the
// derived files.
func TestDerivedReferencesMaterialize(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{
		"skills/brainstorm/builder-check-prompt.md",
		"skills/tdd/writing-good-tests.md",
		"skills/debug/root-cause-tracing.md",
		"skills/debug/defense-in-depth.md",
		"skills/debug/condition-based-waiting.md",
		"skills/debug/condition-based-waiting-example.ts",
	} {
		info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(ref)))
		if err != nil {
			t.Errorf("%s: %v", ref, err)
			continue
		}
		if info.Size() == 0 {
			t.Errorf("%s is empty", ref)
		}
	}
	notice, err := os.ReadFile(filepath.Join(dir, "NOTICE"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"Jesse Vincent", "MIT License"} {
		if !strings.Contains(string(notice), w) {
			t.Errorf("NOTICE is missing %q", w)
		}
	}
}

func TestPluginDescriptionNamesTheWorkflow(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".claude-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("manifest is not valid JSON: %v", err)
	}
	if m.Name != "coop" {
		t.Errorf("plugin name = %q, want %q", m.Name, "coop")
	}
	if !strings.Contains(m.Description, "workflow") {
		t.Errorf("description %q does not mention the workflow", m.Description)
	}
}

// /coop:debug's references are upstream prose too, and its bisection
// recipe used to be a script that hard-coded one test runner; nothing in
// the skill's directory may point back at superpowers or that script.
func TestDebugReferencesAreClean(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	skill := filepath.Join(dir, "skills", "debug")
	entries, err := os.ReadDir(skill)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(skill, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{"superpowers", "worktree", "Worktree",
			"find-polluter", "git commit", "git add"} {
			if strings.Contains(string(raw), f) {
				t.Errorf("%s contains forbidden %q", e.Name(), f)
			}
		}
	}
}
