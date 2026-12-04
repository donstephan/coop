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

// BusyError says a session is open on the card, which refuses the launch.
type BusyError struct{ Session string }

func (e *BusyError) Error() string { return "card is running in session " + e.Session }

// Launch starts the session that takes a card to its next step and returns
// its name. Any session open on the card (same card tag, same repo root,
// not a hub) refuses it with a BusyError, whatever its status or step: an
// idle session is not proof its step finished. A brainstorm writes spec.md
// before the human approves it and then goes on to the plan itself, and an
// sdd that asks its question in chat reads idle. A card with an open
// session advances in that session, or after it is closed. opt is called
// only once every refusal check has passed, since resolving it writes
// files.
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
	for _, p := range panes {
		if !seen[p.Session] {
			seen[p.Session] = true
			names = append(names, p.Session)
		}
		if carries(p, repo, slug) {
			return "", &BusyError{p.Session}
		}
	}
	o := opt()
	name := SessionName(names, repo, slug)
	cmd := hub.PromptCommand(o.ClaudeCmd, prompt)
	if o.Wrap != nil {
		cmd = o.Wrap(repo, cmd)
	}
	if _, err := Start(tm, name, repo, cmd, slug, step, 0, 0); err != nil {
		return "", err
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
