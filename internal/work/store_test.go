package work

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var storeNow = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAdd(t *testing.T) {
	repo := t.TempDir()
	c, err := Add(repo, "Footer goes stale-old", AddOptions{}, storeNow)
	if err != nil {
		t.Fatal(err)
	}
	first := "2026-12-01-footer-goes-stale-old"
	if c.Slug != first || c.Stage != StageInbox {
		t.Fatalf("got %+v", c)
	}
	if got := readFile(t, filepath.Join(c.Dir, "task.md")); got != "Footer goes stale-old\n" {
		t.Fatalf("task.md = %q", got)
	}
	for _, want := range []string{first + "-2", first + "-3"} {
		c, err := Add(repo, "Footer goes stale-old", AddOptions{}, storeNow)
		if err != nil || c.Slug != want {
			t.Fatalf("want %s, got %+v, %v", want, c, err)
		}
	}

	c, err = Add(repo, "x", AddOptions{From: first, After: first}, storeNow)
	if err != nil {
		t.Fatal(err)
	}
	want := "from: " + first + "\nafter: " + first + "\n\nx\n"
	if got := readFile(t, filepath.Join(c.Dir, "task.md")); got != want {
		t.Fatalf("task.md = %q", got)
	}
	if !c.Waiting {
		t.Fatal("card after an unfinished card must be waiting")
	}

	c, err = Add(repo, "long text here", AddOptions{Slug: "gh shim"}, storeNow)
	if err != nil || c.Slug != "2026-12-01-gh-shim" {
		t.Fatalf("got %+v, %v", c, err)
	}

	c, err = Add(repo, "line one\n\nline three", AddOptions{}, storeNow)
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(c.Dir, "task.md")); got != "line one\n\nline three\n" {
		t.Fatalf("task.md = %q", got)
	}
}

func TestAddHeaderLikeText(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "2026-12-01-alpha")
	for _, text := range []string{"after: 2026-12-01-alpha", "from: 2026-12-01-alpha\nmore"} {
		c, err := Add(repo, text, AddOptions{}, storeNow)
		if err != nil {
			t.Fatal(err)
		}
		first := strings.SplitN(text, "\n", 2)[0]
		if c.After != "" || c.From != "" || c.Title != first {
			t.Errorf("Add(%q): after=%q from=%q title=%q", text, c.After, c.From, c.Title)
		}
	}
}

func TestAddRejectsBadSlug(t *testing.T) {
	for name, tc := range map[string]struct {
		text string
		opts AddOptions
	}{
		"empty text":     {"", AddOptions{}},
		"blank text":     {"  \n", AddOptions{}},
		"from traversal": {"x", AddOptions{From: "../x"}},
		"after slash":    {"x", AddOptions{After: "a/b"}},
		"from missing":   {"x", AddOptions{From: "nope"}},
		"after missing":  {"x", AddOptions{After: "nope"}},
		"from dot":       {"x", AddOptions{From: "."}},
	} {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			if _, err := Add(repo, tc.text, tc.opts, storeNow); err == nil {
				t.Fatal("expected error")
			}
			if _, err := os.Stat(filepath.Join(repo, ".coop")); !os.IsNotExist(err) {
				t.Fatalf(".coop exists after a rejected Add: %v", err)
			}
		})
	}
}

// An explicit --slug that could not be one path component is refused rather
// than cleaned into something the caller did not ask for.
func TestAddRejectsBadExplicitSlug(t *testing.T) {
	for _, slug := range []string{"  ", "../x", "a/b", `a\b`, "a..b", "..", ".hidden", " .x"} {
		t.Run(slug, func(t *testing.T) {
			repo := t.TempDir()
			if c, err := Add(repo, "x", AddOptions{Slug: slug}, storeNow); err == nil {
				t.Fatalf("accepted, made %s", c.Slug)
			}
			if _, err := os.Stat(filepath.Join(repo, ".coop")); !os.IsNotExist(err) {
				t.Fatalf(".coop exists after a rejected Add: %v", err)
			}
		})
	}
}

