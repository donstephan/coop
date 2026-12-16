package fleet

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"coop/internal/hub"
	"coop/internal/work"
)

// Helpers shared by the next and take tests.

var nextNow = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)

func nextRepo(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d, ".git", "HEAD"), 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

// cardAt adds a card whose text is word and gives it the files of stage.
func cardAt(t *testing.T, repo, word string, stage work.Stage, opts work.AddOptions) string {
	t.Helper()
	c, err := work.Add(repo, word, opts, nextNow)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	switch stage {
	case work.StageSpecced:
		files = []string{"spec.md"}
	case work.StagePlanned:
		files = []string{"spec.md", "plan.md"}
	case work.StageImplementing:
		files = []string{"spec.md", "plan.md", "run/run.md"}
	case work.StageReview:
		files = []string{"spec.md", "plan.md", "run/review.md"}
	case work.StageDone:
		files = []string{"done.md"}
	}
	for _, f := range files {
		writeCardFile(t, repo, c.Slug, f, "x\n")
	}
	return c.Slug
}

func writeCardFile(t *testing.T, repo, slug, rel, body string) {
	t.Helper()
	p := filepath.Join(work.Root(repo), slug, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// declares gives slug a plan whose Files block names paths.
func declares(t *testing.T, repo, slug string, paths ...string) {
	t.Helper()
	body := "### Task 1: thing\n\n**Files:**\n"
	for _, p := range paths {
		body += "- Modify: `" + p + "`\n"
	}
	writeCardFile(t, repo, slug, "plan.md", body)
}

// holds makes slug a run whose manifest holds paths.
func holds(t *testing.T, repo, slug string, paths ...string) {
	t.Helper()
	body := "## Manifest\n\n"
	for _, p := range paths {
		body += p + "\n"
	}
	writeCardFile(t, repo, slug, "run/run.md", body)
}

func prioritize(t *testing.T, repo, slug, level string) {
	t.Helper()
	if err := work.SetPriority(repo, slug, level); err != nil {
		t.Fatal(err)
	}
}

// paneAt is a Claude pane in dir carrying card at step.
func paneAt(session, id, status, dir, card, step string) hub.Pane {
	return hub.Pane{Session: session, ID: id, Path: dir, Card: card, Step: step,
		Claude: &hub.ClaudeState{Status: status}}
}

func readNext(t *testing.T, tm *fakeTmux, repo, self string) Next {
	t.Helper()
	n, err := ReadNext(tm, repo, self)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// offered is the offers as slug:step, in rank order.
func offered(n Next) []string {
	var out []string
	for _, o := range n.Offers {
		out = append(out, o.Card.Slug+":"+o.Step)
	}
	return out
}

func TestNextOffersByStageAndStep(t *testing.T) {
	repo := nextRepo(t)
	inbox := cardAt(t, repo, "alpha", work.StageInbox, work.AddOptions{})
	specced := cardAt(t, repo, "beta", work.StageSpecced, work.AddOptions{})
	planned := cardAt(t, repo, "gamma", work.StagePlanned, work.AddOptions{})
	implementing := cardAt(t, repo, "delta", work.StageImplementing, work.AddOptions{})
	cardAt(t, repo, "epsilon", work.StageReview, work.AddOptions{})
	cardAt(t, repo, "zeta", work.StageDone, work.AddOptions{})
	parked := cardAt(t, repo, "eta", work.StagePlanned, work.AddOptions{})
	if err := work.Park(repo, parked, "later", nextNow); err != nil {
		t.Fatal(err)
	}
	n := readNext(t, &fakeTmux{}, repo, "")
	want := []string{implementing + ":sdd", planned + ":sdd", specced + ":plan", inbox + ":brainstorm"}
	if got := offered(n); !reflect.DeepEqual(got, want) {
		t.Errorf("offers = %v, want %v", got, want)
	}
	if n.Review != 1 || n.Parked != 1 || len(n.Skips) != 0 || n.NoTmux {
		t.Errorf("review %d, parked %d, skips %v, notmux %v", n.Review, n.Parked, n.Skips, n.NoTmux)
	}
}

func TestNextRank(t *testing.T) {
	t.Run("level first", func(t *testing.T) {
		repo := nextRepo(t)
		high := cardAt(t, repo, "alpha", work.StageInbox, work.AddOptions{})
		prioritize(t, repo, high, "high")
		normalPlanned := cardAt(t, repo, "beta", work.StagePlanned, work.AddOptions{})
		low := cardAt(t, repo, "gamma", work.StagePlanned, work.AddOptions{})
		prioritize(t, repo, low, "low")
		normalInbox := cardAt(t, repo, "delta", work.StageInbox, work.AddOptions{})
		want := []string{high + ":brainstorm", normalPlanned + ":sdd", normalInbox + ":brainstorm", low + ":sdd"}
		if got := offered(readNext(t, &fakeTmux{}, repo, "")); !reflect.DeepEqual(got, want) {
			t.Errorf("offers = %v, want %v", got, want)
		}
	})
	t.Run("unblocking beats stage", func(t *testing.T) {
		repo := nextRepo(t)
		blocker := cardAt(t, repo, "alpha", work.StageInbox, work.AddOptions{})
		planned := cardAt(t, repo, "beta", work.StagePlanned, work.AddOptions{})
		cardAt(t, repo, "omega", work.StageInbox, work.AddOptions{After: blocker})
		want := []string{blocker + ":brainstorm", planned + ":sdd"}
		if got := offered(readNext(t, &fakeTmux{}, repo, "")); !reflect.DeepEqual(got, want) {
			t.Errorf("offers = %v, want %v", got, want)
		}
	})
	t.Run("parked or done dependant does not count", func(t *testing.T) {
		repo := nextRepo(t)
		blocker := cardAt(t, repo, "alpha", work.StageInbox, work.AddOptions{})
		planned := cardAt(t, repo, "beta", work.StagePlanned, work.AddOptions{})
		parked := cardAt(t, repo, "omega", work.StageInbox, work.AddOptions{After: blocker})
		if err := work.Park(repo, parked, "later", nextNow); err != nil {
			t.Fatal(err)
		}
		cardAt(t, repo, "psi", work.StageDone, work.AddOptions{After: blocker})
		want := []string{planned + ":sdd", blocker + ":brainstorm"}
		if got := offered(readNext(t, &fakeTmux{}, repo, "")); !reflect.DeepEqual(got, want) {
			t.Errorf("offers = %v, want %v", got, want)
		}
	})
	t.Run("stage then slug", func(t *testing.T) {
		repo := nextRepo(t)
		inboxA := cardAt(t, repo, "alpha", work.StageInbox, work.AddOptions{})
		inboxB := cardAt(t, repo, "beta", work.StageInbox, work.AddOptions{})
		specced := cardAt(t, repo, "gamma", work.StageSpecced, work.AddOptions{})
		planned := cardAt(t, repo, "delta", work.StagePlanned, work.AddOptions{})
		implementing := cardAt(t, repo, "epsilon", work.StageImplementing, work.AddOptions{})
		want := []string{implementing + ":sdd", planned + ":sdd", specced + ":plan", inboxA + ":brainstorm", inboxB + ":brainstorm"}
		if got := offered(readNext(t, &fakeTmux{}, repo, "")); !reflect.DeepEqual(got, want) {
			t.Errorf("offers = %v, want %v", got, want)
		}
	})
}

func TestNextSkipsCarriedCard(t *testing.T) {
	repo, other := nextRepo(t), nextRepo(t)
	slug := cardAt(t, repo, "alpha", work.StagePlanned, work.AddOptions{})

	busy := paneAt("worker", "%1", "busy", repo, slug, "sdd")
	n := readNext(t, &fakeTmux{panes: []hub.Pane{busy}}, repo, "")
	if want := []Skip{{slug, "session worker"}}; len(n.Offers) != 0 || !reflect.DeepEqual(n.Skips, want) {
		t.Errorf("carried: offers %v, skips %v", offered(n), n.Skips)
	}

	finished := paneAt("worker", "%1", "idle", repo, slug, "plan")
	finished.Finished = true
	hubPane := paneAt("roost", "%0", "busy", repo, slug, "sdd")
	hubPane.Hub = true
	for name, tc := range map[string]struct {
		pane hub.Pane
		self string
	}{
		"other checkout": {paneAt("worker", "%1", "busy", other, slug, "sdd"), ""},
		"finished idle":  {finished, ""},
		"hub":            {hubPane, ""},
		"self":           {busy, "%1"},
	} {
		n := readNext(t, &fakeTmux{panes: []hub.Pane{tc.pane}}, repo, tc.self)
		if want := []string{slug + ":sdd"}; !reflect.DeepEqual(offered(n), want) || len(n.Skips) != 0 {
			t.Errorf("%s: offers %v, skips %v", name, offered(n), n.Skips)
		}
	}
}

func TestNextSkipsWaiting(t *testing.T) {
	repo := nextRepo(t)
	blocker := cardAt(t, repo, "alpha", work.StageInbox, work.AddOptions{})
	waiting := cardAt(t, repo, "beta", work.StagePlanned, work.AddOptions{After: blocker})
	n := readNext(t, &fakeTmux{}, repo, "")
	if want := []Skip{{waiting, "after " + blocker}}; !reflect.DeepEqual(n.Skips, want) {
		t.Errorf("skips = %v, want %v", n.Skips, want)
	}
	if want := []string{blocker + ":brainstorm"}; !reflect.DeepEqual(offered(n), want) {
		t.Errorf("offers = %v, want %v", offered(n), want)
	}
}

func TestNextSkipsOverlap(t *testing.T) {
	t.Run("live manifest", func(t *testing.T) {
		repo := nextRepo(t)
		a := cardAt(t, repo, "alpha", work.StagePlanned, work.AddOptions{})
		declares(t, repo, a, "x.go")
		b := cardAt(t, repo, "beta", work.StagePlanned, work.AddOptions{})
		declares(t, repo, b, "x.go")
		holds(t, repo, b, "x.go")
		n := readNext(t, &fakeTmux{}, repo, "")
		if want := []Skip{{a, "overlaps " + b + ": x.go"}}; !reflect.DeepEqual(n.Skips, want) {
			t.Errorf("skips = %v, want %v", n.Skips, want)
		}
		if want := []string{b + ":sdd"}; !reflect.DeepEqual(offered(n), want) {
			t.Errorf("offers = %v, want %v", offered(n), want)
		}
	})
	t.Run("own run is no overlap", func(t *testing.T) {
		repo := nextRepo(t)
		a := cardAt(t, repo, "alpha", work.StagePlanned, work.AddOptions{})
		declares(t, repo, a, "x.go")
		holds(t, repo, a, "x.go")
		n := readNext(t, &fakeTmux{}, repo, "")
		if want := []string{a + ":sdd"}; !reflect.DeepEqual(offered(n), want) || len(n.Skips) != 0 {
			t.Errorf("offers %v, skips %v", offered(n), n.Skips)
		}
	})
	t.Run("taken for sdd", func(t *testing.T) {
		repo := nextRepo(t)
		a := cardAt(t, repo, "alpha", work.StagePlanned, work.AddOptions{})
		declares(t, repo, a, "y.go")
		c := cardAt(t, repo, "gamma", work.StagePlanned, work.AddOptions{})
		declares(t, repo, c, "y.go")

		n := readNext(t, &fakeTmux{}, repo, "")
		if want := []string{a + ":sdd", c + ":sdd"}; !reflect.DeepEqual(offered(n), want) || len(n.Skips) != 0 {
			t.Errorf("free: offers %v, skips %v", offered(n), n.Skips)
		}

		taken := paneAt("worker", "%2", "busy", repo, c, "sdd")
		n = readNext(t, &fakeTmux{panes: []hub.Pane{taken}}, repo, "%1")
		want := []Skip{{a, "overlaps " + c + ": y.go"}, {c, "session worker"}}
		if len(n.Offers) != 0 || !reflect.DeepEqual(n.Skips, want) {
			t.Errorf("taken: offers %v, skips %v, want skips %v", offered(n), n.Skips, want)
		}

		taken.Claude.Status = "idle"
		taken.Finished = true
		n = readNext(t, &fakeTmux{panes: []hub.Pane{taken}}, repo, "%1")
		if want := []string{a + ":sdd", c + ":sdd"}; !reflect.DeepEqual(offered(n), want) || len(n.Skips) != 0 {
			t.Errorf("finished: offers %v, skips %v", offered(n), n.Skips)
		}
	})
}

func TestNextWithoutTmux(t *testing.T) {
	repo := nextRepo(t)
	slug := cardAt(t, repo, "alpha", work.StagePlanned, work.AddOptions{})
	tm := &fakeTmux{
		panes:   []hub.Pane{paneAt("worker", "%1", "busy", repo, slug, "sdd")},
		listErr: os.ErrPermission,
	}
	n := readNext(t, tm, repo, "")
	if !n.NoTmux {
		t.Error("NoTmux = false")
	}
	if want := []string{slug + ":sdd"}; !reflect.DeepEqual(offered(n), want) || len(n.Skips) != 0 {
		t.Errorf("offers %v, skips %v", offered(n), n.Skips)
	}
}

func TestFormatNext(t *testing.T) {
	n := Next{
		Offers: []Offer{
			{Card: work.Card{Slug: "2026-01-02-alpha", Stage: work.StagePlanned, Detail: "7 tasks",
				Priority: "high", Name: "Toolbox image cleanup", Title: "Delete old images"}, Step: "sdd"},
			{Card: work.Card{Slug: "2026-01-03-beta", Stage: work.StageInbox,
				Title: "two\nlines\twith a tab"}, Step: "brainstorm"},
			{Card: work.Card{Slug: "2026-01-04-gamma", Stage: work.StageImplementing, Detail: "4/9",
				Priority: "low", Title: "resume"}, Step: "sdd"},
		},
		Skips:  []Skip{{"2026-01-05-delta", "session sprocket-v2-delta"}, {"2026-01-06-epsilon", "after 2026-01-02-alpha"}},
		Review: 2, Parked: 1, NoTmux: true,
	}
	want := []string{
		"card\t2026-01-02-alpha\tplanned 7 tasks\thigh\tsdd\tToolbox image cleanup\tDelete old images",
		"card\t2026-01-03-beta\tinbox\tnormal\tbrainstorm\t-\ttwo lines with a tab",
		"card\t2026-01-04-gamma\timplementing 4/9\tlow\tsdd\t-\tresume",
		"skip\t2026-01-05-delta\tsession sprocket-v2-delta",
		"skip\t2026-01-06-epsilon\tafter 2026-01-02-alpha",
		"review\t2",
		"parked\t1",
		"note\tsessions not checked: tmux unreachable",
	}
	if got := FormatNext(n); !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	if got := FormatNext(Next{}); len(got) != 0 {
		t.Errorf("empty: %q", got)
	}
}
