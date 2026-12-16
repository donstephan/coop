// Package work reads the per-repo work store under .coop/work/. A card's
// stage is derived from which files exist in its directory; nothing stores a
// status, so there is no field to drift out of step with the files.
package work

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type Stage string

const (
	StageInbox        Stage = "inbox"
	StageSpecced      Stage = "specced"
	StagePlanned      Stage = "planned"
	StageImplementing Stage = "implementing"
	StageReview       Stage = "review"
	StageDone         Stage = "done"
)

type Card struct {
	Slug  string `json:"slug"`
	Dir   string `json:"dir"`
	Stage Stage  `json:"stage"`
	Title string `json:"title"` // first non-empty body line of task.md
	// Name is the short title from task.md's header, empty when none;
	// Priority is "high" or "low", empty for normal.
	Name     string `json:"name,omitempty"`
	Priority string `json:"priority,omitempty"`
	From     string `json:"from,omitempty"`
	After    string `json:"after,omitempty"`
	Waiting  bool   `json:"waiting,omitempty"` // not done, After set, that card exists and is not done
	// Parked is parked.md existing: a decided "not now" that sits beside
	// the stage rather than replacing it. ParkedOn is that file's date line,
	// empty when the line is not a date.
	Parked   bool   `json:"parked,omitempty"`
	ParkedOn string `json:"parked_on,omitempty"`
	Detail   string `json:"detail,omitempty"` // "4/9" implementing, "7 tasks" planned
	Preview  string `json:"-"`                // file the board previews for this card
}

const maxSlug = 80

// Root is the store's directory for a repo.
func Root(repo string) string { return filepath.Join(repo, ".coop", "work") }

// RepoRoot walks up from dir to the nearest ancestor holding a .git entry. A
// file counts as well as a directory, since a linked checkout has a file. A
// directory with no HEAD doesn't, as it doesn't for git: Codex's sandbox
// leaves empty ones behind, and one in /tmp would claim everything there.
func RepoRoot(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for d := abs; ; {
		git := filepath.Join(d, ".git")
		if st, err := os.Lstat(git); err == nil {
			if !st.IsDir() {
				return d, nil
			}
			if _, err := os.Lstat(filepath.Join(git, "HEAD")); err == nil {
				return d, nil
			}
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", fmt.Errorf("no git repository at or above %s", abs)
		}
		d = parent
	}
}

