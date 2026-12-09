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

func mkCard(t *testing.T, repo, slug string, files ...string) {
	t.Helper()
	dir := filepath.Join(repo, ".coop", "work", slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		writeFile(t, filepath.Join(dir, f), "")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeTask(t *testing.T, repo, slug, content string) {
	t.Helper()
	writeFile(t, filepath.Join(repo, ".coop", "work", slug, "task.md"), content)
}

func TestValidSlug(t *testing.T) {
	for s, want := range map[string]bool{
		"2026-12-01-work-store": true, "a": true, "v2.1_x": true,
		"": false, ".": false, "..": false, "a/b": false, "../x": false,
		"a b": false, ".hidden": false, strings.Repeat("a", 81): false,
	} {
		if got := ValidSlug(s); got != want {
			t.Errorf("ValidSlug(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestNewSlug(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for topic, want := range map[string]string{
		"Footer goes stale-old after the last answer!": "2026-12-01-footer-goes-stale-old-after",
		"  revisit   GH shim ":                         "2026-12-01-revisit-gh-shim",
		"???":                                          "2026-12-01-task",
	} {
		if got := NewSlug(topic, now); got != want {
			t.Errorf("NewSlug(%q) = %q, want %q", topic, got, want)
		}
	}
}

func TestStage(t *testing.T) {
	cases := []struct {
		files []string
		want  Stage
	}{
		{[]string{"task.md"}, StageInbox},
		{[]string{"task.md", "spec.md"}, StageSpecced},
		{[]string{"task.md", "spec.md", "plan.md"}, StagePlanned},
		{[]string{"plan.md"}, StagePlanned}, // small change: no spec
		{[]string{"plan.md", "run/run.md", "run/progress.md"}, StageImplementing},
		{[]string{"plan.md", "run/run.md", "run/review.md"}, StageImplementing},
		{[]string{"plan.md", "run/review.md"}, StageReview},
		{[]string{"plan.md", "run/review.md", "done.md"}, StageDone},
		{[]string{"task.md", "done.md"}, StageDone},
	}
	for _, c := range cases {
		repo := t.TempDir()
		mkCard(t, repo, "alpha", c.files...)
		got, err := Get(repo, "alpha")
		if err != nil {
			t.Fatalf("%v: %v", c.files, err)
		}
		if got.Stage != c.want {
			t.Errorf("%v: stage = %q, want %q", c.files, got.Stage, c.want)
		}
	}
}

// The direct path (/coop:tdd) never makes run/, so an open ledger entry
// tagged with the card is what says it is awaiting its close.
func TestStageFromLedger(t *testing.T) {
	const slug = "2026-12-01-alpha"
	cases := []struct {
		name  string
		files []string
		open  string
		want  Stage
	}{
		{"tagged entry", []string{"task.md"}, "- 2026-12-01 09:00 | a.go | fix it | " + slug + "\n", StageReview},
		{"tagged among others", []string{"task.md"}, "- 2026-12-01 08:00 | b.go | other\n- 2026-12-01 09:00 | a.go, c.go | fix it |  " + slug + "  \n", StageReview},
		{"untagged entry", []string{"task.md"}, "- 2026-12-01 09:00 | a.go | fix it\n", StageInbox},
		{"other slug", []string{"task.md"}, "- 2026-12-01 09:00 | a.go | fix it | 2026-12-01-gamma\n", StageInbox},
		{"slug only in summary", []string{"task.md"}, "- 2026-12-01 09:00 | a.go | " + slug + "\n", StageInbox},
		{"no ledger", []string{"task.md"}, "", StageInbox},
		{"done wins", []string{"task.md", "done.md"}, "- 2026-12-01 09:00 | a.go | fix it | " + slug + "\n", StageDone},
		{"run wins", []string{"plan.md", "run/run.md"}, "- 2026-12-01 09:00 | a.go | fix it | " + slug + "\n", StageImplementing},
		{"beats plan", []string{"plan.md"}, "- 2026-12-01 09:00 | a.go | fix it | " + slug + "\n", StageReview},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := t.TempDir()
			mkCard(t, repo, slug, c.files...)
			mkCard(t, repo, "2026-12-01-beta", "task.md")
			if c.open != "" {
				writeFile(t, filepath.Join(repo, ".coop", "ledger", "open.md"), c.open)
			}
			cards, err := List(repo)
			if err != nil {
				t.Fatal(err)
			}
			if cards[0].Stage != c.want {
				t.Errorf("List: stage = %q, want %q", cards[0].Stage, c.want)
			}
			if cards[1].Stage != StageInbox {
				t.Errorf("untagged card promoted to %q", cards[1].Stage)
			}
			if g, err := Get(repo, slug); err != nil || g.Stage != c.want {
				t.Errorf("Get: stage = %q (err %v), want %q", g.Stage, err, c.want)
			}
		})
	}
}

func TestTaskHeader(t *testing.T) {
	cases := []struct {
		name, content          string
		from, after, wantTitle string
	}{
		{"both", "from: alpha\nafter: beta\n\nFooter goes stale.\nMore.\n", "alpha", "beta", "Footer goes stale."},
		{"plain", "Just text\n", "", "", "Just text"},
		{"invalid after", "after: ../x\n\nT\n", "", "", "T"},
		{"leading blank is no header", "\nafter: alpha\n", "", "", "after: alpha"},
	}
	for _, c := range cases {
		repo := t.TempDir()
		mkCard(t, repo, "sprocket-v2")
		writeTask(t, repo, "sprocket-v2", c.content)
		got, err := Get(repo, "sprocket-v2")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got.From != c.from || got.After != c.after || got.Title != c.wantTitle {
			t.Errorf("%s: got from=%q after=%q title=%q", c.name, got.From, got.After, got.Title)
		}
	}

	repo := t.TempDir()
	mkCard(t, repo, "sprocket-v2", "plan.md")
	got, err := Get(repo, "sprocket-v2")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "sprocket-v2" {
		t.Errorf("no task.md: title = %q, want the slug", got.Title)
	}
}

func TestWaiting(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha")
	writeTask(t, repo, "alpha", "First\n")
	mkCard(t, repo, "beta")
	writeTask(t, repo, "beta", "after: alpha\n\nSecond\n")
	mkCard(t, repo, "gamma")
	writeTask(t, repo, "gamma", "after: missing\n\nThird\n")

	waiting := func() map[string]bool {
		t.Helper()
		cards, err := List(repo)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]bool{}
		for _, c := range cards {
			m[c.Slug] = c.Waiting
			// Get must agree with List on the same card.
			g, err := Get(repo, c.Slug)
			if err != nil || g.Waiting != c.Waiting {
				t.Errorf("Get(%s).Waiting = %v (err %v), List says %v", c.Slug, g.Waiting, err, c.Waiting)
			}
		}
		return m
	}

	m := waiting()
	if !m["beta"] {
		t.Error("beta should wait on inbox alpha")
	}
	if m["gamma"] {
		t.Error("gamma waits on a card that does not exist; must not be hidden")
	}
	if m["alpha"] {
		t.Error("alpha has no after")
	}

	writeFile(t, filepath.Join(repo, ".coop", "work", "alpha", "done.md"), "")
	if waiting()["beta"] {
		t.Error("beta should stop waiting once alpha is done")
	}
}

func TestWaitingCycle(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha")
	writeTask(t, repo, "alpha", "after: beta\n\nFirst\n")
	mkCard(t, repo, "beta")
	writeTask(t, repo, "beta", "after: alpha\n\nSecond\n")
	mkCard(t, repo, "gamma")
	writeTask(t, repo, "gamma", "after: gamma\n\nThird\n")

	for _, slug := range []string{"alpha", "beta", "gamma"} {
		c, err := Get(repo, slug)
		if err != nil {
			t.Fatalf("Get(%s): %v", slug, err)
		}
		if !c.Waiting {
			t.Errorf("%s: an unfinished predecessor must still read as waiting", slug)
		}
	}
	if _, err := List(repo); err != nil {
		t.Fatal(err)
	}
}

func TestWaitingNeverOnDone(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha")
	writeTask(t, repo, "alpha", "First\n")
	mkCard(t, repo, "beta", "done.md")
	writeTask(t, repo, "beta", "after: alpha\n\nSecond\n")

	g, err := Get(repo, "beta")
	if err != nil {
		t.Fatal(err)
	}
	cards, err := List(repo)
	if err != nil {
		t.Fatal(err)
	}
	if g.Waiting || cards[1].Waiting {
		t.Errorf("done card reads as waiting: Get %v, List %v", g.Waiting, cards[1].Waiting)
	}
}

func TestTaskLongLine(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha")
	long := strings.Repeat("x", 100*1024)
	writeTask(t, repo, "alpha", "after: beta\n\n"+long+"\n")
	got, err := Get(repo, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != long || got.After != "beta" {
		t.Errorf("long line: title len %d, after %q", len(got.Title), got.After)
	}
}

func TestListOrderAndIgnores(t *testing.T) {
	repo := t.TempDir()
	if cards, err := List(repo); err != nil || cards != nil {
		t.Fatalf("no store: got %v, %v; want nil, nil", cards, err)
	}

	mkCard(t, repo, "beta", "task.md")
	mkCard(t, repo, "alpha", "task.md")
	mkCard(t, repo, ".hidden", "task.md")
	mkCard(t, repo, "has space", "task.md")
	writeFile(t, filepath.Join(Root(repo), "stray.txt"), "x")

	cards, err := List(repo)
	if err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, c := range cards {
		slugs = append(slugs, c.Slug)
	}
	if want := []string{"alpha", "beta"}; !reflect.DeepEqual(slugs, want) {
		t.Errorf("slugs = %v, want %v", slugs, want)
	}
	if cards[0].Dir != filepath.Join(Root(repo), "alpha") {
		t.Errorf("Dir = %q", cards[0].Dir)
	}
}

func TestGetMissing(t *testing.T) {
	repo := t.TempDir()
	for _, slug := range []string{"nope", "../x", ""} {
		if _, err := Get(repo, slug); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Get(%q) err = %v, want ErrNotExist", slug, err)
		}
	}
}

func TestRepoRoot(t *testing.T) {
	tmp := t.TempDir()

	repo := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(filepath.Join(repo, ".git", "HEAD"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := RepoRoot(sub); err != nil || got != repo {
		t.Errorf("RepoRoot(sub) = %q, %v; want %q", got, err, repo)
	}

	repo2 := filepath.Join(tmp, "repo2")
	writeFile(t, filepath.Join(repo2, ".git"), "gitdir: /elsewhere\n")
	if got, err := RepoRoot(repo2); err != nil || got != repo2 {
		t.Errorf("RepoRoot(linked) = %q, %v; want %q", got, err, repo2)
	}

	bare := filepath.Join(tmp, "bare")
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatal(err)
	}
	// Anything above the temp tree is outside the test's control, so only a
	// hit inside it is a failure.
	if got, err := RepoRoot(bare); err == nil && strings.HasPrefix(got, tmp) {
		t.Fatalf("RepoRoot(bare) = %q, want no repo inside the temp tree", got)
	}
}

// Codex's sandbox leaves empty .git directories behind, in /tmp among
// other places. Git looks past one, and so must this: taken for a repo, it
// claims everything below it.
func TestRepoRootSkipsEmptyGitDir(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	writeFile(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/main\n")
	sub := filepath.Join(repo, "a", "b")
	for _, dir := range []string{filepath.Join(repo, "a", ".git"), sub} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := RepoRoot(sub); err != nil || got != repo {
		t.Errorf("RepoRoot(sub) = %q, %v; want %q", got, err, repo)
	}
}
