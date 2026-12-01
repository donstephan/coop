package work

import (
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func ledgerFile(repo, name string) string {
	return filepath.Join(repo, ".coop", "ledger", name)
}

func TestParseEntry(t *testing.T) {
	for _, c := range []struct {
		line string
		want Entry
		ok   bool
	}{
		{"- 2026-12-01 13:16 | a.go, b/c.go | Do the thing | alpha",
			Entry{Time: "2026-12-01 13:16", Files: []string{"a.go", "b/c.go"}, Summary: "Do the thing", Slug: "alpha"}, true},
		{"- 2026-12-01 13:16 | a.go | Do the thing",
			Entry{Time: "2026-12-01 13:16", Files: []string{"a.go"}, Summary: "Do the thing"}, true},
		{"", Entry{}, false},
		{"just prose", Entry{}, false},
		{"- 2026-12-01 13:16 | a.go", Entry{}, false},
	} {
		got, ok := ParseEntry(c.line)
		if ok != c.ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("ParseEntry(%q) = %+v, %v; want %+v, %v", c.line, got, ok, c.want, c.ok)
		}
	}
}

func TestEntryStringRoundTrips(t *testing.T) {
	for _, line := range []string{
		"- 2026-12-01 13:16 | a.go, b/c.go | Do the thing | alpha",
		"- 2026-12-01 13:16 | a.go | Do the thing",
	} {
		e, ok := ParseEntry(line)
		if !ok {
			t.Fatalf("ParseEntry(%q) failed", line)
		}
		if got := e.String(); got != line {
			t.Errorf("String() = %q, want %q", got, line)
		}
	}
}

func TestLedgerAdd(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha")

	e, err := LedgerAdd(repo, []string{"a.go", " b/c.go "}, "Do the thing", "alpha", storeNow)
	if err != nil {
		t.Fatal(err)
	}
	want := "- 2026-12-01 09:00 | a.go, b/c.go | Do the thing | alpha"
	if e.String() != want {
		t.Fatalf("entry = %q, want %q", e.String(), want)
	}
	if _, err := LedgerAdd(repo, []string{"d.go"}, "No card", "", storeNow); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, ledgerFile(repo, "open.md"))
	if got != want+"\n- 2026-12-01 09:00 | d.go | No card\n" {
		t.Fatalf("open.md = %q", got)
	}
	if readFile(t, ledgerFile(repo, ".gitignore")) != "*\n" {
		t.Fatal("ledger dir not self-ignoring")
	}
}

// Every rejection writes nothing: a field that could carry a separator or a
// second line would corrupt the one-line-per-entry format close relies on.
func TestLedgerAddRejects(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha")
	for _, c := range []struct {
		name    string
		files   []string
		summary string
		slug    string
	}{
		{"no files", nil, "s", ""},
		{"blank file", []string{" "}, "s", ""},
		{"absolute path", []string{"/etc/passwd"}, "s", ""},
		{"pipe in path", []string{"a|b"}, "s", ""},
		{"comma in path", []string{"a,b"}, "s", ""},
		{"empty summary", []string{"a.go"}, "  ", ""},
		{"pipe in summary", []string{"a.go"}, "a | b", ""},
		{"newline in summary", []string{"a.go"}, "a\nb", ""},
		{"control in summary", []string{"a.go"}, "a\x1bb", ""},
		{"unknown card", []string{"a.go"}, "s", "beta"},
		{"invalid slug", []string{"a.go"}, "s", "../alpha"},
	} {
		if _, err := LedgerAdd(repo, c.files, c.summary, c.slug, storeNow); err == nil {
			t.Errorf("%s: expected error", c.name)
		}
	}
	if got, _ := LedgerList(repo); len(got) != 0 {
		t.Fatalf("rejected adds wrote %q", got)
	}
}

func TestLedgerList(t *testing.T) {
	repo := t.TempDir()
	if got, err := LedgerList(repo); err != nil || len(got) != 0 {
		t.Fatalf("empty ledger = %q, %v", got, err)
	}
	writeFile(t, ledgerFile(repo, "open.md"), "- one\n\n- two\n")
	got, err := LedgerList(repo)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"- one", "- two"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("LedgerList = %q, want %q", got, want)
	}
}