// A slug that is already dated is the card's slug as given, collision
// suffix included; anything else is a topic, dated today.
func TestAddExplicitSlug(t *testing.T) {
	repo := t.TempDir()
	for _, tc := range []struct{ slug, want string }{
		{"2026-12-01-foo", "2026-12-01-foo"},
		{" 2026-12-01-foo ", "2026-12-01-foo-2"},
		{"2025-03-09-sprocket-v2", "2025-03-09-sprocket-v2"},
		{"gh shim", "2026-12-01-gh-shim"},
		{"2026-12-01-foo bar", "2026-12-01-2026-12-01-foo-bar"}, // dated but not a valid slug: a topic
		{"2026-12-01", "2026-12-01-2026-12-01"},                 // no topic after the date
	} {
		c, err := Add(repo, "x", AddOptions{Slug: tc.slug}, storeNow)
		if err != nil || c.Slug != tc.want {
			t.Errorf("--slug %q: got %q, %v; want %q", tc.slug, c.Slug, err, tc.want)
		}
	}
}

func TestDone(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha")
	mkCard(t, repo, "beta")
	mkCard(t, repo, "alpha2")

	if err := Done(repo, []string{"alpha", "beta"}, "added work store", storeNow); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"alpha", "beta"} {
		if got := readFile(t, filepath.Join(Root(repo), s, "done.md")); got != "2026-12-01\nadded work store\n" {
			t.Fatalf("%s done.md = %q", s, got)
		}
		if c, _ := Get(repo, s); c.Stage != StageDone {
			t.Fatalf("%s stage %s", s, c.Stage)
		}
	}

	if err := Done(repo, []string{"alpha2", "missing"}, "r", storeNow); err == nil {
		t.Fatal("expected error for a missing card")
	}
	if _, err := os.Stat(filepath.Join(Root(repo), "alpha2", "done.md")); !os.IsNotExist(err) {
		t.Fatalf("alpha2 was written despite the batch failing: %v", err)
	}

	later := storeNow.AddDate(0, 0, 3)
	if err := Done(repo, []string{"alpha"}, "again", later); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(Root(repo), "alpha", "done.md")); got != "2026-12-01\nadded work store\n" {
		t.Fatalf("done.md rewritten: %q", got)
	}
}

func TestRemove(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha", "task.md", "spec.md")
	mkCard(t, repo, "beta")
	writeFile(t, filepath.Join(Root(repo), "beta", "task.md"), "after: alpha\n\nBeta\n")
	mkCard(t, repo, "gamma", "done.md")
	writeFile(t, filepath.Join(Root(repo), "gamma", "task.md"), "after: alpha\n\nGamma\n")

	woke, err := Remove(repo, "alpha", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(Root(repo), "alpha")); !os.IsNotExist(err) {
		t.Fatalf("alpha still on disk: %v", err)
	}
	// gamma is done, so removing alpha changes nothing for it.
	if !reflect.DeepEqual(woke, []string{"beta"}) {
		t.Fatalf("woke = %v", woke)
	}
	if c, _ := Get(repo, "beta"); c.Waiting {
		t.Fatal("beta still waiting on a removed card")
	}
	if _, err := Remove(repo, "alpha", false); err == nil {
		t.Fatal("expected error for a missing card")
	}
	if _, err := Remove(repo, "../beta", true); err == nil {
		t.Fatal("expected error for an invalid slug")
	}
}

func TestRemoveRefusesLiveRun(t *testing.T) {
	repo := t.TempDir()
	// done.md beside a live run.md: the stage reads done, the run still holds.
	mkCard(t, repo, "alpha", "task.md", "done.md", "run/run.md")
	for _, force := range []bool{false, true} {
		if _, err := Remove(repo, "alpha", force); !errors.Is(err, ErrRunning) {
			t.Fatalf("force=%v: err = %v", force, err)
		}
	}
	if _, err := os.Stat(filepath.Join(Root(repo), "alpha", "task.md")); err != nil {
		t.Fatalf("card touched: %v", err)
	}
}

