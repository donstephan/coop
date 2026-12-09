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
		"coop work status", "coop work sessions", "coop work watch", "coop work claims",
		"coop work ls", "coop work round", "round.md", "/loop 30m",
		"your turn", "in the background", "review plan", "running",
		"plan-review", "stopped", "no round", "overlaps", "4 hours", "## Heartbeat",
		"--agent codex", "sdd codex"} {
		if !strings.Contains(skill, w) {
			t.Errorf("SKILL.md is missing %q", w)
		}
	}
	for _, f := range []string{"$(coop", "&& coop", ">>", "git add",
		"git commit", "worktree", "send-keys", "superpowers",
		"stage <slug>", "idle <session>", "ended <session>",
		"tells it to go", "tell it to go", "read `plan.md`", "30 minutes"} {
		if strings.Contains(skill, f) {
			t.Errorf("SKILL.md contains forbidden %q", f)
		}
	}
}

// Finishing two quick cards beside one long one used to leave two slots
// idle for the length of the long card: more was proposed only once nothing
// was in flight either. The refill is asked for on a free slot, so the
// in-flight condition must not come back as its trigger, and the answer is
// what writes round.md, never the wake that asked.
func TestCommanderRefillsFreeSlots(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	skill := readSkill(t, dir, "commander")
	for _, w := range []string{"## Refill", "**Refill**",
		"in flight is under the limit", "not already in the round",
		"slots free, round has nothing to launch"} {
		if !strings.Contains(skill, w) {
			t.Errorf("SKILL.md is missing %q", w)
		}
	}
	for _, f := range []string{"## End of round", "and nothing is in flight"} {
		if strings.Contains(skill, f) {
			t.Errorf("SKILL.md contains forbidden %q", f)
		}
	}
}

// The plan session's finished mark dies with its pane, so the approval is
// also recorded on the card, before the mark: a commander with no free slot
// at that moment still finds it after the session is closed.
func TestPlanSkillRecordsApproval(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	skill := readSkill(t, dir, "plan")
	approve, finished := strings.Index(skill, "coop work approve <slug>"), strings.Index(skill, "`coop work finished`")
	if approve < 0 || finished < 0 || approve > finished {
		t.Errorf("approve at %d, finished at %d: want approve first", approve, finished)
	}
}
