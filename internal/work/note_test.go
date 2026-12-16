package work

import (
	"strings"
	"testing"
	"unicode"
)

const noteHead = "Follow-ups for this repo are captured with: coop work add \"<what and why>\" --title \"<short title>\" [--after <slug>]\n" +
	"Open work in this repo is listed with: coop work ls"

func TestSessionNoteNoCards(t *testing.T) {
	if got := SessionNote(boardRepo(t, "alpha")); got != noteHead {
		t.Fatalf("got %q", got)
	}
}

func TestSessionNoteListsInBoardOrder(t *testing.T) {
	r := boardRepo(t, "alpha")
	boardCard(t, r, "2026-12-01-a")
	writeTask(t, r, "2026-12-01-a", "Inbox thing\n")
	boardCard(t, r, "2026-12-01-b", "run/review.md")
	writeTask(t, r, "2026-12-01-b", "Reviewed thing\n")
	got := SessionNote(r)
	if !strings.HasPrefix(got, noteHead+"\n\nOpen work in this repo:\n") {
		t.Fatalf("got %q", got)
	}
	rev := strings.Index(got, "review       2026-12-01-b — Reviewed thing")
	inb := strings.Index(got, "inbox        2026-12-01-a — Inbox thing")
	if rev < 0 || inb < 0 || rev > inb {
		t.Fatalf("order wrong: %q", got)
	}
}

func TestSessionNoteMarksWaiting(t *testing.T) {
	r := boardRepo(t, "alpha")
	boardCard(t, r, "2026-12-01-a")
	boardCard(t, r, "2026-12-01-b", "spec.md", "plan.md")
	writeTask(t, r, "2026-12-01-b", "after: 2026-12-01-a\n\nLater\n")
	got := SessionNote(r)
	if !strings.Contains(got, "— Later [waits on 2026-12-01-a]\n") && !strings.HasSuffix(got, "— Later [waits on 2026-12-01-a]") {
		t.Fatalf("got %q", got)
	}
}

func TestSessionNoteCaps(t *testing.T) {
	r := boardRepo(t, "alpha")
	for i := 0; i < 17; i++ {
		boardCard(t, r, "2026-12-01-c"+string(rune('a'+i)))
	}
	lines := strings.Split(SessionNote(r), "\n")
	if n := len(lines) - 4; n != 16 {
		t.Fatalf("want 15 cards + more line, got %d lines after header: %q", n, lines)
	}
	if last := lines[len(lines)-1]; last != "…and 2 more" {
		t.Fatalf("last = %q", last)
	}
}

func TestSessionNoteEmptyRepo(t *testing.T) {
	if got := SessionNote(""); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestOneLine(t *testing.T) {
	got := OneLine("a\tb\x1b]2;x\x07c", 120)
	if got != "a b ]2;x c" {
		t.Fatalf("got %q", got)
	}
	for _, r := range got {
		if unicode.IsControl(r) {
			t.Fatalf("control rune %q", r)
		}
	}
	long := OneLine(strings.Repeat("x", 200), 120)
	if n := len([]rune(long)); n != 120 || !strings.HasSuffix(long, "…") {
		t.Fatalf("len %d %q", n, long)
	}
}

func TestSessionNoteLeavesOutParked(t *testing.T) {
	r := boardRepo(t, "alpha")
	boardCard(t, r, "2026-12-01-a")
	writeTask(t, r, "2026-12-01-a", "Open thing\n")
	boardCard(t, r, "2026-12-01-b", "parked.md")
	writeTask(t, r, "2026-12-01-b", "Shelved thing\n")
	boardCard(t, r, "2026-12-01-c", "parked.md")
	got := SessionNote(r)
	if strings.Contains(got, "Shelved thing") || strings.Contains(got, "2026-12-01-c") {
		t.Fatalf("parked card listed: %q", got)
	}
	if !strings.Contains(got, "— Open thing\n") {
		t.Fatalf("open card missing: %q", got)
	}
	if !strings.HasSuffix(got, "\n+2 parked (coop work ls --all)") {
		t.Fatalf("no parked tally: %q", got)
	}
}

// Only parked cards: no open list, but the tally still says they exist.
func TestSessionNoteOnlyParked(t *testing.T) {
	r := boardRepo(t, "alpha")
	boardCard(t, r, "2026-12-01-b", "parked.md")
	if got, want := SessionNote(r), noteHead+"\n\n+1 parked (coop work ls --all)"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSessionNoteShowsTitleAndPriority(t *testing.T) {
	r := boardRepo(t, "alpha")
	boardCard(t, r, "2026-12-01-a")
	writeTask(t, r, "2026-12-01-a", "Clean the images\n")
	if err := SetTitle(r, "2026-12-01-a", "Toolbox image cleanup"); err != nil {
		t.Fatal(err)
	}
	if err := SetPriority(r, "2026-12-01-a", "high"); err != nil {
		t.Fatal(err)
	}
	boardCard(t, r, "2026-12-01-b")
	writeTask(t, r, "2026-12-01-b", "Plain thing\n")
	got := SessionNote(r)
	for _, want := range []string{
		"inbox        Toolbox image cleanup (2026-12-01-a) — Clean the images [high]",
		"inbox        2026-12-01-b — Plain thing",
	} {
		if !strings.Contains(got, want+"\n") && !strings.HasSuffix(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	if !strings.HasPrefix(got, noteHead) {
		t.Fatalf("head: %q", got)
	}
}