func TestRemoveLedgerHeld(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha", "task.md")
	for range 2 {
		if _, err := LedgerAdd(repo, []string{"a.go"}, "did a", "alpha", storeNow); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := LedgerAdd(repo, []string{"b.go"}, "did b", "", storeNow); err != nil {
		t.Fatal(err)
	}

	_, err := Remove(repo, "alpha", false)
	var held *HeldError
	if !errors.As(err, &held) || held.Entries != 2 {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(Root(repo), "alpha")); err != nil {
		t.Fatalf("card removed without force: %v", err)
	}

	if _, err := Remove(repo, "alpha", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(Root(repo), "alpha")); !os.IsNotExist(err) {
		t.Fatalf("alpha still on disk: %v", err)
	}
	// The entries stay: they record work that happened, and close handles
	// a slug with no card.
	if lines, _ := LedgerList(repo); len(lines) != 3 {
		t.Fatalf("ledger = %v", lines)
	}
}

func TestRunDirAndLedgerDir(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha")

	dir, err := RunDir(repo, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(Root(repo), "alpha", "run") {
		t.Fatalf("RunDir = %s", dir)
	}
	if got := readFile(t, filepath.Join(dir, ".gitignore")); got != "*\n" {
		t.Fatalf("run .gitignore = %q", got)
	}

	if _, err := RunDir(repo, "missing"); err == nil {
		t.Fatal("expected error")
	}
	if _, err := os.Stat(filepath.Join(Root(repo), "missing")); !os.IsNotExist(err) {
		t.Fatalf("missing card dir created: %v", err)
	}

	led, err := LedgerDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	if led != filepath.Join(repo, ".coop", "ledger") {
		t.Fatalf("LedgerDir = %s", led)
	}
	if got := readFile(t, filepath.Join(led, ".gitignore")); got != "*\n" {
		t.Fatalf("ledger .gitignore = %q", got)
	}

	writeFile(t, filepath.Join(led, ".gitignore"), "*\n!keep\n")
	if _, err := LedgerDir(repo); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(led, ".gitignore")); got != "*\n!keep\n" {
		t.Fatalf("edited .gitignore overwritten: %q", got)
	}
}

func TestEnsureDockerignore(t *testing.T) {
	path := func(repo string) string { return filepath.Join(repo, ".coop", ".dockerignore") }

	t.Run("no file", func(t *testing.T) {
		repo := t.TempDir()
		if _, err := Add(repo, "x", AddOptions{}, storeNow); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, path(repo)); got != "work/\nledger/\ncommander/\n" {
			t.Fatalf("got %q", got)
		}
	})
	for name, tc := range map[string]struct{ in, want string }{
		"no trailing newline": {"secrets", "secrets\nwork/\nledger/\ncommander/\n"},
		"partial":             {"work/\n", "work/\nledger/\ncommander/\n"},
	} {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			writeFile(t, path(repo), tc.in)
			if _, err := LedgerDir(repo); err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, path(repo)); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			mkCard(t, repo, "alpha")
			if _, err := RunDir(repo, "alpha"); err != nil {
				t.Fatal(err)
			}
			if _, err := Add(repo, "y", AddOptions{}, storeNow); err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, path(repo)); got != tc.want {
				t.Fatalf("changed on later calls: %q", got)
			}
		})
	}
}

