package fleet

import (
	"fmt"

	"coop/internal/hub"
	"coop/internal/work"
)

// Take tags the caller's own pane with a card and the step its stage gets,
// and clears the pane's finished mark, so the board and `next` see the
// session working on it. It refuses, writing nothing, on everything
// ReadNext would leave out — except on a pane already carrying the card,
// which succeeds whatever the card's stage (the session is the card's own,
// say one enter started on a waiting card) and only has its step tag moved
// when the stage has a step and it changed, so a session that went plan →
// sdd in place is counted by holders. One carrying another card is
// retagged, since the session has moved on. Two takes racing for one card
// are the caller's to serialize: Take writes nothing in the repo, and the
// lock that closes the race must not either.
func Take(tm Tmux, repo, slug, pane string) (step string, err error) {
	if pane == "" {
		return "", ErrNoPane
	}
	c, err := work.Get(repo, slug)
	if err != nil {
		return "", err
	}
	panes, err := tm.ListSessions()
	if err != nil {
		return "", err
	}
	var own *hub.Pane
	for i := range panes {
		if panes[i].ID == pane {
			own = &panes[i]
			break
		}
	}
	if own == nil {
		return "", ErrNoPane
	}
	// The carrier rule goes by the pane's session path and the card by the
	// cwd; tagging across the two would put one repo's card on another
	// repo's session.
	if root, err := work.RepoRoot(own.Path); err != nil || root != repo {
		if err != nil {
			root = own.Path
		}
		return "", fmt.Errorf("this session is in %s, not %s", root, repo)
	}
	if own.Card == slug {
		step = StepOf(c.Stage)
		if step != "" && step != own.Step {
			// Best-effort, like the step write below.
			_ = tm.SetPaneOption(pane, hub.StepMarker, step)
		}
		return step, nil
	}
	if step, err = stepFor(c); err != nil {
		return "", err
	}
	if s := carrier(panes, repo, slug, pane); s != "" {
		return "", &BusyError{s}
	}
	if step == "sdd" {
		hs, err := holders(repo, panes, pane)
		if err != nil {
			return "", err
		}
		if err := overlapWith(repo, slug, hs); err != nil {
			return "", err
		}
	}
	if err := tm.SetPaneOption(pane, hub.CardMarker, slug); err != nil {
		return "", err
	}
	// Best-effort: a missed step only costs the board its step column, and
	// a stale finished mark is cleared by the human's next prompt.
	_ = tm.SetPaneOption(pane, hub.StepMarker, step)
	_ = tm.UnsetPaneOption(pane, hub.FinishedMarker)
	return step, nil
}
