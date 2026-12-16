package work

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func boardRepo(t *testing.T, name string) string {
	t.Helper()
	r := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(filepath.Join(r, ".git", "HEAD"), 0o755); err != nil {
		t.Fatal(err)
	}
	return r
}

func boardCard(t *testing.T, repo, slug string, files ...string) {
	t.Helper()
	mkCard(t, repo, slug, append([]string{"task.md"}, files...)...)
}

func slugsOf(cards []Card) []string {
	var s []string
	for _, c := range cards {
		s = append(s, c.Slug)
	}
	return s
}

func TestBoardsOrdersCardsByStage(t *testing.T) {
	r := boardRepo(t, "sprocket-v2")
	boardCard(t, r, "a-inbox")
	boardCard(t, r, "b-specced", "spec.md")
	boardCard(t, r, "c-planned", "spec.md", "plan.md")
	boardCard(t, r, "d-impl", "run/run.md")
	boardCard(t, r, "e-review", "run/review.md")
	boardCard(t, r, "f-done", "done.md")
	got := slugsOf(Boards([]string{r})[0].Cards)
	want := []string{"e-review", "d-impl", "c-planned", "b-specced", "a-inbox"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestBoardsCountsSkipWaiting(t *testing.T) {
	r := boardRepo(t, "sprocket-v2")
	boardCard(t, r, "a")
	boardCard(t, r, "b", "plan.md")
	writeTask(t, r, "b", "after: a\nplanned\n")
	boardCard(t, r, "c", "spec.md")
	b := Boards([]string{r})[0]
	if len(b.Cards) != 3 {
		t.Fatalf("cards %v", slugsOf(b.Cards))
	}
	if want := (Counts{Planned: 1, Inbox: 1}); b.Counts != want {
		t.Fatalf("counts %+v want %+v", b.Counts, want)
	}
}

func TestBoardsSortsRepos(t *testing.T) {
	base := t.TempDir()
	mk := func(name string, inbox int) string {
		r := filepath.Join(base, name)
		os.MkdirAll(filepath.Join(r, ".git", "HEAD"), 0o755)
		for i := 0; i < inbox; i++ {
			boardCard(t, r, "card"+string(rune('a'+i)))
		}
		return r
	}
	zeta := mk("zeta", 0)
	boardCard(t, zeta, "r", "run/review.md")
	alpha := mk("alpha", 3)
	beta := mk("beta", 1)
	boardCard(t, beta, "w")
	writeTask(t, beta, "w", "after: carda\nwaits\n")
	mid := mk("mid", 2)
	empty := mk("empty", 0)
	var got []string
	for _, b := range Boards([]string{empty, mid, beta, alpha, zeta}) {
		got = append(got, filepath.Base(b.Repo))
	}
	want := []string{"zeta", "alpha", "beta", "mid", "empty"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestBoardsUnreadableRepoIsEmpty(t *testing.T) {
	good := boardRepo(t, "good")
	boardCard(t, good, "x")
	bad := boardRepo(t, "bad")
	writeFile(t, filepath.Join(bad, ".coop", "work"), "not a dir")
	missing := filepath.Join(t.TempDir(), "missing")
	boards := Boards([]string{bad, missing, good})
	if len(boards) != 3 {
		t.Fatalf("boards %d", len(boards))
	}
	for _, b := range boards {
		switch b.Repo {
		case good:
			if len(b.Cards) != 1 {
				t.Fatalf("good: %v", b.Cards)
			}
		case bad, missing:
			if len(b.Cards) != 0 {
				t.Fatalf("%s has cards", b.Repo)
			}
		default:
			t.Fatalf("unexpected repo %s", b.Repo)
		}
	}
}

func TestBoardsDedupes(t *testing.T) {
	r := boardRepo(t, "sprocket-v2")
	if n := len(Boards([]string{r, r + "/", r})); n != 1 {
		t.Fatalf("boards %d", n)
	}
}

func TestCardDetail(t *testing.T) {
	r := boardRepo(t, "sprocket-v2")
	boardCard(t, r, "impl", "run/run.md")
	writeFile(t, filepath.Join(r, ".coop/work/impl/run/progress.md"),
		"- [x] 1. a\n- [X] 2. b\n- [ ] 3. c\n- [~] 4. d\n")
	boardCard(t, r, "impl-none", "run/run.md")
	boardCard(t, r, "three", "plan.md")
	writeFile(t, filepath.Join(r, ".coop/work/three/plan.md"), "### Task 1: a\n### Task 2: b\n### Task 3: c\n")
	boardCard(t, r, "one", "plan.md")
	writeFile(t, filepath.Join(r, ".coop/work/one/plan.md"), "### Task 1: a\n")
	boardCard(t, r, "inbox")
	for slug, want := range map[string]string{
		"impl": "2/4", "impl-none": "", "three": "3 tasks", "one": "1 task", "inbox": "",
	} {
		c, err := Get(r, slug)
		if err != nil {
			t.Fatal(err)
		}
		if c.Detail != want {
			t.Errorf("%s: detail %q want %q", slug, c.Detail, want)
		}
	}
}

func TestCardPreview(t *testing.T) {
	r := boardRepo(t, "sprocket-v2")
	boardCard(t, r, "rev", "run/review.md", "plan.md")
	boardCard(t, r, "rev-ledger", "plan.md")
	writeFile(t, filepath.Join(r, ".coop/ledger/open.md"), "a|b|c|rev-ledger\n")
	boardCard(t, r, "plan", "spec.md", "plan.md")
	boardCard(t, r, "spec", "spec.md")
	boardCard(t, r, "inbox")
	dir := filepath.Join(r, ".coop", "work")
	for slug, want := range map[string]string{
		"rev":        filepath.Join(dir, "rev", "run", "review.md"),
		"rev-ledger": filepath.Join(dir, "rev-ledger", "plan.md"),
		"plan":       filepath.Join(dir, "plan", "plan.md"),
		"spec":       filepath.Join(dir, "spec", "spec.md"),
		"inbox":      filepath.Join(dir, "inbox", "task.md"),
	} {
		c, err := Get(r, slug)
		if err != nil {
			t.Fatal(err)
		}
		if c.Preview != want {
			t.Errorf("%s: preview %q want %q", slug, c.Preview, want)
		}
	}
}

func TestShortSlug(t *testing.T) {
	for in, want := range map[string]string{
		"2026-12-01-work-board": "work-board",
		"hand-made":             "hand-made",
	} {
		if got := ShortSlug(in); got != want {
			t.Errorf("ShortSlug(%q) = %q want %q", in, got, want)
		}
	}
}

// A parked card stays on the board but after every unparked one, keeps its
// stage order among the parked, and is counted nowhere.
func TestBoardsParkedLastAndUncounted(t *testing.T) {
	r := boardRepo(t, "sprocket-v2")
	boardCard(t, r, "a-inbox")
	boardCard(t, r, "b-parked-plan", "spec.md", "plan.md", "parked.md")
	boardCard(t, r, "c-parked-inbox", "parked.md")
	boardCard(t, r, "d-specced", "spec.md")
	b := Boards([]string{r})[0]
	want := []string{"d-specced", "a-inbox", "b-parked-plan", "c-parked-inbox"}
	if got := slugsOf(b.Cards); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if want := (Counts{Planned: 1, Inbox: 1}); b.Counts != want {
		t.Fatalf("counts %+v want %+v", b.Counts, want)
	}
}

func TestBoardsOrderByPriorityWithinStage(t *testing.T) {
	r := boardRepo(t, "sprocket-v2")
	for _, s := range []string{"a-inbox", "b-inbox", "c-inbox"} {
		boardCard(t, r, s)
	}
	boardCard(t, r, "d-planned", "spec.md", "plan.md")
	boardCard(t, r, "e-parked-high", "parked.md")
	for slug, lvl := range map[string]string{"b-inbox": "high", "a-inbox": "low", "e-parked-high": "high"} {
		if err := SetPriority(r, slug, lvl); err != nil {
			t.Fatal(err)
		}
	}
	b := Boards([]string{r})[0]
	want := []string{"d-planned", "b-inbox", "c-inbox", "a-inbox", "e-parked-high"}
	if got := slugsOf(b.Cards); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if want := (Counts{Planned: 1, Inbox: 3}); b.Counts != want {
		t.Fatalf("counts %+v want %+v", b.Counts, want)
	}
}
