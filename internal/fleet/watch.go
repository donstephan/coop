package fleet

import (
	"fmt"
	"sort"
	"time"

	"coop/internal/work"
)

// Snapshot is what the commander watches: every card's stage in a repo,
// the repo's sessions tagged with one of those cards, and every live pane
// of the repo.
type Snapshot struct {
	Stages map[string]work.Stage
	Tagged map[string]Session // by pane id
	Live   map[string]bool    // every non-hub pane id in repo, tagged or not
}

// Snap reads the repo's card stages and the repo's live sessions (by the
// same rule as Sessions, so the same slug in another checkout is not this
// repo's session). It reads no steps: it runs every second, and a step is
// one tmux call per tagged pane that Changes never looks at.
func Snap(tm Tmux, repo string) (Snapshot, error) {
	cards, err := work.List(repo)
	if err != nil {
		return Snapshot{}, err
	}
	snap := Snapshot{Stages: map[string]work.Stage{}, Tagged: map[string]Session{}, Live: map[string]bool{}}
	for _, c := range cards {
		snap.Stages[c.Slug] = c.Stage
	}
	list, err := sessions(tm, repo, false)
	if err != nil {
		return Snapshot{}, err
	}
	for _, s := range list {
		snap.Live[s.Pane] = true
		if _, ok := snap.Stages[s.Card]; ok {
			snap.Tagged[s.Pane] = s
		}
	}
	return snap, nil
}

// Changes lists what a commander should wake for: a card's stage differing
// from base, a tagged session going idle between prev and cur, a session
// tagged in prev whose pane is gone from cur. Idle is per poll so that
// idle→busy→idle is seen; a pane that loses its tag but lives on (Launch
// untags a carrier it takes over) has not ended. New cards, new sessions
// and busy/waiting flips are noise and produce nothing.
func Changes(base, prev, cur Snapshot) []string {
	var out []string
	for slug, was := range base.Stages {
		if now, ok := cur.Stages[slug]; ok && now != was {
			out = append(out, fmt.Sprintf("stage %s %s %s", slug, was, now))
		}
	}
	for id, was := range prev.Tagged {
		if !cur.Live[id] {
			out = append(out, fmt.Sprintf("ended %s %s", was.Name, was.Card))
			continue
		}
		if now, ok := cur.Tagged[id]; ok && was.Status != "idle" && now.Status == "idle" {
			out = append(out, fmt.Sprintf("idle %s %s", now.Name, now.Card))
		}
	}
	sort.Strings(out)
	return out
}

// Watch blocks until Changes is non-empty, or timeout passes and it returns
// "timeout". Stages are compared with the first snapshot; sessions with the
// previous poll, so a pane tagged after the first is tracked from the poll
// it is first seen in.
func Watch(snap func() (Snapshot, error), sleep func(time.Duration), now func() time.Time, timeout time.Duration) ([]string, error) {
	base, err := snap()
	if err != nil {
		return nil, err
	}
	prev := base
	deadline := now().Add(timeout)
	for {
		sleep(time.Second)
		cur, err := snap()
		if err != nil {
			return nil, err
		}
		if ch := Changes(base, prev, cur); len(ch) > 0 {
			return ch, nil
		}
		if !now().Before(deadline) {
			return []string{"timeout"}, nil
		}
		prev = cur
	}
}
