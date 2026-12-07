package fleet

import (
	"strconv"
	"time"
)

// Wake lists what is worth waking the commander for at this tick, and
// nothing while no slot is free: a card that finished over the limit is
// reported by the next status, whatever woke it. A card is a trigger when it
// stopped holding a slot since prev, or became ready; the limit is compared
// with base so a raise survives a skipped tick. seenPlanReview holds the
// cards that have been plan-review at an earlier tick, because a plan
// session going idle again after the human talked in it is the conversation
// and not news.
func Wake(base, prev, cur Status, seenPlanReview map[string]bool) []string {
	if cur.Free == 0 {
		return nil
	}
	was := map[string]Disposition{}
	for _, l := range prev.Lines {
		was[l.Entry.Slug] = l.Disposition
	}
	var out []string
	for _, l := range cur.Lines {
		d, ok := was[l.Entry.Slug]
		if !ok {
			continue
		}
		switch {
		case d.HoldsSlot() && !l.Disposition.HoldsSlot():
			if l.Disposition == PlanReview && l.Session != nil && seenPlanReview[l.Entry.Slug] {
				continue
			}
			out = append(out, string(l.Disposition)+" "+l.Entry.Slug)
		case l.Disposition == Ready && d != Ready:
			out = append(out, "ready "+l.Entry.Slug)
		}
	}
	if cur.Limit > base.Limit {
		out = append(out, "limit "+strconv.Itoa(base.Limit)+" "+strconv.Itoa(cur.Limit))
	}
	return out
}

// Watch blocks until Wake is non-empty, or timeout passes and it returns
// "timeout". With no round at the first read it returns "no round" at once;
// a tick that cannot read the round later, or reads it with no entries after
// it had some, is skipped and compares nothing.
func Watch(read func() (Status, bool, error), sleep func(time.Duration), now func() time.Time, timeout time.Duration) ([]string, error) {
	base, ok, err := read()
	if err != nil {
		return nil, err
	}
	if !ok {
		return []string{"no round"}, nil
	}
	seen := map[string]bool{}
	note := func(s Status) {
		for _, l := range s.Lines {
			if l.Disposition == PlanReview {
				seen[l.Entry.Slug] = true
			}
		}
	}
	note(base)
	prev := base
	deadline := now().Add(timeout)
	for {
		sleep(time.Second)
		cur, ok, err := read()
		if err != nil {
			return nil, err
		}
		if ok && len(cur.Lines) == 0 && len(prev.Lines) > 0 {
			ok = false // an emptied or half-written round.md is not a round
		}
		if ok {
			if w := Wake(base, prev, cur, seen); len(w) > 0 {
				return w, nil
			}
			note(cur)
			prev = cur
		}
		if !now().Before(deadline) {
			return []string{"timeout"}, nil
		}
	}
}
