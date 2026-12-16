package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sdd and ledger moved in from ~/.claude with their paths rewritten onto
// the work store. The forbidden strings are what a surviving sentence from
// the personal copies would look like: the old store directories, the
// leftover artifacts of an older sdd, a superpowers reference, or a coop
// path built inside $(…), which the injected grants do not match. A `>>` or
// `sed -i` is a skill editing the ledger by hand, which only coop work
// ledger may do: on 2026-12-01 a hand-rolled close truncated open.md.
func TestMovedSkills(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	forbidden := []string{"superpowers", ".sdd/", ".ledger/", "worktrees/",
		"land.patch", "$(coop", ">>", "sed -i"}
	want := map[string][]string{
		"sdd": {"name: sdd", "coop work path", "coop work run",
			"coop work claims", "coop work ledger", "coop work add",
			"--from", "plan.md", "Covering tests", "coop work ledger add"},
		"ledger": {"name: ledger", "coop work ledger", "coop work done",
			"--reason", "git add", "git commit -F", "| <slug>",
			"coop work ledger add", "coop work ledger ls",
			"coop work ledger close", "--subject", "finished:"},
	}
	for name, wants := range want {
		t.Run(name, func(t *testing.T) {
			skill := readSkill(t, dir, name)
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

// The ledger prints git commands for the human and must say, in as many
// words, that it runs none of them — "git add" appearing in the skill is
// otherwise indistinguishable from an instruction to run it.
func TestLedgerNeverRunsGit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	const rule = "Do not run `git commit`, `git add`"
	if !strings.Contains(readSkill(t, dir, "ledger"), rule) {
		t.Errorf("ledger SKILL.md is missing %q", rule)
	}
}

func readSkill(t *testing.T, dir, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "skills", name, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The skills that end a card's step mark their session finished as the
// last thing they do, so the hub can dim a session there is nothing left
// in. sdd and tdd mark after their ledger entry, never before, or a run
// that fails between the two reads as finished; work marks only when it
// finds nothing to take. The others never mark: the ledger runs alongside
// the work rather than ending it, and debug and init hand off or stop
// without ending a card's step.
func TestFinishedMark(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	const mark = "coop work finished"
	for _, name := range []string{"sdd", "tdd", "plan", "brainstorm", "work"} {
		skill := readSkill(t, dir, name)
		at := strings.LastIndex(skill, mark)
		if at < 0 {
			t.Errorf("%s: SKILL.md never runs %q", name, mark)
			continue
		}
		if l := strings.LastIndex(skill, "coop work ledger add"); l > at {
			t.Errorf("%s: %q comes before the ledger entry", name, mark)
		}
		if strings.Contains(skill, "$("+mark) || strings.Contains(skill, mark+" &&") {
			t.Errorf("%s: %q is not run as a plain command", name, mark)
		}
	}
	for _, name := range []string{"ledger", "debug", "init"} {
		if strings.Contains(readSkill(t, dir, name), mark) {
			t.Errorf("%s: SKILL.md runs %q", name, mark)
		}
	}
}