func TestLedgerClose(t *testing.T) {
	repo := t.TempDir()
	open := strings.Join([]string{
		"- 2026-12-01 10:00 | a.go | One | alpha",
		"- 2026-12-01 10:01 | b.go | Two | beta",
		"- 2026-12-01 10:02 | c.go | Three",
		"- 2026-12-01 10:03 | d.go | Four | beta",
	}, "\n") + "\n"
	writeFile(t, ledgerFile(repo, "open.md"), open)
	writeFile(t, ledgerFile(repo, "closed.md"), "- old\n  ↳ earlier\n")

	closed, finished, err := LedgerClose(repo, "did things", []int{3, 1, 2, 1})
	if err != nil {
		t.Fatal(err)
	}
	wantClosed := []string{
		"- 2026-12-01 10:00 | a.go | One | alpha",
		"- 2026-12-01 10:01 | b.go | Two | beta",
		"- 2026-12-01 10:02 | c.go | Three",
	}
	if !reflect.DeepEqual(closed, wantClosed) {
		t.Errorf("closed = %q", closed)
	}
	// beta still has entry 4 open, so only alpha is finished.
	if want := []string{"alpha"}; !reflect.DeepEqual(finished, want) {
		t.Errorf("finished = %q, want %q", finished, want)
	}
	if got := readFile(t, ledgerFile(repo, "open.md")); got != "- 2026-12-01 10:03 | d.go | Four | beta\n" {
		t.Errorf("open.md = %q", got)
	}
	wantArchive := "- old\n  ↳ earlier\n" +
		"- 2026-12-01 10:00 | a.go | One | alpha\n  ↳ did things\n" +
		"- 2026-12-01 10:01 | b.go | Two | beta\n  ↳ did things\n" +
		"- 2026-12-01 10:02 | c.go | Three\n  ↳ did things\n"
	if got := readFile(t, ledgerFile(repo, "closed.md")); got != wantArchive {
		t.Errorf("closed.md = %q", got)
	}

	closed, finished, err = LedgerClose(repo, "rest", []int{1})
	if err != nil {
		t.Fatal(err)
	}
	if len(closed) != 1 || !reflect.DeepEqual(finished, []string{"beta"}) {
		t.Errorf("second close = %q, %q", closed, finished)
	}
	if got := readFile(t, ledgerFile(repo, "open.md")); got != "" {
		t.Errorf("emptied open.md = %q", got)
	}
}

// A bad number or subject refuses the whole close, so a typo cannot move
// half of what was asked for.
func TestLedgerCloseRejects(t *testing.T) {
	repo := t.TempDir()
	open := "- 2026-12-01 10:00 | a.go | One\n- 2026-12-01 10:01 | b.go | Two\n"
	writeFile(t, ledgerFile(repo, "open.md"), open)
	for _, c := range []struct {
		name    string
		subject string
		nums    []int
	}{
		{"no numbers", "s", nil},
		{"zero", "s", []int{0}},
		{"past the end", "s", []int{1, 3}},
		{"empty subject", " ", []int{1}},
		{"multiline subject", "a\nb", []int{1}},
	} {
		if _, _, err := LedgerClose(repo, c.subject, c.nums); err == nil {
			t.Errorf("%s: expected error", c.name)
		}
	}
	if got := readFile(t, ledgerFile(repo, "open.md")); got != open {
		t.Errorf("open.md changed: %q", got)
	}
}

// Adds racing a close must all survive: the close holds the same lock as
// every add, so none can land in the file the close is replacing.
func TestLedgerCloseKeepsConcurrentAdds(t *testing.T) {
	repo := t.TempDir()
	for i := 0; i < 20; i++ {
		if _, err := LedgerAdd(repo, []string{"seed.go"}, "seed", "", storeNow); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := LedgerAdd(repo, []string{"new.go"}, "racer", "", storeNow); err != nil {
				t.Error(err)
			}
		}()
	}
	for i := 0; i < 10; i++ {
		if _, _, err := LedgerClose(repo, "close", []int{1}); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
	lines, err := LedgerList(repo)
	if err != nil {
		t.Fatal(err)
	}
	racers := 0
	for _, l := range lines {
		if strings.Contains(l, "racer") {
			racers++
		}
	}
	if racers != 50 || len(lines) != 60 {
		t.Fatalf("after race: %d lines, %d racers", len(lines), racers)
	}
}

func TestLedgeredUsesParser(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, ledgerFile(repo, "open.md"),
		"- 2026-12-01 10:00 | a.go | One | alpha\n- 2026-12-01 10:01 | b.go | Two\n")
	if got := ledgered(repo); !reflect.DeepEqual(got, map[string]bool{"alpha": true}) {
		t.Fatalf("ledgered = %v", got)
	}
}
