package fleet

import (
	"errors"
	"sort"
	"strconv"

	"coop/internal/work"
)

// Offer is a card free to pick up and the step it would get.
type Offer struct {
	Card work.Card
	Step string // brainstorm, plan or sdd
}

// Skip is a card left out for a reason the operator can act on.
type Skip struct{ Slug, Reason string }

// Next is what `coop work next` reports: the offers ranked, the skips in
// slug order, and counts of the cards that are nobody's to pick up.
type Next struct {
	Offers         []Offer // ranked
	Skips          []Skip  // in slug order
	Review, Parked int
	NoTmux         bool // sessions could not be read
}

// ReadNext ranks and filters repo's cards for picking up. self is the
// caller's pane id ("" for none), which never counts as a carrier or a
// holder: a session asking what to do next is not busy with its own card.
// An unreachable tmux is reported in NoTmux rather than failed on, since a
// session coop did not start can still use the store's view.
func ReadNext(tm Tmux, repo, self string) (Next, error) {
	var n Next
	cards, err := work.List(repo)
	if err != nil {
		return n, err
	}
	panes, err := tm.ListSessions()
	if err != nil {
		n.NoTmux = true
		panes = nil
	}
	hs, err := holders(repo, panes, self)
	if err != nil {
		return n, err
	}
	unblocks := map[string]bool{}
	for _, c := range cards {
		if c.Stage != work.StageDone && !c.Parked && c.After != "" && c.After != c.Slug {
			unblocks[c.After] = true
		}
	}
	for _, c := range cards {
		switch {
		case c.Stage == work.StageDone:
			continue
		case c.Stage == work.StageReview:
			n.Review++
			continue
		case c.Parked:
			n.Parked++
			continue
		}
		if s := carrier(panes, repo, c.Slug, self); s != "" {
			n.Skips = append(n.Skips, Skip{c.Slug, "session " + s})
			continue
		}
		if c.Waiting {
			n.Skips = append(n.Skips, Skip{c.Slug, "after " + c.After})
			continue
		}
		step := StepOf(c.Stage)
		if step == "" {
			continue
		}
		if step == "sdd" {
			if err := overlapWith(repo, c.Slug, hs); err != nil {
				var over *OverlapError
				if !errors.As(err, &over) {
					return n, err
				}
				n.Skips = append(n.Skips, Skip{c.Slug, "overlaps " + over.Run + ": " + over.Path})
				continue
			}
		}
		n.Offers = append(n.Offers, Offer{c, step})
	}
	sort.SliceStable(n.Offers, func(i, j int) bool {
		a, b := n.Offers[i].Card, n.Offers[j].Card
		if ra, rb := work.PriorityRank(a.Priority), work.PriorityRank(b.Priority); ra != rb {
			return ra < rb
		}
		if ua, ub := unblocks[a.Slug], unblocks[b.Slug]; ua != ub {
			return ua
		}
		if sa, sb := stageRank(a.Stage), stageRank(b.Stage); sa != sb {
			return sa < sb
		}
		return a.Slug < b.Slug
	})
	return n, nil
}

// stageRank puts the card furthest along first: finishing work beats
// starting it.
func stageRank(s work.Stage) int {
	switch s {
	case work.StageImplementing:
		return 0
	case work.StagePlanned:
		return 1
	case work.StageSpecced:
		return 2
	}
	return 3
}

// FormatNext renders n as tab-separated lines: the offers, the skips, the
// review and parked counts when non-zero, and a note when tmux could not
// be read.
func FormatNext(n Next) []string {
	var out []string
	for _, o := range n.Offers {
		c := o.Card
		stage := string(c.Stage)
		if c.Detail != "" {
			stage += " " + c.Detail
		}
		level := c.Priority
		if level == "" {
			level = "normal"
		}
		name := c.Name
		if name == "" {
			name = "-"
		}
		out = append(out, "card\t"+c.Slug+"\t"+stage+"\t"+level+"\t"+o.Step+"\t"+name+"\t"+work.OneLine(c.Title, 200))
	}
	for _, s := range n.Skips {
		out = append(out, "skip\t"+s.Slug+"\t"+s.Reason)
	}
	if n.Review > 0 {
		out = append(out, "review\t"+strconv.Itoa(n.Review))
	}
	if n.Parked > 0 {
		out = append(out, "parked\t"+strconv.Itoa(n.Parked))
	}
	if n.NoTmux {
		out = append(out, "note\tsessions not checked: tmux unreachable")
	}
	return out
}
