package work

import (
	"fmt"
	"strings"
	"unicode"
)

const (
	noteMaxCards = 15
	noteMaxTitle = 120
)

// SessionNote is the text a session is given at start: how to capture a
// follow-up, and what is open in its repo. It is empty for no repo.
func SessionNote(repo string) string {
	if repo == "" {
		return ""
	}
	lines := []string{
		`Follow-ups for this repo are captured with: coop work add "<what and why>" --title "<short title>" [--after <slug>]`,
		"Open work in this repo is listed with: coop work ls",
	}
	// Parked cards are a decided "not now": a tally says they exist, and
	// their titles stay out of every session's context.
	var cards []Card
	parked := 0
	if bs := Boards([]string{repo}); len(bs) > 0 {
		for _, c := range bs[0].Cards {
			if c.Parked {
				parked++
				continue
			}
			cards = append(cards, c)
		}
	}
	if len(cards) > 0 {
		lines = append(lines, "", "Open work in this repo:")
		for i, c := range cards {
			if i == noteMaxCards {
				lines = append(lines, fmt.Sprintf("…and %d more", len(cards)-noteMaxCards))
				break
			}
			who := c.Slug
			if c.Name != "" {
				who = fmt.Sprintf("%s (%s)", c.Name, c.Slug)
			}
			line := fmt.Sprintf("%-12s %s — %s", c.Stage, who, OneLine(c.Title, noteMaxTitle))
			if c.Priority != "" {
				line += " [" + c.Priority + "]"
			}
			if c.Waiting {
				line += " [waits on " + c.After + "]"
			}
			lines = append(lines, line)
		}
	}
	if parked > 0 {
		if len(cards) == 0 {
			lines = append(lines, "")
		}
		lines = append(lines, fmt.Sprintf("+%d parked (coop work ls --all)", parked))
	}
	return strings.Join(lines, "\n")
}

// OneLine flattens s to a single line: each run of whitespace or control
// runes becomes one space, and the result is cut to max runes with an ellipsis.
func OneLine(s string, max int) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	rs := []rune(b.String())
	if len(rs) > max {
		return string(rs[:max-1]) + "…"
	}
	return string(rs)
}
