package fleet

import (
	"errors"
	"fmt"
	"os"

	"coop/internal/hub"
	"coop/internal/work"
)

// BusyError says a session is open on the card and not finished, which
// refuses a take.
type BusyError struct{ Session string }

func (e *BusyError) Error() string { return "card is running in session " + e.Session }

// OverlapError says the card's plan declares a file another run holds,
// which refuses a take and keeps the card out of next: /coop:sdd would stop
// on the same claim a moment later.
type OverlapError struct{ Run, Path string }

func (e *OverlapError) Error() string {
	return "plan overlaps run " + e.Run + ": " + e.Path
}

// ErrNoPane says the caller has no pane coop can tag: no $TMUX_PANE, or one
// the coop socket does not list.
var ErrNoPane = errors.New("this session was not started by coop")

// stepFor is the step c would be picked up for, or why it cannot be: a
// parked, waiting, in-review or done card is nobody's to start.
func stepFor(c work.Card) (string, error) {
	switch {
	case c.Parked:
		return "", fmt.Errorf("card %s is parked", c.Slug)
	case c.Waiting:
		return "", fmt.Errorf("card %s is waiting on %s", c.Slug, c.After)
	case c.Stage == work.StageReview:
		return "", fmt.Errorf("card %s is awaiting review; close it with /coop:ledger", c.Slug)
	case c.Stage == work.StageDone:
		return "", fmt.Errorf("card %s is done", c.Slug)
	}
	step := StepOf(c.Stage)
	if step == "" {
		return "", fmt.Errorf("card %s at stage %s has nothing to start", c.Slug, c.Stage)
	}
	return step, nil
}

// holder is a card and the files it holds.
type holder struct {
	Slug  string
	Paths []string
}

// holders is every card in repo holding files: each live run manifest
// (work.Claims), and each card a pane other than self carries with step
// "sdd" that has no manifest yet, holding its plan's declared files. The
// second closes the window between a take and /coop:sdd writing its
// manifest, where another session would be offered an overlapping card. A
// finished idle pane holds nothing.
func holders(repo string, panes []hub.Pane, self string) ([]holder, error) {
	claims, err := work.Claims(repo)
	if err != nil {
		return nil, err
	}
	var hs []holder
	seen := map[string]bool{}
	for _, c := range claims {
		hs = append(hs, holder{c.Slug, c.Paths})
		seen[c.Slug] = true
	}
	for _, p := range panes {
		if p.Step != "sdd" || p.Card == "" || seen[p.Card] || (self != "" && p.ID == self) ||
			finishedIdle(p) || !carries(p, repo, p.Card) {
			continue
		}
		files, err := work.PlanFiles(repo, p.Card)
		if errors.Is(err, os.ErrNotExist) {
			// A tag outliving its card holds nothing.
			continue
		}
		if err != nil {
			return nil, err
		}
		seen[p.Card] = true
		if len(files) > 0 {
			hs = append(hs, holder{p.Card, files})
		}
	}
	return hs, nil
}

// overlapWith is the first file slug's plan declares that another card in
// hs holds, as an *OverlapError; nil when none or the plan declares none.
// A card's own hold is no overlap, so resuming an interrupted run is not
// refused by its own manifest.
func overlapWith(repo, slug string, hs []holder) error {
	files, err := work.PlanFiles(repo, slug)
	if err != nil || len(files) == 0 {
		return err
	}
	for _, h := range hs {
		if h.Slug == slug {
			continue
		}
		held := map[string]bool{}
		for _, p := range h.Paths {
			held[p] = true
		}
		for _, f := range files {
			if held[f] {
				return &OverlapError{Run: h.Slug, Path: f}
			}
		}
	}
	return nil
}

// carrier is the session of a pane, other than self, that carries slug in
// repo and is not both finished and idle; "" when none. Plain idle is not
// proof a step ended (a brainstorm writes spec.md before the human approves
// it, and an sdd that asks in chat reads idle), but the finished mark is,
// since the session's own skill sets it after the human's yes and typing
// into the session clears it.
func carrier(panes []hub.Pane, repo, slug, self string) string {
	for _, p := range panes {
		if self != "" && p.ID == self {
			continue
		}
		if carries(p, repo, slug) && !finishedIdle(p) {
			return p.Session
		}
	}
	return ""
}

func finishedIdle(p hub.Pane) bool {
	return p.Finished && StatusWord(hub.StatusFor(p)) == "idle"
}

// carries reports whether p is a non-hub pane of repo tagged with slug.
func carries(p hub.Pane, repo, slug string) bool {
	if p.Hub || p.Card != slug {
		return false
	}
	root, err := work.RepoRoot(p.Path)
	return err == nil && root == repo
}
