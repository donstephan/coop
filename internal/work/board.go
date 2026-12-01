package work

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Counts tallies a repo's open, non-waiting cards. Specced counts as planned;
// a waiting card is counted nowhere.
type Counts struct{ Review, Implementing, Planned, Inbox int }

// RepoBoard is one repo's open cards in board order.
type RepoBoard struct {
	Repo   string
	Cards  []Card
	Counts Counts
}

func stageRank(s Stage) int {
	switch s {
	case StageReview:
		return 0
	case StageImplementing:
		return 1
	case StagePlanned:
		return 2
	case StageSpecced:
		return 3
	}
	return 4
}

// Boards reads each repo's open cards. A repo that cannot be read yields an
// empty board rather than an error, so one bad path never hides the rest.
func Boards(repos []string) []RepoBoard {
	seen := map[string]bool{}
	var out []RepoBoard
	for _, r := range repos {
		r = filepath.Clean(r)
		if seen[r] {
			continue
		}
		seen[r] = true
		b := RepoBoard{Repo: r}
		cards, err := List(r)
		if err == nil {
			for _, c := range cards {
				if c.Stage != StageDone {
					b.Cards = append(b.Cards, c)
				}
			}
		}
		sort.SliceStable(b.Cards, func(i, j int) bool {
			return stageRank(b.Cards[i].Stage) < stageRank(b.Cards[j].Stage)
		})
		for _, c := range b.Cards {
			if c.Waiting {
				continue
			}
			switch c.Stage {
			case StageReview:
				b.Counts.Review++
			case StageImplementing:
				b.Counts.Implementing++
			case StagePlanned, StageSpecced:
				b.Counts.Planned++
			default:
				b.Counts.Inbox++
			}
		}
		out = append(out, b)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Counts.Review > 0) != (b.Counts.Review > 0) {
			return a.Counts.Review > 0
		}
		if len(a.Cards) != len(b.Cards) {
			return len(a.Cards) > len(b.Cards)
		}
		if ba, bb := filepath.Base(a.Repo), filepath.Base(b.Repo); ba != bb {
			return ba < bb
		}
		return a.Repo < b.Repo
	})
	return out
}

var datedPrefix = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}-`)

// ShortSlug strips the leading date NewSlug adds.
func ShortSlug(slug string) string {
	if dated.MatchString(slug) {
		return datedPrefix.ReplaceAllString(slug, "")
	}
	return slug
}

func detailOf(dir string, s Stage) string {
	switch s {
	case StageImplementing:
		raw, err := os.ReadFile(filepath.Join(dir, "run", "progress.md"))
		if err != nil {
			return ""
		}
		done, total := 0, 0
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if len(line) >= 6 && strings.HasPrefix(line, "- [") && line[4] == ']' && line[5] == ' ' {
				total++
				if line[3] == 'x' || line[3] == 'X' {
					done++
				}
			}
		}
		if total == 0 {
			return ""
		}
		return strconv.Itoa(done) + "/" + strconv.Itoa(total)
	case StagePlanned:
		raw, err := os.ReadFile(filepath.Join(dir, "plan.md"))
		if err != nil {
			return ""
		}
		n := 0
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "### Task") {
				n++
			}
		}
		switch n {
		case 0:
			return ""
		case 1:
			return "1 task"
		}
		return strconv.Itoa(n) + " tasks"
	}
	return ""
}

func previewOf(dir string, s Stage) string {
	var names []string
	if s == StageReview {
		names = append(names, filepath.Join("run", "review.md"))
	}
	names = append(names, "plan.md", "spec.md", "task.md")
	for _, n := range names {
		if p := filepath.Join(dir, n); exists(p) {
			return p
		}
	}
	return ""
}
