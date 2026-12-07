package fleet

import (
	"fmt"
	"time"

	"coop/internal/hub"
	"coop/internal/work"
)

// Session is one non-hub session as the commander sees it.
type Session struct {
	Name, Pane, Path, Card, Status string // Status: busy, waiting or idle
	Step                           string // StepMarker
	Finished                       bool   // FinishedMarker
	Since                          time.Time
}

// StatusWord is the three-word vocabulary the CLI prints. Done and the
// unknown statuses read idle: nothing is running either way.
func StatusWord(s hub.Status) string {
	switch s {
	case hub.StatusWorking:
		return "busy"
	case hub.StatusNeedsInput:
		return "waiting"
	}
	return "idle"
}

// Sessions lists repo's non-hub panes in tmux order, with each pane's
// step and finished mark. A pane is repo's when its session path's repo root is repo,
// so the same slug in another checkout is not this repo's session. Status
// is derived with StatusFor and never through DoneTracker: a CLI must not
// write done marks.
func Sessions(tm Tmux, repo string) ([]Session, error) {
	return sessions(tm, repo)
}

func sessions(tm Tmux, repo string) ([]Session, error) {
	panes, err := tm.ListSessions()
	if err != nil {
		return nil, err
	}
	roots := map[string]bool{}
	var out []Session
	for _, p := range panes {
		if p.Hub {
			continue
		}
		mine, ok := roots[p.Path]
		if !ok {
			root, err := work.RepoRoot(p.Path)
			mine = err == nil && root == repo
			roots[p.Path] = mine
		}
		if !mine {
			continue
		}
		s := Session{
			Name: p.Session, Pane: p.ID, Path: p.Path, Card: p.Card,
			Step: p.Step, Finished: p.Finished,
			Status: StatusWord(hub.StatusFor(p)), Since: p.Since(),
		}
		out = append(out, s)
	}
	return out, nil
}

// FormatSession is name, card and step ("-" when none), status and age,
// tab-separated.
func FormatSession(s Session, now time.Time) string {
	card, step := s.Card, s.Step
	if card == "" {
		card = "-"
	}
	if step == "" {
		step = "-"
	}
	return s.Name + "\t" + card + "\t" + step + "\t" + s.Status + "\t" + Age(now.Sub(s.Since))
}

// Age renders d as whole minutes, or whole hours from an hour up.
func Age(d time.Duration) string {
	if d >= time.Hour {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dm", int(d/time.Minute))
}