func TestClaims(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha")
	mkCard(t, repo, "beta")
	mkCard(t, repo, "gamma")
	alpha := filepath.Join(Root(repo), "alpha", "run", "run.md")
	writeFile(t, alpha, "Plan: p.md\nDate: x\n\n## Manifest\ninternal/a.go\n- internal/b.go\n- `cmd/c.go`\n\n## Notes\nignored.go\n")
	writeFile(t, filepath.Join(Root(repo), "beta", "run", "run.md"), "Plan: p.md\n\ninternal/z.go\n")
	writeFile(t, filepath.Join(Root(repo), "gamma", "run", "review.md"), "## Manifest\nfoo.go\n")
	mt := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	if err := os.Chtimes(alpha, mt, mt); err != nil {
		t.Fatal(err)
	}

	got, err := Claims(repo)
	if err != nil {
		t.Fatal(err)
	}
	want := []Claim{{Slug: "alpha", Date: "2026-11-20", Paths: []string{"internal/a.go", "internal/b.go", "cmd/c.go"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	// done.md beside a surviving run.md: the run's manifest is still a claim.
	writeFile(t, filepath.Join(Root(repo), "alpha", "done.md"), "")
	got, err = Claims(repo)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("done card: got %+v, want %+v", got, want)
	}
}

func TestRoundDir(t *testing.T) {
	repo := t.TempDir()

	dir, err := RoundDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(repo, ".coop", "commander") {
		t.Fatalf("RoundDir = %s", dir)
	}
	if got := readFile(t, filepath.Join(dir, ".gitignore")); got != "*\n" {
		t.Fatalf("commander .gitignore = %q", got)
	}
	if got := readFile(t, filepath.Join(repo, ".coop", ".dockerignore")); got != "work/\nledger/\ncommander/\n" {
		t.Fatalf(".dockerignore = %q", got)
	}

	writeFile(t, filepath.Join(dir, ".gitignore"), "*\n!keep\n")
	if _, err := RoundDir(repo); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, ".gitignore")); got != "*\n!keep\n" {
		t.Fatalf("edited .gitignore overwritten: %q", got)
	}
}

func TestGrants(t *testing.T) {
	want := []string{"coop work add", "coop work ls", "coop work path",
		"coop work run", "coop work claims", "coop work ledger", "coop work unpark",
		"coop work launch", "coop work sessions", "coop work watch", "coop work round",
		"coop work finished", "coop work status", "coop work approve",
		"coop work note"}
	got := Grants()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	// Each of these hides a card, so each is the human's call.
	for _, g := range got {
		for _, v := range []string{"done", "rm", "park"} {
			if g == "coop work "+v {
				t.Fatalf("%s must not be granted", g)
			}
		}
	}
}

// The verbs legitimately run with no arguments, each of which must also be
// a wildcard grant: the exact form only covers the bare call.
func TestBareGrants(t *testing.T) {
	want := []string{"coop work ls", "coop work claims", "coop work ledger",
		"coop work sessions", "coop work watch", "coop work round",
		"coop work finished", "coop work status"}
	got := BareGrants()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	wild := map[string]bool{}
	for _, g := range Grants() {
		wild[g] = true
	}
	for _, g := range got {
		if !wild[g] {
			t.Errorf("%s is bare-granted but not wildcard-granted", g)
		}
		if strings.HasPrefix(g, "coop work done") {
			t.Fatalf("done must not be granted: %s", g)
		}
	}
}

func TestPark(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha", "task.md", "spec.md", "plan.md")

	if err := Park(repo, "alpha", "after the release", storeNow); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(Root(repo), "alpha", "parked.md")); got != "2026-12-01\nafter the release\n" {
		t.Fatalf("parked.md = %q", got)
	}
	c, err := Get(repo, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	// Parking keeps the stage: it sits beside it, not in place of it.
	if !c.Parked || c.ParkedOn != "2026-12-01" || c.Stage != StagePlanned {
		t.Fatalf("got parked=%v on=%q stage=%s", c.Parked, c.ParkedOn, c.Stage)
	}

	// A second park keeps the first date, so the age stays honest.
	if err := Park(repo, "alpha", "again", storeNow.AddDate(0, 0, 3)); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(Root(repo), "alpha", "parked.md")); got != "2026-12-01\nafter the release\n" {
		t.Fatalf("parked.md rewritten: %q", got)
	}

	if err := Park(repo, "missing", "", storeNow); err == nil {
		t.Fatal("expected error for a missing card")
	}
}

