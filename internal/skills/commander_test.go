package skills

import (
	"path/filepath"
	"strings"
	"testing"
)

// The commander runs unattended between wakes, so what it must never do is
// as load-bearing as what it does. The forbidden strings are a skill that
// types into another session (send-keys), runs git, builds a coop path
// inside $(…) or a chain the injected grants do not match, or appends to a
// file by hand; the wanted ones are the verbs it runs on, the round file
// that survives compaction, and the waking mechanism.
func TestCommanderSkill(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	skill := readSkill(t, dir, "commander")
	for _, w := range []string{"name: commander", "coop work launch",
		"coop work sessions", "coop work watch", "coop work claims",
		"coop work ls", "coop work round", "round.md", "/loop 30m",
		"your turn", "in the background", "review plan", "running"} {
		if !strings.Contains(skill, w) {
			t.Errorf("SKILL.md is missing %q", w)
		}
	}
	for _, f := range []string{"$(coop", "&& coop", ">>", "git add",
		"git commit", "worktree", "send-keys", "superpowers"} {
		if strings.Contains(skill, f) {
			t.Errorf("SKILL.md contains forbidden %q", f)
		}
	}
}
