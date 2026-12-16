package skills

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// /coop:work only lists and takes: the ranking lives in coop work next and
// the taking in coop work take, and the session that runs it is the one
// that works the card. The forbidden strings are the commander creeping
// back — a launch, a round file, a heartbeat — or a call the injected
// grants do not match, or a git write.
func TestWorkSkill(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	skill := readSkill(t, dir, "work")
	for _, w := range []string{"name: work", "coop work next", "coop work take",
		"/coop:brainstorm", "/coop:plan", "/coop:sdd", "coop work finished",
		"prints no step"} {
		if !strings.Contains(skill, w) {
			t.Errorf("SKILL.md is missing %q", w)
		}
	}
	for _, f := range []string{"coop work launch", "round.md", "/loop", "$(",
		"&&", ">>", "git add", "git commit"} {
		if strings.Contains(skill, f) {
			t.Errorf("SKILL.md contains forbidden %q", f)
		}
	}
}

// The commander and its verbs are gone; a skill still naming one would send
// the model to a command that no longer exists.
func TestNoCommanderLeft(t *testing.T) {
	if _, err := fs.Stat(pluginFS, "plugin/skills/commander"); err == nil {
		t.Error("the commander skill still ships")
	}
	gone := []string{"commander", "coop work launch", "coop work approve",
		"coop work sessions", "coop work status", "coop work watch"}
	fs.WalkDir(pluginFS, "plugin", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := pluginFS.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range gone {
			if strings.Contains(string(raw), f) {
				t.Errorf("%s contains %q", p, f)
			}
		}
		return nil
	})
}

// A session can reach a card without /coop:work, so each step skill tags
// its own session with the card it works, and knows what to do when the
// tag is refused.
func TestStepSkillsTakeTheirCard(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"brainstorm", "plan", "sdd", "tdd"} {
		skill := readSkill(t, dir, name)
		if !strings.Contains(skill, "coop work take") {
			t.Errorf("%s: SKILL.md never runs coop work take", name)
		}
		// take refuses more than a busy card, a file overlap and a session
		// coop did not start; a skill silent on the rest leaves the model
		// guessing at a waiting, review, parked or done card.
		if !strings.Contains(skill, "On any other refusal") {
			t.Errorf("%s: SKILL.md does not cover take's other refusals", name)
		}
	}
}

// An approved plan can run straight on in the session that wrote it; only
// a no ends the session.
func TestPlanSkillAsksToRunNow(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	skill := readSkill(t, dir, "plan")
	for _, w := range []string{"/coop:sdd <slug>", "in this session", "coop work finished"} {
		if !strings.Contains(skill, w) {
			t.Errorf("SKILL.md is missing %q", w)
		}
	}
	if strings.Contains(skill, "in a session of its own") {
		t.Error("SKILL.md still sends the run to a session of its own")
	}
}

// A card filed without a short title shows on the board as its slug.
func TestSkillsFileTitledCards(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"brainstorm", "sdd", "debug"} {
		for _, line := range strings.Split(readSkill(t, dir, name), "\n") {
			if strings.Contains(line, `coop work add "`) && !strings.Contains(line, "--title") {
				t.Errorf("%s: %q files a card with no --title", name, line)
			}
		}
	}
}

func TestWorkSkillOnCodex(t *testing.T) {
	home := t.TempDir()
	if _, err := WriteCodexSkills(home); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(home, ".local", "state", "coop", "codex-skills", "coop-work", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	skill := string(raw)
	if !strings.Contains(skill, "$coop-sdd") {
		t.Error("coop-work does not name $coop-sdd")
	}
	if strings.Contains(skill, "/coop:sdd") {
		t.Error("coop-work still names /coop:sdd")
	}
}