// ValidSlug is what keeps a slug usable as exactly one path component.
func ValidSlug(s string) bool {
	if s == "" || len(s) > maxSlug {
		return false
	}
	for i, r := range s {
		alnum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if i == 0 && !alnum {
			return false
		}
		if !alnum && r != '.' && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// dated matches a slug NewSlug could have made: a date, then a topic.
var dated = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}-[A-Za-z0-9]`)

// NewSlug dates a topic so cards sort by creation and two topics rarely collide.
func NewSlug(topic string, now time.Time) string {
	t := strings.Trim(nonAlnum.ReplaceAllString(strings.ToLower(topic), "-"), "-")
	if words := strings.Split(t, "-"); len(words) > 5 {
		t = strings.Join(words[:5], "-")
	}
	if t == "" {
		t = "task"
	}
	return now.Format("2006-01-02") + "-" + t
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// stageOf derives a stage from the card's files. inLedger says an open
// ledger entry carries the card's slug: the direct path (/coop:tdd) never
// makes run/, so that entry is the only sign it is finished and awaiting
// its close, and without it the card would read as inbox until then.
func stageOf(dir string, inLedger bool) Stage {
	switch {
	case exists(filepath.Join(dir, "done.md")):
		return StageDone
	case exists(filepath.Join(dir, "run", "run.md")):
		return StageImplementing
	case exists(filepath.Join(dir, "run", "review.md")), inLedger:
		return StageReview
	case exists(filepath.Join(dir, "plan.md")):
		return StagePlanned
	case exists(filepath.Join(dir, "spec.md")):
		return StageSpecced
	}
	return StageInbox
}

// taskHeader is task.md's optional header. Name is the short title, kept
// apart from Title, the first body line.
type taskHeader struct{ From, After, Priority, Name, Title string }

// splitTask cuts task.md into its header lines and the body after them. The
// header is the leading run of from:/after:/priority:/title: lines (any
// order, so an older or newer file still reads), then one blank separator if
// there is one; a leading blank line alone is the empty header Add writes to
// keep text that merely looks like one.
func splitTask(raw string) (header []string, body string) {
	rest := raw
	for rest != "" {
		line, tail, _ := strings.Cut(rest, "\n")
		if !headerKey(strings.TrimSpace(line)) {
			break
		}
		header = append(header, strings.TrimSpace(line))
		rest = tail
	}
	if line, tail, _ := strings.Cut(rest, "\n"); strings.TrimSpace(line) == "" && rest != "" {
		rest = tail
	}
	return header, rest
}

func headerKey(line string) bool {
	for _, k := range []string{"from:", "after:", "priority:", "title:"} {
		if strings.HasPrefix(line, k) {
			return true
		}
	}
	return false
}

// parseTask reads the optional header and the title. A header value that is
// not valid is dropped rather than trusted: After is later used to look up a
// directory. The file is read whole, since a line-length limit would
// silently lose the title.
func parseTask(path string) (h taskHeader) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines, body := splitTask(string(raw))
	for _, line := range lines {
		k, v, _ := strings.Cut(line, ":")
		v = strings.TrimSpace(v)
		switch k {
		case "from":
			if ValidSlug(v) {
				h.From = v
			}
		case "after":
			if ValidSlug(v) {
				h.After = v
			}
		case "priority":
			if v == "high" || v == "low" {
				h.Priority = v
			}
		case "title":
			if ValidName(v) {
				h.Name = v
			}
		}
	}
	for _, line := range strings.Split(body, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			h.Title = line
			break
		}
	}
	return
}

// ledgered returns the slugs carried by the entries in the repo's open
// ledger — the fourth |-separated field; a three-field entry carries none.
// A missing or unreadable ledger promotes nothing.
func ledgered(repo string) map[string]bool {
	raw, err := os.ReadFile(filepath.Join(repo, ".coop", "ledger", "open.md"))
	if err != nil {
		return nil
	}
	tagged := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		if e, ok := ParseEntry(line); ok && e.Slug != "" {
			tagged[e.Slug] = true
		}
	}
	return tagged
}

func load(repo, slug string, tagged map[string]bool) Card {
	dir := filepath.Join(Root(repo), slug)
	c := Card{Slug: slug, Dir: dir, Stage: stageOf(dir, tagged[slug])}
	h := parseTask(filepath.Join(dir, "task.md"))
	c.From, c.After, c.Priority, c.Name, c.Title = h.From, h.After, h.Priority, h.Name, h.Title
	if c.Title == "" {
		c.Title = slug
	}
	c.Waiting = waiting(repo, c)
	c.Parked, c.ParkedOn = parkedOf(dir)
	c.Detail = detailOf(dir, c.Stage)
	c.Preview = previewOf(dir, c.Stage)
	return c
}

// parkedOf reads parked.md. Its date comes from the file's first line, not
// its mtime, which git does not keep: a fresh checkout would make every
// parked card look parked today.
func parkedOf(dir string) (bool, string) {
	raw, err := os.ReadFile(filepath.Join(dir, "parked.md"))
	if err != nil {
		return false, ""
	}
	first, _, _ := strings.Cut(string(raw), "\n")
	first = strings.TrimSpace(first)
	if _, err := time.Parse("2006-01-02", first); err != nil {
		return true, ""
	}
	return true, first
}

// waiting reads the predecessor's stage straight off its directory rather
// than loading it as a card, so an after: cycle cannot recurse. A vanished
// predecessor must not hide the card forever, and a done card waits on
// nothing. Only done matters here, so the ledger is not consulted.
func waiting(repo string, c Card) bool {
	if c.After == "" || c.Stage == StageDone {
		return false
	}
	dir := filepath.Join(Root(repo), c.After)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return false
	}
	return stageOf(dir, false) != StageDone
}

// List returns every card, done included, sorted by slug.
func List(repo string) ([]Card, error) {
	entries, err := os.ReadDir(Root(repo))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	tagged := ledgered(repo) // once per call, not once per card
	var cards []Card
	for _, e := range entries {
		if !e.IsDir() || !ValidSlug(e.Name()) {
			continue
		}
		cards = append(cards, load(repo, e.Name(), tagged))
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].Slug < cards[j].Slug })
	return cards, nil
}

// Get returns one card, with an error wrapping os.ErrNotExist when absent.
func Get(repo, slug string) (Card, error) {
	if !ValidSlug(slug) {
		return Card{}, fmt.Errorf("invalid slug %q: %w", slug, os.ErrNotExist)
	}
	info, err := os.Stat(filepath.Join(Root(repo), slug))
	if err != nil {
		return Card{}, err
	}
	if !info.IsDir() {
		return Card{}, fmt.Errorf("%s is not a card: %w", slug, os.ErrNotExist)
	}
	return load(repo, slug, ledgered(repo)), nil
}
