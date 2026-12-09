package fleet

import (
	"os"
	"strconv"
	"strings"

	"coop/internal/agent"
	"coop/internal/hub"
	"coop/internal/work"
)

const defaultLimit = 3

// Entry is one round line. Agent is "" when the line names none, which
// leaves the choice to `coop work launch`.
type Entry struct {
	Slug, Step string
	Agent      agent.Kind
}

type Round struct {
	Limit      int
	Entries    []Entry
	Unreadable []string
}

// ParseRound is lenient on purpose: round.md is written by a model, so
// bullets, numbering, CRLF and trailing spaces all parse, and anything else
// is reported rather than rejected.
func ParseRound(text string) Round {
	r := Round{Limit: defaultLimit}
	seen := map[string]bool{}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" {
			continue
		}
		if v, ok := cutLimit(stripBullet(line)); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				r.Limit = n
			}
			continue
		}
		f := strings.Fields(stripBullet(line))
		if len(f) < 2 || len(f) > 3 || !work.ValidSlug(f[0]) || !hub.ValidStep(f[1]) {
			r.Unreadable = append(r.Unreadable, line)
			continue
		}
		var kind agent.Kind
		if len(f) == 3 {
			k, ok := agent.Parse(f[2])
			if !ok {
				r.Unreadable = append(r.Unreadable, line)
				continue
			}
			kind = k
		}
		if seen[f[0]] {
			continue
		}
		seen[f[0]] = true
		r.Entries = append(r.Entries, Entry{Slug: f[0], Step: f[1], Agent: kind})
	}
	return r
}

// cutLimit matches a `limit:` line whatever its case, after a bullet.
func cutLimit(line string) (string, bool) {
	line = strings.TrimSpace(line)
	if len(line) >= 6 && strings.EqualFold(line[:6], "limit:") {
		return line[6:], true
	}
	return "", false
}

func stripBullet(line string) string {
	if line[0] == '-' || line[0] == '*' {
		return line[1:]
	}
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i > 0 && i < len(line) && (line[i] == '.' || line[i] == ')') {
		return line[i+1:]
	}
	return line
}

// ReadRound reports false when round.md is absent or unreadable; an empty
// file is still a round.
func ReadRound(repo string) (Round, bool) {
	b, err := os.ReadFile(work.RoundFile(repo))
	if err != nil {
		return Round{}, false
	}
	return ParseRound(string(b)), true
}
