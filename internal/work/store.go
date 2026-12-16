package work

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type AddOptions struct{ Slug, From, After string }

// dockerignoreLines keep the store out of every toolbox image build context,
// since the context is the .coop directory and the store lives inside it.
var dockerignoreLines = []string{"work/", "ledger/", "commander/"}

// ensureStore brings .coop/.dockerignore up to date, line-wise so an operator's
// own entries survive and a second call changes nothing.
func ensureStore(repo string) error {
	coop := filepath.Join(repo, ".coop")
	if err := os.MkdirAll(coop, 0o755); err != nil {
		return err
	}
	path := filepath.Join(coop, ".dockerignore")
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	have := map[string]bool{}
	for _, l := range strings.Split(string(old), "\n") {
		have[strings.TrimSpace(l)] = true
	}
	out := string(old)
	for _, l := range dockerignoreLines {
		if have[l] {
			continue
		}
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		out += l + "\n"
	}
	if out == string(old) {
		return nil
	}
	return os.WriteFile(path, []byte(out), 0o644)
}

// ensureSelfIgnore drops a `*` .gitignore so a machine-local directory never
// reaches a commit; an existing file is the operator's and is left alone.
func ensureSelfIgnore(dir string) error {
	f, err := os.OpenFile(filepath.Join(dir, ".gitignore"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, werr := f.WriteString("*\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// checkRef validates a from:/after: value before anything is written.
func checkRef(repo, field, slug string) error {
	if slug == "" {
		return nil
	}
	if !ValidSlug(slug) {
		return fmt.Errorf("invalid %s slug %q", field, slug)
	}
	if _, err := Get(repo, slug); err != nil {
		return fmt.Errorf("%s card %q: %w", field, slug, err)
	}
	return nil
}

// headerLike says whether text's first line would parse as a from:/after:
// header line.
func headerLike(text string) bool {
	first, _, _ := strings.Cut(text, "\n")
	first = strings.TrimSpace(first)
	return strings.HasPrefix(first, "from:") || strings.HasPrefix(first, "after:")
}

// explicitBase turns a caller's --slug into the card's base slug. A value
// that reads as a path rather than a name is refused: cleaning it would
// hand back a card the caller did not ask for, under a name they never saw.
// One already dated is taken as given, since redating it would stack a
// second date in front of the first.
func explicitBase(slug string, now time.Time) (string, error) {
	s := strings.TrimSpace(slug)
	if s == "" || strings.ContainsAny(s, `/\`) || strings.Contains(s, "..") || strings.HasPrefix(s, ".") {
		return "", fmt.Errorf("invalid --slug %q", slug)
	}
	if dated.MatchString(s) && ValidSlug(s) {
		return s, nil
	}
	return NewSlug(s, now), nil
}

// Add creates the card and its task.md. Opts.Slug, when set, is a topic the
// card is named from (see explicitBase). Unset, the topic is text.
func Add(repo, text string, opts AddOptions, now time.Time) (Card, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Card{}, errors.New("empty task text")
	}
	if err := checkRef(repo, "from", opts.From); err != nil {
		return Card{}, err
	}
	if err := checkRef(repo, "after", opts.After); err != nil {
		return Card{}, err
	}
	base := NewSlug(text, now)
	if opts.Slug != "" {
		var err error
		if base, err = explicitBase(opts.Slug, now); err != nil {
			return Card{}, err
		}
	}
	if !ValidSlug(base) {
		return Card{}, fmt.Errorf("invalid slug %q", base)
	}

	body := text + "\n"
	if opts.From != "" || opts.After != "" {
		var h string
		if opts.From != "" {
			h += "from: " + opts.From + "\n"
		}
		if opts.After != "" {
			h += "after: " + opts.After + "\n"
		}
		body = h + "\n" + body
	} else if headerLike(text) {
		// An empty header block, so the text cannot be read back as one.
		body = "\n" + body
	}

	if err := ensureStore(repo); err != nil {
		return Card{}, err
	}
	root := Root(repo)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return Card{}, err
	}
	// Mkdir is the atomic claim on a name, so two captures in one second
	// cannot both win it.
	slug := base
	for n := 2; ; n++ {
		err := os.Mkdir(filepath.Join(root, slug), 0o755)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return Card{}, err
		}
		slug = fmt.Sprintf("%s-%d", base, n)
		if !ValidSlug(slug) {
			return Card{}, fmt.Errorf("invalid slug %q", slug)
		}
	}
	if err := os.WriteFile(filepath.Join(root, slug, "task.md"), []byte(body), 0o644); err != nil {
		return Card{}, err
	}
	return Get(repo, slug)
}

// Done writes done.md ("<YYYY-MM-DD>\n<reason>\n") for every slug. All are
// validated first so a typo cannot leave a batch half-closed.
func Done(repo string, slugs []string, reason string, now time.Time) error {
	cards := make([]Card, 0, len(slugs))
	for _, s := range slugs {
		c, err := Get(repo, s)
		if err != nil {
			return err
		}
		cards = append(cards, c)
	}
	body := now.Format("2006-01-02") + "\n" + reason + "\n"
	for _, c := range cards {
		if c.Stage == StageDone {
			continue
		}
		if err := os.WriteFile(filepath.Join(c.Dir, "done.md"), []byte(body), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Park writes parked.md (date, then reason) so the card leaves the counts
// and the session note without leaving the board. A card already parked
// keeps its first date. Implementing, review and done cards are refused:
// a run holds its files, a reviewed card is waiting on a commit, and a done
// card has nothing left to defer.
func Park(repo, slug, reason string, now time.Time) error {
	c, err := Get(repo, slug)
	if err != nil {
		return err
	}
	switch c.Stage {
	case StageImplementing, StageReview, StageDone:
		return fmt.Errorf("%s is %s; only cards not yet started can be parked", slug, c.Stage)
	}
	if c.Parked {
		return nil
	}
	body := now.Format("2006-01-02") + "\n" + reason + "\n"
	return os.WriteFile(filepath.Join(c.Dir, "parked.md"), []byte(body), 0o644)
}

// Unpark deletes parked.md; a card that is not parked is left as it is.
func Unpark(repo, slug string) error {
	c, err := Get(repo, slug)
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(c.Dir, "parked.md")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Note appends text to an inbox card's task.md as a paragraph of its own,
// so a finding that belongs with a card nobody has designed yet joins it
// rather than becoming a sibling. Any later stage is refused: from spec.md
// on the design lives in files nothing re-derives from task.md, so a note
// there would be read by nobody.
func Note(repo, slug, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("empty note text")
	}
	c, err := Get(repo, slug)
	if err != nil {
		return err
	}
	if c.Stage != StageInbox {
		return fmt.Errorf("%s is %s; only an inbox card takes a note, so file this as a card of its own", slug, c.Stage)
	}
	path := filepath.Join(c.Dir, "task.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	sep := "\n"
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		sep = "\n\n"
	}
	return appendFile(path, sep+text+"\n")
}

// RunDir is the card's machine-local run directory, created self-ignoring.
func RunDir(repo, slug string) (string, error) {
	c, err := Get(repo, slug)
	if err != nil {
		return "", err
	}
	if err := ensureStore(repo); err != nil {
		return "", err
	}
	dir := filepath.Join(c.Dir, "run")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, ensureSelfIgnore(dir)
}

// LedgerDir is the repo's machine-local ledger directory, created self-ignoring.
func LedgerDir(repo string) (string, error) {
	if err := ensureStore(repo); err != nil {
		return "", err
	}
	dir := filepath.Join(repo, ".coop", "ledger")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, ensureSelfIgnore(dir)
}

// RoundDir is the repo's machine-local commander directory, created
// self-ignoring like LedgerDir.
func RoundDir(repo string) (string, error) {
	if err := ensureStore(repo); err != nil {
		return "", err
	}
	dir := roundDirPath(repo)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, ensureSelfIgnore(dir)
}

func roundDirPath(repo string) string {
	return filepath.Join(repo, ".coop", "commander")
}

// RoundFile is where the commander's approved round lives. Pure: readers
// must not create the directory.
func RoundFile(repo string) string {
	return filepath.Join(roundDirPath(repo), "round.md")
}

type Claim struct {
	Slug  string   `json:"slug"`
	Date  string   `json:"date"` // run.md mtime, YYYY-MM-DD
	Paths []string `json:"paths"`
}

// manifest returns the paths under run.md's "## Manifest" heading; no heading
// means nothing is claimed.
func manifest(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var paths []string
	in := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !in {
			in = line == "## Manifest"
			continue
		}
		if strings.HasPrefix(line, "#") {
			break
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "- "))
		line = strings.TrimSpace(strings.Trim(line, "`"))
		if line != "" {
			paths = append(paths, line)
		}
	}
	return paths, sc.Err()
}

// Claims lists the files in-flight runs have declared, so a second run can see
// what the first intends to touch. A surviving run.md is the claim whatever
// the card's stage: done.md beside it does not mean the run let go.
func Claims(repo string) ([]Claim, error) {
	cards, err := List(repo)
	if err != nil {
		return nil, err
	}
	var out []Claim
	for _, c := range cards {
		p := filepath.Join(c.Dir, "run", "run.md")
		paths, err := manifest(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(paths) == 0 {
			continue
		}
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		out = append(out, Claim{Slug: c.Slug, Date: info.ModTime().Format("2006-01-02"), Paths: paths})
	}
	return out, nil
}

// Grants are the rule bodies hub.BashRule renders into the injected settings.
// `done`, `rm` and `park` are deliberately absent: each hides a card, which
// is the human's call. `unpark` only brings one back. `status` is a read.
// `approve` records a yes the session already acts on unprompted: it marks
// itself finished on that same yes, and that mark releases the plan too.
// `note` only adds a paragraph to a card `add` could have created.
func Grants() []string {
	return []string{
		"coop work add", "coop work ls", "coop work path",
		"coop work run", "coop work claims", "coop work ledger",
		"coop work unpark", "coop work launch", "coop work sessions",
		"coop work watch", "coop work round", "coop work finished",
		"coop work status", "coop work approve", "coop work note",
	}
}

// BareGrants are the Grants verbs legitimately run with no arguments, which
// hub.BashExactRule renders as exact-match rules beside the wildcard ones.
func BareGrants() []string {
	return []string{"coop work ls", "coop work claims", "coop work ledger",
		"coop work sessions", "coop work watch", "coop work round",
		"coop work finished", "coop work status"}
}

// ErrRunning refuses removing a card whose run/run.md survives: the run
// may still hold its manifest's files, and deleting the card would release
// them under it. Deleting run.md is how a run is abandoned.
var ErrRunning = errors.New("a run is in progress (delete its run/run.md to abandon it)")

// HeldError refuses removing a card open ledger entries still carry, since
// those entries are how its finished work reaches the next commit.
type HeldError struct {
	Slug    string
	Entries int
}

func (e *HeldError) Error() string {
	return fmt.Sprintf("%s is carried by %d open ledger entries (--force removes it anyway)", e.Slug, e.Entries)
}

// Remove deletes a card's directory and returns the cards that were
// waiting on it, which now are not. A live run refuses it whatever force
// says; open ledger entries tagged with it refuse it unless force, and are
// left in place either way. The ledger lock is held throughout, so an entry
// cannot be tagged with the card between the check and the delete.
func Remove(repo, slug string, force bool) ([]string, error) {
	c, err := Get(repo, slug)
	if err != nil {
		return nil, err
	}
	if exists(filepath.Join(c.Dir, "run", "run.md")) {
		return nil, fmt.Errorf("%s: %w", slug, ErrRunning)
	}
	var woke []string
	err = withLedger(repo, func(dir string) error {
		if !force {
			lines, err := openLines(dir)
			if err != nil {
				return err
			}
			n := 0
			for _, l := range lines {
				if e, ok := ParseEntry(l); ok && e.Slug == slug {
					n++
				}
			}
			if n > 0 {
				return &HeldError{Slug: slug, Entries: n}
			}
		}
		cards, err := List(repo)
		if err != nil {
			return err
		}
		for _, o := range cards {
			if o.Waiting && o.After == slug {
				woke = append(woke, o.Slug)
			}
		}
		return os.RemoveAll(c.Dir)
	})
	if err != nil {
		return nil, err
	}
	return woke, nil
}
