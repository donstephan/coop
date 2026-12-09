package hub

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// Status is derived fresh from each poll — never stored.
type Status int

const (
	StatusIdle Status = iota
	StatusWorking
	StatusDone // recently finished working, unseen — set by DoneTracker
	StatusNeedsInput
)

func (s Status) String() string {
	switch s {
	case StatusNeedsInput:
		return "NEEDS INPUT"
	case StatusDone:
		return "done"
	case StatusWorking:
		return "working"
	default:
		return "idle"
	}
}

// hasBell reports the needs-input title signals: tmux's latched bell
// flag or the 🔔 Claude Code puts in the title.
func hasBell(p Pane) bool {
	return p.Bell || strings.Contains(p.Title, "🔔") || codexAsk(p.Title)
}

// titleSpinner reports a braille spinner frame leading the title —
// Claude Code's "working" marker.
func titleSpinner(title string) bool {
	r, _ := utf8.DecodeRuneInString(title)
	return r >= 0x2800 && r <= 0x28FF
}

// StatusFor derives a pane's status. The hook-published state (Claude,
// from the pane's @coop_claude_status options — see hook.go) beats the
// title heuristics, except where the title proves it stale: no hook
// event fires between approving a tool run and its PostToolUse, so
// waiting + spinner means the dialog was answered; and nothing fires on
// an esc-interrupt, so busy + bell means Claude rang for input since.
// Panes publishing nothing (launched outside coop) read from the title
// alone — rules from live observation (2026-07-23): braille spinner =
// working, bell/🔔 = needs input, otherwise idle.
func StatusFor(p Pane) Status {
	if p.Claude != nil {
		if st, ok := p.Claude.status(); ok {
			if st == StatusNeedsInput && titleSpinner(p.Title) {
				return StatusWorking
			}
			if st == StatusWorking && hasBell(p) {
				return StatusNeedsInput
			}
			// Codex: answering one of two subagents' dialogs publishes
			// idle while the other is still open, and only the title knows.
			if st == StatusIdle && codexAsk(p.Title) {
				return StatusNeedsInput
			}
			return st
		}
	}
	if hasBell(p) {
		return StatusNeedsInput
	}
	if titleSpinner(p.Title) {
		return StatusWorking
	}
	return StatusIdle
}

// DeriveStatuses fills each pane's Status — derived fresh every poll,
// never stored.
func DeriveStatuses(panes []Pane) {
	for i := range panes {
		panes[i].Status = StatusFor(panes[i])
	}
}

// SortPanes orders panes for display: contiguous repo groups (Pane.Repo)
// in alphabetical order, rows within a group in tmux's own order
// (stable). Status never moves a row — a jumpy list is worse than a
// glance at the status column, and tab jumps to whatever needs input.
func SortPanes(panes []Pane) {
	sort.SliceStable(panes, func(i, j int) bool {
		return panes[i].Repo() < panes[j].Repo()
	})
}

// codexAsk reports Codex's own needs-input title: a bracketed marker
// then "Action Required". The prefix is matched whole so a topic that
// merely says "Action Required" does not read as waiting.
func codexAsk(title string) bool {
	return strings.HasPrefix(title, "[ ! ] Action Required") ||
		strings.HasPrefix(title, "[ . ] Action Required")
}
