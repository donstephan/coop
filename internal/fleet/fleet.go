// Package fleet is what needs both tmux and the work store: the board's
// card launch (which prompt takes a card to its next step, what the session
// is called, how it is started and tagged), and `coop work next` and
// `coop work take`, which rank the free cards and tag the caller's own pane.
package fleet

import (
	"path/filepath"

	"coop/internal/agent"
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
}

// StepMarker is hub.StepMarker, kept so callers here need not import it
// for the one name.
const StepMarker = hub.StepMarker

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

// Prompt is the command that takes a card at stage its next step, "" for a
// stage with nothing to launch: a slash command for Claude, a skill
// mention for Codex, whose skills are invoked with a "$". The one place to
// change if a positional prompt turns out not to run.
func Prompt(kind agent.Kind, stage work.Stage, slug string) string {
	step := StepOf(stage)
	if step == "" {
		return ""
	}
	if kind == agent.Codex {
		return "$coop-" + step + " " + slug
	}
	return "/coop:" + step + " " + slug
}

// SessionName is the tmux session name for a card launched in repo.
func SessionName(existing []string, repo, slug string) string {
	return hub.UniqueSessionName(existing, filepath.Base(repo)+"-"+work.ShortSlug(slug))
}

// Start creates the session and tags its pane: with the agent when it is
// not Claude (an untagged pane is Claude, so a Claude row is untouched),
// and with card and step when card is set. The tags are best-effort: a
// missed one costs the card its marker and the jump back to this session,
// never the session itself. tagged reports whether the card tag landed.
func Start(tm Tmux, name, dir, cmd string, kind agent.Kind, card, step string, width, height int) (tagged bool, err error) {
	if err := tm.NewSession(name, dir, cmd, width, height); err != nil {
		return false, err
	}
	if card == "" && kind != agent.Codex {
		return false, nil
	}
	id, err := tm.ActivePane(name)
	if err != nil || id == "" {
		return false, nil
	}
	if kind == agent.Codex {
		_ = tm.SetPaneOption(id, hub.AgentMarker, string(agent.Codex))
	}
	if card == "" {
		return false, nil
	}
	tagged = tm.SetPaneOption(id, hub.CardMarker, card) == nil
	if step != "" {
		_ = tm.SetPaneOption(id, StepMarker, step)
	}
	return tagged, nil
}
