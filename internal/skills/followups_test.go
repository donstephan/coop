package skills

import (
	"path/filepath"
	"strings"
	"testing"
)

// The three skills that put follow-ups to the human propose them as pieces
// of work, not one card per finding, and can add a finding to an inbox card
// instead of filing a sibling. One card per finding is what made boards of
// one-line cards, each costing a session of its own.
func TestFollowUpsAreGrouped(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := WritePlugin(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sdd", "debug", "brainstorm"} {
		t.Run(name, func(t *testing.T) {
			skill := strings.Join(strings.Fields(readSkill(t, dir, name)), " ")
			for _, w := range []string{"picked up together", "coop work note",
				"`note <slug>`", "Related is not enough"} {
				if !strings.Contains(skill, w) {
					t.Errorf("SKILL.md is missing %q", w)
				}
			}
			for _, f := range []string{"one command per item"} {
				if strings.Contains(skill, f) {
					t.Errorf("SKILL.md still says %q", f)
				}
			}
		})
	}
}
