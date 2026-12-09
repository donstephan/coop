package fleet

import (
	"strconv"
	"time"

	"coop/internal/work"
)

// Disposition is where one round entry stands. Only Running and Stopped hold
// a slot.
type Disposition string

const (
	Running    Disposition = "running"
	Stopped    Disposition = "stopped"
	PlanReview Disposition = "plan-review"
	Review     Disposition = "review"
	Done       Disposition = "done"
	Finished   Disposition = "finished"
	Ready      Disposition = "ready"
	Blocked    Disposition = "blocked"
	Parked     Disposition = "parked"
	Missing    Disposition = "missing"
)

func (d Disposition) HoldsSlot() bool { return d == Running || d == Stopped }

type Line struct {
	Pos         int
	Entry       Entry
	Disposition Disposition
	Card        work.Card // zero for Missing
	Session     *Session  // the carrier the disposition was decided on
}

type Status struct {
	Limit, InFlight, Free int
	Lines                 []Line
	Unreadable            []string
	Other                 []Session
	Offer                 []work.Card
}

func active(s Session) bool { return s.Status == "busy" || s.Status == "waiting" }

func planStep(step string) bool { return step == "plan" || step == "brainstorm" }

// pick prefers a session that is active, then an idle one not marked
// finished (someone is still waiting there), then the first.
func pick(carriers []Session) *Session {
	for i := range carriers {
		if active(carriers[i]) {
			return &carriers[i]
		}
	}
	for i := range carriers {
		if !carriers[i].Finished {
			return &carriers[i]
		}
	}
	return &carriers[0]
}

// Classify decides one entry's disposition, first match wins; card nil means
// no such card. A done, review or parked card still names a session open on it. The rules are the spec's table.
func Classify(e Entry, card *work.Card, carriers []Session) (Disposition, *Session) {
	if card == nil {
		return Missing, nil
	}
	var s *Session
	if len(carriers) > 0 {
		s = pick(carriers)
	}
	switch card.Stage {
	case work.StageDone:
		return Done, s
	case work.StageReview:
		return Review, s
	}
	if card.Parked {
		return Parked, s
	}
	if s != nil {
		planned := card.Stage == work.StagePlanned && planStep(s.Step)
		switch {
		case active(*s):
			return Running, s
		case s.Finished && planned:
			return Ready, s
		case s.Finished:
			return Finished, s
		case planned:
			return PlanReview, s
		}
		return Stopped, s
	}
	if card.Waiting {
		return Blocked, nil
	}
	if card.Stage == work.StagePlanned && planStep(e.Step) && !card.Approved {
		return PlanReview, nil
	}
	return Ready, nil
}

// Build classifies every round entry against the cards and sessions. A
// session is a card's carrier when its Card is the slug; Sessions has
// already restricted them to this repo.
func Build(r Round, cards []work.Card, sessions []Session) Status {
	byCard := map[string]*work.Card{}
	for i := range cards {
		byCard[cards[i].Slug] = &cards[i]
	}
	inRound := map[string]bool{}
	st := Status{Limit: r.Limit, Unreadable: r.Unreadable}
	for i, e := range r.Entries {
		inRound[e.Slug] = true
		var carriers []Session
		for _, s := range sessions {
			if s.Card == e.Slug {
				carriers = append(carriers, s)
			}
		}
		card := byCard[e.Slug]
		d, s := Classify(e, card, carriers)
		l := Line{Pos: i + 1, Entry: e, Disposition: d, Session: s}
		if card != nil {
			l.Card = *card
		}
		if d.HoldsSlot() {
			st.InFlight++
		}
		st.Lines = append(st.Lines, l)
	}
	st.Free = max(0, st.Limit-st.InFlight)
	for _, s := range sessions {
		if !inRound[s.Card] {
			st.Other = append(st.Other, s)
		}
	}
	for _, c := range cards {
		if inRound[c.Slug] || c.Waiting || c.Parked {
			continue
		}
		if c.Stage == work.StageSpecced || c.Stage == work.StagePlanned {
			st.Offer = append(st.Offer, c)
		}
	}
	return st
}

// ReadStatus is Build over the repo's round, store and sessions; false when
// there is no round.
func ReadStatus(tm Tmux, repo string) (Status, bool, error) {
	r, ok := ReadRound(repo)
	if !ok {
		return Status{}, false, nil
	}
	cards, err := work.List(repo)
	if err != nil {
		return Status{}, true, err
	}
	sessions, err := Sessions(tm, repo)
	if err != nil {
		return Status{}, true, err
	}
	return Build(r, cards, sessions), true, nil
}

// agentSuffix names the provider after the step only when the round does,
// so a round of plain lines prints exactly what it always did.
func agentSuffix(e Entry) string {
	if e.Agent == "" {
		return ""
	}
	return " " + string(e.Agent)
}

// FormatStatus is the tab-separated form `coop work status` prints.
func FormatStatus(s Status, now time.Time) []string {
	out := []string{"round\tlimit " + strconv.Itoa(s.Limit) +
		"\tin flight " + strconv.Itoa(s.InFlight) + "\tfree " + strconv.Itoa(s.Free)}
	for _, l := range s.Lines {
		stage := "-"
		if l.Disposition != Missing {
			stage = string(l.Card.Stage)
			if l.Card.Detail != "" {
				stage += " " + l.Card.Detail
			}
		}
		line := strconv.Itoa(l.Pos) + "\t" + string(l.Disposition) + "\t" +
			l.Entry.Slug + "\t" + l.Entry.Step + agentSuffix(l.Entry) + "\t" + stage
		if l.Session != nil {
			line += "\t" + l.Session.Name + " " + l.Session.Status + " " + Age(now.Sub(l.Session.Since))
		}
		if l.Disposition == Blocked {
			line += "\tafter " + l.Card.After
		}
		out = append(out, line)
	}
	for _, u := range s.Unreadable {
		out = append(out, "unreadable\t"+u)
	}
	for _, o := range s.Other {
		card := o.Card
		if card == "" {
			card = "-"
		}
		out = append(out, "session\t"+o.Name+"\t"+card+"\t"+o.Status)
	}
	for _, c := range s.Offer {
		out = append(out, "offer\t"+c.Slug+"\t"+string(c.Stage))
	}
	return out
}
