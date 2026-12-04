package fleet

import (
	"fmt"

	"coop/internal/hub"
	"coop/internal/work"
)

// LaunchOptions carries what the caller owns: the claude command and how a
// session's command is wrapped (the toolbox PATH prefix, hook settings).
type LaunchOptions struct {
	ClaudeCmd string
	Wrap      func(dir, cmd string) string // nil means identity
}

// BusyError says a session is open on the card and the launch will not
// take it over.
type BusyError struct{ Session string }

func (e *BusyError) Error() string { return "card is running in session " + e.Session }

// Launch starts the session that takes a card to its next step and returns
// its name. A session open on the card (same card tag, same repo root, not
// a hub) refuses it with a BusyError, with one exception: the
// brainstorm-to-plan handoff. When every such carrier is idle with its
// StepMarker reading exactly brainstorm, and this launch would start plan,
// the new session takes the card over and the carriers lose their tags once
// the new one's card tag has landed. Anything else refuses: a busy or
// waiting carrier, one on plan or sdd (an idle sdd may be a question asked
// in chat, not a finished run), one whose step is empty or unreadable (as
// every session from an older coop's launch is), and any carrier at all of
// a planned or implementing card. opt is called only once every refusal
// check has passed, since resolving it writes files.
func Launch(tm Tmux, repo, slug string, opt func() LaunchOptions) (string, error) {
	c, err := work.Get(repo, slug)
	if err != nil {
		return "", err
	}
	switch {
	case c.Parked:
		return "", fmt.Errorf("card %s is parked", slug)
	case c.Waiting:
		return "", fmt.Errorf("card %s is waiting on %s", slug, c.After)
	case c.Stage == work.StageReview:
		return "", fmt.Errorf("card %s is awaiting review; close it with /coop:ledger", slug)
	case c.Stage == work.StageDone:
		return "", fmt.Errorf("card %s is done", slug)
	}
	step := StepOf(c.Stage)
	prompt := Prompt(c.Stage, slug)
	if prompt == "" {
		return "", fmt.Errorf("card %s at stage %s has nothing to launch", slug, c.Stage)
	}
	panes, err := tm.ListSessions()
	if err != nil {
		return "", err
	}
	var names []string
	seen := map[string]bool{}
	var carriers []string
	for _, p := range panes {
		if !seen[p.Session] {
			seen[p.Session] = true
			names = append(names, p.Session)
		}
		if !carries(p, repo, slug) {
			continue
		}
		if step != "plan" || StatusWord(hub.StatusFor(p)) != "idle" {
			return "", &BusyError{p.Session}
		}
		if was, err := tm.PaneOption(p.ID, StepMarker); err != nil || was != "brainstorm" {
			return "", &BusyError{p.Session}
		}
		carriers = append(carriers, p.ID)
	}
	o := opt()
	name := SessionName(names, repo, slug)
	cmd := hub.PromptCommand(o.ClaudeCmd, prompt)
	if o.Wrap != nil {
		cmd = o.Wrap(repo, cmd)
	}
	tagged, err := Start(tm, name, repo, cmd, slug, step, 0, 0)
	if err != nil {
		return "", err
	}
	// Only a tag that landed takes the card over: untagging the old
	// carrier otherwise leaves the card carried by nothing.
	if tagged && len(carriers) > 0 {
		untagIdle(tm, repo, slug, carriers)
	}
	return name, nil
}

// carries reports whether p is a non-hub pane of repo tagged with slug.
func carries(p hub.Pane, repo, slug string) bool {
	if p.Hub || p.Card != slug {
		return false
	}
	root, err := work.RepoRoot(p.Path)
	return err == nil && root == repo
}

// untagIdle removes the card and step tags from those of ids that still
// carry slug and are still idle. The re-read is what keeps a brainstorm the
// human resumed since the refusal checks from losing its card; a failed
// read untags nothing, leaving two carriers rather than a live one bare.
func untagIdle(tm Tmux, repo, slug string, ids []string) {
	panes, err := tm.ListSessions()
	if err != nil {
		return
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	for _, p := range panes {
		if !want[p.ID] || !carries(p, repo, slug) || StatusWord(hub.StatusFor(p)) != "idle" {
			continue
		}
		_ = tm.UnsetPaneOption(p.ID, hub.CardMarker)
		_ = tm.UnsetPaneOption(p.ID, StepMarker)
	}
}
