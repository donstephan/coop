package fleet

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"coop/internal/agent"
	"coop/internal/hub"
	"coop/internal/work"
)

var launchNow = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

func newRepo(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d, ".git", "HEAD"), 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func addCard(t *testing.T, repo, text string, opts work.AddOptions) string {
	t.Helper()
	c, err := work.Add(repo, text, opts, launchNow)
	if err != nil {
		t.Fatal(err)
	}
	return c.Slug
}

func touch(t *testing.T, repo, slug string, rel ...string) {
	t.Helper()
	p := filepath.Join(append([]string{work.Root(repo), slug}, rel...)...)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func plainOpts() LaunchOptions { return LaunchOptions{Cmd: "claude"} }

// noOpts fails the test if a launch resolves its options: a refused launch
// must not, since resolving them writes files.
func noOpts(t *testing.T, name string) func() LaunchOptions {
	return func() LaunchOptions {
		t.Errorf("%s: options resolved", name)
		return plainOpts()
	}
}

func plannedCard(t *testing.T, repo string) string {
	slug := addCard(t, repo, "fix thing", work.AddOptions{})
	touch(t, repo, slug, "spec.md")
	touch(t, repo, slug, "plan.md")
	return slug
}

func TestLaunchPlannedStartsSDD(t *testing.T) {
	repo := newRepo(t)
	slug := plannedCard(t, repo)
	tm := &fakeTmux{}
	name, err := Launch(tm, repo, slug, plainOpts)
	if err != nil {
		t.Fatal(err)
	}
	if len(tm.created) != 1 {
		t.Fatalf("created = %v", tm.created)
	}
	c := tm.created[0]
	if c[0] != name || c[1] != repo || c[2] != "claude '/coop:sdd "+slug+"'" || c[3] != "0" || c[4] != "0" {
		t.Errorf("NewSession = %v", c)
	}
	if got := tm.opts[tm.sessions[name]+"/"+hub.CardMarker]; got != slug {
		t.Errorf("card tag = %q", got)
	}
	if got := tm.opts[tm.sessions[name]+"/"+StepMarker]; got != "sdd" {
		t.Errorf("step tag = %q", got)
	}
}

func TestLaunchCodex(t *testing.T) {
	repo := newRepo(t)
	slug := plannedCard(t, repo)
	tm := &fakeTmux{}
	name, err := Launch(tm, repo, slug, func() LaunchOptions {
		return LaunchOptions{Agent: agent.Codex, Cmd: "codex"}
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := tm.created[0][2], "codex '$coop-sdd "+slug+"'"; got != want {
		t.Errorf("cmd = %q, want %q", got, want)
	}
	id := tm.sessions[name]
	if tm.opts[id+"/"+hub.AgentMarker] != "codex" || tm.opts[id+"/"+hub.CardMarker] != slug {
		t.Errorf("options = %v", tm.opts)
	}
}

func TestLaunchWraps(t *testing.T) {
	repo := newRepo(t)
	slug := plannedCard(t, repo)
	tm := &fakeTmux{}
	_, err := Launch(tm, repo, slug, func() LaunchOptions {
		return LaunchOptions{Cmd: "claude", Wrap: func(dir, cmd string) string {
			return "wrap " + dir + " [" + cmd + "]"
		}}
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := tm.created[0][2], "wrap "+repo+" [claude '/coop:sdd "+slug+"']"; got != want {
		t.Errorf("cmd = %q, want %q", got, want)
	}
}

func idleCarrier(repo, slug, step string) *fakeTmux {
	p := claudePane("carrier", "%9", "idle")
	p.Path, p.Card = repo, slug
	p.Step = step
	return &fakeTmux{panes: []hub.Pane{p}}
}

func speccedCard(t *testing.T, repo string) string {
	slug := addCard(t, repo, "fix thing", work.AddOptions{})
	touch(t, repo, slug, "spec.md")
	return slug
}

func implementingCard(t *testing.T, repo string) string {
	slug := plannedCard(t, repo)
	touch(t, repo, slug, "run", "run.md")
	return slug
}

// Any open session on the card refuses the launch, idle or not, and a
// refused launch resolves no options. An idle brainstorm on a specced card
// is the case that used to be taken over: spec.md is written before the
// human approves it, so that session is waiting on them, not finished.
func TestLaunchRefusesOpenCarrier(t *testing.T) {
	for name, tc := range map[string]struct {
		card   func(*testing.T, string) string
		step   string
		status string
	}{
		"brainstorm idle, specced": {speccedCard, "brainstorm", "idle"},
		"plan idle, planned":       {plannedCard, "plan", "idle"},
		"sdd idle, implementing":   {implementingCard, "sdd", "idle"},
		"brainstorm idle, planned": {plannedCard, "brainstorm", "idle"},
		"empty step, specced":      {speccedCard, "", "idle"},
		"busy brainstorm":          {speccedCard, "brainstorm", "busy"},
		"waiting brainstorm":       {speccedCard, "brainstorm", "waiting"},
	} {
		repo := newRepo(t)
		slug := tc.card(t, repo)
		tm := idleCarrier(repo, slug, tc.step)
		tm.panes[0].Claude.Status = tc.status
		_, err := Launch(tm, repo, slug, noOpts(t, name))
		var be *BusyError
		if !errors.As(err, &be) || be.Session != "carrier" {
			t.Errorf("%s: err = %v", name, err)
		}
		if len(tm.created) != 0 || len(tm.unset) != 0 {
			t.Errorf("%s: created %v, unset %v", name, tm.created, tm.unset)
		}
	}
}

func TestLaunchIgnoresCarrierInOtherRepo(t *testing.T) {
	repo, other := newRepo(t), newRepo(t)
	slug := plannedCard(t, repo)
	p := claudePane("elsewhere", "%1", "busy")
	p.Path, p.Card = other, slug
	tm := &fakeTmux{panes: []hub.Pane{p}}
	if _, err := Launch(tm, repo, slug, plainOpts); err != nil {
		t.Fatal(err)
	}
	if len(tm.unset) != 0 {
		t.Errorf("unset = %v", tm.unset)
	}
}

func TestLaunchRefuses(t *testing.T) {
	repo := newRepo(t)
	blocker := addCard(t, repo, "blocker", work.AddOptions{})
	waiting := addCard(t, repo, "waits", work.AddOptions{After: blocker})
	parked := addCard(t, repo, "parked one", work.AddOptions{})
	if err := work.Park(repo, parked, "later", launchNow); err != nil {
		t.Fatal(err)
	}
	review := addCard(t, repo, "in review", work.AddOptions{})
	touch(t, repo, review, "run", "review.md")
	done := addCard(t, repo, "finished", work.AddOptions{})
	if err := work.Done(repo, []string{done}, "shipped", launchNow); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ slug, reason string }{
		"waiting": {waiting, "is waiting on " + blocker},
		"parked":  {parked, "is parked"},
		"review":  {review, "is awaiting review"},
		"done":    {done, "is done"},
		"unknown": {"2026-01-01-nope", "no such file or directory"},
	} {
		tm := &fakeTmux{}
		_, err := Launch(tm, repo, tc.slug, noOpts(t, name))
		if err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%s: err = %v, want it to contain %q", name, err, tc.reason)
		}
		if len(tm.created) != 0 {
			t.Errorf("%s: NewSession called", name)
		}
	}
}

// An approved plan's session is idle and marked finished: the run starts
// beside it, in a session of its own.
func TestLaunchPastFinishedIdleCarrier(t *testing.T) {
	repo := newRepo(t)
	slug := plannedCard(t, repo)
	tm := idleCarrier(repo, slug, "plan")
	tm.panes[0].Finished = true
	name, err := Launch(tm, repo, slug, plainOpts)
	if err != nil {
		t.Fatal(err)
	}
	if name == "carrier" || len(tm.created) != 1 || !strings.Contains(tm.created[0][2], "/coop:sdd "+slug) {
		t.Fatalf("name %q, created %v", name, tm.created)
	}
}

// The mark is only proof while the session is idle.
func TestLaunchRefusesFinishedBusyCarrier(t *testing.T) {
	repo := newRepo(t)
	slug := plannedCard(t, repo)
	tm := idleCarrier(repo, slug, "plan")
	tm.panes[0].Claude.Status = "busy"
	tm.panes[0].Finished = true
	_, err := Launch(tm, repo, slug, plainOpts)
	var be *BusyError
	if !errors.As(err, &be) || len(tm.created) != 0 {
		t.Fatalf("err = %v, created %v", err, tm.created)
	}
}

// writePlan gives a planned card a plan declaring paths.
func writePlan(t *testing.T, repo, slug string, paths ...string) {
	t.Helper()
	body := "### Task 1: thing\n\n**Files:**\n"
	for _, p := range paths {
		body += "- Modify: `" + p + "`\n"
	}
	if err := os.WriteFile(filepath.Join(work.Root(repo), slug, "plan.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// claim makes slug a run in progress holding paths.
func claim(t *testing.T, repo, slug string, paths ...string) {
	t.Helper()
	body := "## Manifest\n\n"
	for _, p := range paths {
		body += p + "\n"
	}
	dir := filepath.Join(work.Root(repo), slug, "run")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "run.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A run that would touch a file another run holds is refused before it
// starts, naming the run and the file, and resolves no options.
func TestLaunchRefusesOverlappingRun(t *testing.T) {
	repo := newRepo(t)
	other := addCard(t, repo, "other thing", work.AddOptions{})
	touch(t, repo, other, "spec.md")
	touch(t, repo, other, "plan.md")
	claim(t, repo, other, "internal/valve/valve.go", "cmd/sprocket/main.go")
	slug := plannedCard(t, repo)
	writePlan(t, repo, slug, "docs/guide.md", "cmd/sprocket/main.go")
	tm := &fakeTmux{}
	_, err := Launch(tm, repo, slug, noOpts(t, "overlap"))
	var over *OverlapError
	if !errors.As(err, &over) {
		t.Fatalf("err = %v, want an OverlapError", err)
	}
	if over.Run != other || over.Path != "cmd/sprocket/main.go" {
		t.Errorf("got %+v", over)
	}
	if len(tm.created) != 0 {
		t.Errorf("created %v", tm.created)
	}
}

func TestLaunchDisjointRunStarts(t *testing.T) {
	repo := newRepo(t)
	other := addCard(t, repo, "other thing", work.AddOptions{})
	touch(t, repo, other, "spec.md")
	touch(t, repo, other, "plan.md")
	claim(t, repo, other, "internal/valve/valve.go")
	slug := plannedCard(t, repo)
	writePlan(t, repo, slug, "docs/guide.md")
	if _, err := Launch(&fakeTmux{}, repo, slug, plainOpts); err != nil {
		t.Fatal(err)
	}
}

// Resuming an interrupted run meets its own claim, which is not an overlap.
func TestLaunchIgnoresOwnClaim(t *testing.T) {
	repo := newRepo(t)
	slug := plannedCard(t, repo)
	writePlan(t, repo, slug, "docs/guide.md")
	claim(t, repo, slug, "docs/guide.md")
	if _, err := Launch(&fakeTmux{}, repo, slug, plainOpts); err != nil {
		t.Fatal(err)
	}
}
