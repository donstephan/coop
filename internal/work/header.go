package work

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxName = 50

// ValidName says whether s can be a card's short title: one line, not blank,
// at most maxName runes, no control characters (a title is printed into
// terminals and prompts).
func ValidName(s string) bool {
	if strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > maxName {
		return false
	}
	return !strings.ContainsFunc(s, unicode.IsControl)
}

// PriorityRank orders priorities for sorting: high first, low last.
func PriorityRank(p string) int {
	switch p {
	case "high":
		return 0
	case "low":
		return 2
	}
	return 1
}

// Label is what a card is called on screen: its short title, else its slug
// without the date.
func Label(c Card) string {
	if c.Name != "" {
		return c.Name
	}
	return ShortSlug(c.Slug)
}

// SetPriority sets a card's level: high, normal or low. Normal is stored as
// no line. A done card is refused, since nothing is left to rank.
func SetPriority(repo, slug, level string) error {
	switch level {
	case "high", "low":
	case "normal":
		level = ""
	default:
		return fmt.Errorf("invalid priority %q: want high, normal or low", level)
	}
	c, err := Get(repo, slug)
	if err != nil {
		return err
	}
	if c.Stage == StageDone {
		return fmt.Errorf("%s is done", slug)
	}
	return setHeader(repo, slug, "priority", level)
}

// SetTitle sets a card's short title, replacing any earlier one.
func SetTitle(repo, slug, title string) error {
	title = strings.TrimSpace(title)
	if !ValidName(title) {
		return fmt.Errorf("invalid title %q: one line of at most %d characters", title, maxName)
	}
	return setHeader(repo, slug, "title", title)
}

// setHeader rewrites task.md's header with key set to value ("" removes
// it), leaving the body bytes untouched. The header is re-emitted in a fixed
// order with the old keys first, so an older binary still reads from: and
// after:; a line that no longer parses is dropped on the way.
func setHeader(repo, slug, key, value string) error {
	if _, err := Get(repo, slug); err != nil {
		return err
	}
	path := filepath.Join(Root(repo), slug, "task.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines, body := splitTask(string(raw))
	vals := map[string]string{}
	for _, line := range lines {
		k, v, _ := strings.Cut(line, ":")
		vals[k] = strings.TrimSpace(v)
	}
	vals[key] = value

	var out strings.Builder
	for _, k := range []string{"from", "after", "priority", "title"} {
		v := vals[k]
		ok := false
		switch k {
		case "from", "after":
			ok = ValidSlug(v)
		case "priority":
			ok = v == "high" || v == "low"
		case "title":
			ok = ValidName(v)
		}
		if ok {
			out.WriteString(k + ": " + v + "\n")
		}
	}
	switch {
	case out.Len() > 0:
		out.WriteString("\n")
	case headerLike(body):
		out.WriteString("\n")
	}
	out.WriteString(body)

	tmp, err := os.CreateTemp(filepath.Dir(path), ".task-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(out.String()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
