package fleet

import (
	"fmt"

	"coop/internal/agent"
	"coop/internal/hub"
	"coop/internal/work"
)

// LaunchOptions carries what the caller owns: which agent runs, its base
// command, and how a session's command is wrapped (the toolbox PATH prefix,
// hook settings).
type LaunchOptions struct {
	Agent agent.Kind // "" means Claude
	Cmd   string
	Wrap  func(dir, cmd string) string // nil means identity
}

// BusyError says a session is open on the card and not finished, which
// refuses the launch.
type BusyError struct{ Session string }

func (e *BusyError) Error() string { return "card is running in session " + e.Session }

// Launch starts the session that takes a card to its next step and returns
// its name. Any session open on the card (same card tag, same repo root,
// not a hub) refuses it with a BusyError, whatever its step, unless it is
// idle and marked finished: plain idle is not proof its step ended (a
// brainstorm writes spec.md before the human approves it, and an sdd that
// asks in chat reads idle), but the finished mark is, since the session's
// own skill sets it after the human's yes and typing into the session
// clears it. A card with any other open session advances in that session,
// or after it is closed. opt is called only once every refusal check has
// passed, since resolving it writes files.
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
	if step == "" {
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
		if carries(p, repo, slug) && !(p.Finished && StatusWord(hub.StatusFor(p)) == "idle") {
			return "", &BusyError{p.Session}
		}
	}
	if step == "sdd" {
		if err := overlap(repo, slug); err != nil {
			return "", err
		}
	}
	o := opt()
	kind := o.Agent
	if kind == "" {
		kind = agent.Claude
	}
	name := SessionName(names, repo, slug)
	cmd := hub.PromptCommand(o.Cmd, Prompt(kind, c.Stage, slug))
	if o.Wrap != nil {
		cmd = o.Wrap(repo, cmd)
	}
	if _, err := Start(tm, name, repo, cmd, kind, slug, step, 0, 0); err != nil {
		return "", err
	}
	return name, nil
}

// OverlapError says the card's plan declares a file another run holds,
// which refuses the launch: /coop:sdd would stop on the same claim a moment
// later, in a session nobody is watching.
type OverlapError struct{ Run, Path string }

func (e *OverlapError) Error() string {
	return "plan overlaps run " + e.Run + ": " + e.Path
}

// overlap checks slug's plan against every other run's claim. A plan that
// declares no files is checked against nothing.
func overlap(repo, slug string) error {
	files, err := work.PlanFiles(repo, slug)
	if err != nil || len(files) == 0 {
		return err
	}
	claims, err := work.Claims(repo)
	if err != nil {
		return err
	}
	for _, c := range claims {
		if c.Slug == slug {
			continue
		}
		held := map[string]bool{}
		for _, p := range c.Paths {
			held[p] = true
		}
		for _, f := range files {
			if held[f] {
				return &OverlapError{Run: c.Slug, Path: f}
			}
		}
	}
	return nil
}

// carries reports whether p is a non-hub pane of repo tagged with slug.
func carries(p hub.Pane, repo, slug string) bool {
	if p.Hub || p.Card != slug {
		return false
	}
	root, err := work.RepoRoot(p.Path)
	return err == nil && root == repo
}
