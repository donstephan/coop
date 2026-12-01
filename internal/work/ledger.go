package work

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
)

// Entry is one line of the ledger's open.md, written as
// "- YYYY-MM-DD HH:MM | path/one.go, path/two.go | summary | <slug>".
// The slug field is optional. This file is the only place that format is
// read or written; the skills reach it through coop work ledger.
type Entry struct {
	Time    string
	Files   []string
	Summary string
	Slug    string
}

func ParseEntry(line string) (Entry, bool) {
	rest, ok := strings.CutPrefix(line, "- ")
	if !ok {
		return Entry{}, false
	}
	f := strings.Split(rest, "|")
	if len(f) != 3 && len(f) != 4 {
		return Entry{}, false
	}
	e := Entry{Time: strings.TrimSpace(f[0]), Summary: strings.TrimSpace(f[2])}
	for _, p := range strings.Split(f[1], ",") {
		if p = strings.TrimSpace(p); p != "" {
			e.Files = append(e.Files, p)
		}
	}
	if len(f) == 4 {
		e.Slug = strings.TrimSpace(f[3])
	}
	if e.Time == "" || len(e.Files) == 0 || e.Summary == "" {
		return Entry{}, false
	}
	return e, true
}

func (e Entry) String() string {
	s := "- " + e.Time + " | " + strings.Join(e.Files, ", ") + " | " + e.Summary
	if e.Slug != "" {
		s += " | " + e.Slug
	}
	return s
}

// cleanField refuses what would break the one-line, |-separated format.
func cleanField(name, v, forbid string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", fmt.Errorf("empty %s", name)
	}
	if strings.ContainsAny(v, forbid) || strings.IndexFunc(v, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("%s %q may not contain %q or control characters", name, v, forbid)
	}
	return v, nil
}

// withLedger runs fn on the ledger directory under an exclusive lock that
// every add and close takes, so a close's rewrite of open.md cannot drop a
// line another session appended meanwhile.
func withLedger(repo string, fn func(dir string) error) error {
	dir, err := LedgerDir(repo)
	if err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	return fn(dir)
}

func appendFile(path, text string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.WriteString(text)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// LedgerAdd appends one entry to open.md, stamped with now. Paths are
// repo-relative because close matches them against the staged set; a slug
// must name an existing card, so a typo is an error rather than a tag that
// never closes anything.
func LedgerAdd(repo string, files []string, summary, slug string, now time.Time) (Entry, error) {
	e := Entry{Time: now.Format("2006-01-02 15:04")}
	for _, p := range files {
		p, err := cleanField("path", p, "|,")
		if err != nil {
			return Entry{}, err
		}
		if filepath.IsAbs(p) {
			return Entry{}, fmt.Errorf("path %q must be repo-relative", p)
		}
		e.Files = append(e.Files, p)
	}
	if len(e.Files) == 0 {
		return Entry{}, errors.New("no paths")
	}
	var err error
	if e.Summary, err = cleanField("summary", summary, "|"); err != nil {
		return Entry{}, err
	}
	if err := checkRef(repo, "ledger", slug); err != nil {
		return Entry{}, err
	}
	e.Slug = slug
	err = withLedger(repo, func(dir string) error {
		return appendFile(filepath.Join(dir, "open.md"), e.String()+"\n")
	})
	return e, err
}

func openLines(dir string) ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "open.md"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out, nil
}

// LedgerList returns open.md's non-blank lines, oldest first. Its order is
// the numbering LedgerClose takes.
func LedgerList(repo string) ([]string, error) {
	return openLines(filepath.Join(repo, ".coop", "ledger"))
}

// LedgerClose moves the numbered entries (1-based, as LedgerList orders
// them) to closed.md, each followed by "  ↳ <subject>", then rewrites open.md
// without them. It returns the closed lines and the slugs they carried that
// no remaining entry carries — the cards this close finished. Every number
// is checked before anything is written.
func LedgerClose(repo, subject string, nums []int) (closed, finished []string, err error) {
	if subject, err = cleanField("subject", subject, ""); err != nil {
		return nil, nil, err
	}
	if len(nums) == 0 {
		return nil, nil, errors.New("no entries to close")
	}
	err = withLedger(repo, func(dir string) error {
		lines, err := openLines(dir)
		if err != nil {
			return err
		}
		pick := map[int]bool{}
		for _, n := range nums {
			if n < 1 || n > len(lines) {
				return fmt.Errorf("no open entry %d (ledger has %d)", n, len(lines))
			}
			pick[n-1] = true
		}
		var keep []string
		var archive strings.Builder
		for i, l := range lines {
			if !pick[i] {
				keep = append(keep, l)
				continue
			}
			closed = append(closed, l)
			fmt.Fprintf(&archive, "%s\n  ↳ %s\n", l, subject)
		}
		remaining := map[string]bool{}
		for _, l := range keep {
			if e, ok := ParseEntry(l); ok && e.Slug != "" {
				remaining[e.Slug] = true
			}
		}
		seen := map[string]bool{}
		for _, l := range closed {
			if e, ok := ParseEntry(l); ok && e.Slug != "" && !remaining[e.Slug] && !seen[e.Slug] {
				seen[e.Slug] = true
				finished = append(finished, e.Slug)
			}
		}

		// closed.md first: a crash between the two writes leaves an entry
		// in both files, never in neither.
		if err := appendFile(filepath.Join(dir, "closed.md"), archive.String()); err != nil {
			return err
		}
		body := ""
		if len(keep) > 0 {
			body = strings.Join(keep, "\n") + "\n"
		}
		tmp := filepath.Join(dir, ".open.md.tmp")
		if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
			return err
		}
		return os.Rename(tmp, filepath.Join(dir, "open.md"))
	})
	if err != nil {
		return nil, nil, err
	}
	return closed, finished, nil
}
