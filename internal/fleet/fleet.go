// Package fleet is what the board's card launch and `coop work launch`
// share: which prompt takes a card to its next step, what the session is
// called, and how it is started and tagged.
package fleet

import (
	"path/filepath"

	"coop/internal/hub"
	"coop/internal/work"
)

// Tmux is the slice of hub.Tmux that fleet needs.
type Tmux interface {
	ListSessions() ([]hub.Pane, error)
	NewSession(name, dir, cmd string, width, height int) error
	ActivePane(session string) (string, error)
	SetPaneOption(pane, name, value string) error
	UnsetPaneOption(pane, name string) error
	PaneOption(pane, name string) (string, error)
}

// StepMarker is the pane option naming the step a card's session was
// launched for (brainstorm, plan or sdd), set beside hub.CardMarker. Like
// every coop option it is not a boundary: anything on the socket can
// rewrite it.
const StepMarker = "@coop_step"

// StepOf is the step that takes a card at stage onward, "" for a stage with
// nothing to launch.
func StepOf(stage work.Stage) string {
	switch stage {
	case work.StageInbox:
		return "brainstorm"
	case work.StageSpecced:
		return "plan"
	case work.StagePlanned, work.StageImplementing:
		return "sdd"
	}
	return ""
}

// Prompt is the slash command that takes a card at stage its next step,
// "" for a stage with nothing to launch. The one place to change if a
// positional slash command turns out not to run.
func Prompt(stage work.Stage, slug string) string {
	if step := StepOf(stage); step != "" {
		return "/coop:" + step + " " + slug
	}
	return ""
}

// SessionName is the tmux session name for a card launched in repo.
func SessionName(existing []string, repo, slug string) string {
	return hub.UniqueSessionName(existing, filepath.Base(repo)+"-"+work.ShortSlug(slug))
}

// Start creates the session and, when card is set, tags its pane with it
// and with step. The tags are best-effort: a missed one costs the card its
// marker and the jump back to this session, never the session itself.
// tagged reports whether the card tag landed.
func Start(tm Tmux, name, dir, cmd, card, step string, width, height int) (tagged bool, err error) {
	if err := tm.NewSession(name, dir, cmd, width, height); err != nil {
		return false, err
	}
	if card == "" {
		return false, nil
	}
	id, err := tm.ActivePane(name)
	if err != nil || id == "" {
		return false, nil
	}
	tagged = tm.SetPaneOption(id, hub.CardMarker, card) == nil
	if step != "" {
		_ = tm.SetPaneOption(id, StepMarker, step)
	}
	return tagged, nil
}