func TestParkRefusesLiveWork(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "impl", "task.md", "run/run.md")
	mkCard(t, repo, "rev", "task.md", "run/review.md")
	mkCard(t, repo, "fin", "task.md", "done.md")
	for _, s := range []string{"impl", "rev", "fin"} {
		if err := Park(repo, s, "", storeNow); err == nil {
			t.Errorf("%s: parked", s)
		}
		if _, err := os.Stat(filepath.Join(Root(repo), s, "parked.md")); !os.IsNotExist(err) {
			t.Errorf("%s: parked.md written: %v", s, err)
		}
	}
}

func TestUnpark(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha", "task.md")
	writeFile(t, filepath.Join(Root(repo), "alpha", "parked.md"), "2026-11-01\n\n")

	if err := Unpark(repo, "alpha"); err != nil {
		t.Fatal(err)
	}
	if c, _ := Get(repo, "alpha"); c.Parked || c.ParkedOn != "" {
		t.Fatalf("still parked: %+v", c)
	}
	// Unparking a card that is not parked is a no-op, like done on a done card.
	if err := Unpark(repo, "alpha"); err != nil {
		t.Fatal(err)
	}
	if err := Unpark(repo, "missing"); err == nil {
		t.Fatal("expected error for a missing card")
	}
}

// A parked.md whose first line is not a date still parks the card; it just
// has no age to show.
func TestParkedWithoutDate(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha", "task.md")
	writeFile(t, filepath.Join(Root(repo), "alpha", "parked.md"), "someday\n")
	if c, _ := Get(repo, "alpha"); !c.Parked || c.ParkedOn != "" {
		t.Fatalf("got parked=%v on=%q", c.Parked, c.ParkedOn)
	}
}

func TestRoundFile(t *testing.T) {
	repo := t.TempDir()
	if got, want := RoundFile(repo), filepath.Join(repo, ".coop", "commander", "round.md"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(repo, ".coop")); !os.IsNotExist(err) {
		t.Fatalf("RoundFile created .coop: %v", err)
	}
}

func TestNote(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha", "task.md")
	task := filepath.Join(Root(repo), "alpha", "task.md")
	writeFile(t, task, "from: beta\n\nFooter stale")

	if err := Note(repo, "alpha", "  also stale in work mode, work.go:12\n"); err != nil {
		t.Fatal(err)
	}
	if err := Note(repo, "alpha", "after: not a header down here"); err != nil {
		t.Fatal(err)
	}
	want := "from: beta\n\nFooter stale\n\nalso stale in work mode, work.go:12\n\nafter: not a header down here\n"
	if got := readFile(t, task); got != want {
		t.Fatalf("task.md = %q", got)
	}
	// The card is still the card it was: a note never becomes its title.
	if c, _ := Get(repo, "alpha"); c.Title != "Footer stale" || c.After != "" {
		t.Fatalf("got title=%q after=%q", c.Title, c.After)
	}

	if err := Note(repo, "alpha", " \n"); err == nil {
		t.Fatal("expected error for empty text")
	}
	if err := Note(repo, "missing", "x"); err == nil {
		t.Fatal("expected error for a missing card")
	}
	if got := readFile(t, task); got != want {
		t.Fatalf("task.md changed by a refused note: %q", got)
	}
}

// Past inbox the card's design lives in spec.md or plan.md, which nothing
// re-derives from task.md, so a note there would be read by nobody.
func TestNoteRefusesDesignedCards(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "spec", "task.md", "spec.md")
	mkCard(t, repo, "plan", "task.md", "plan.md")
	mkCard(t, repo, "impl", "task.md", "run/run.md")
	mkCard(t, repo, "rev", "task.md", "run/review.md")
	mkCard(t, repo, "fin", "task.md", "done.md")
	for _, s := range []string{"spec", "plan", "impl", "rev", "fin"} {
		task := filepath.Join(Root(repo), s, "task.md")
		before := readFile(t, task)
		if err := Note(repo, s, "more"); err == nil {
			t.Errorf("%s: noted", s)
		}
		if got := readFile(t, task); got != before {
			t.Errorf("%s: task.md = %q", s, got)
		}
	}
}
