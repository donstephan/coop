package fleet

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"coop/internal/hub"
	"coop/internal/work"
)

var launchNow = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

func newRepo(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if err := os.Mkdir(filepath.Join(d, ".git"), 0o755); err != nil {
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

func plainOpts() LaunchOptions { return LaunchOptions{ClaudeCmd: "claude"} }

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

func TestLaunchWraps(t *testing.T) {
	repo := newRepo(t)
	slug := plannedCard(t, repo)
	tm := &fakeTmux{}
	_, err := Launch(tm, repo, slug, func() LaunchOptions {
		return LaunchOptions{ClaudeCmd: "claude", Wrap: func(dir, cmd string) string {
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
	opts := map[string]string{"%9/" + hub.CardMarker: slug}
	if step != "" {
		opts["%9/"+StepMarker] = step
	}
	return &fakeTmux{panes: []hub.Pane{p}, opts: opts}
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

// The one takeover: a brainstorm that finished idle hands its specced card
// to plan.
func TestLaunchTakesOverIdleBrainstorm(t *testing.T) {
	repo := newRepo(t)
	slug := speccedCard(t, repo)
	tm := idleCarrier(repo, slug, "brainstorm")
	name, err := Launch(tm, repo, slug, plainOpts)
	if err != nil {
		t.Fatal(err)
	}
	if got := tm.created[0][2]; got != "claude '/coop:plan "+slug+"'" {
		t.Errorf("cmd = %q", got)
	}
	if got := tm.opts[tm.sessions[name]+"/"+hub.CardMarker]; got != slug {
		t.Errorf("new pane tag = %q", got)
	}
	want := []string{"%9/" + hub.CardMarker, "%9/" + StepMarker}
	if !reflect.DeepEqual(tm.unset, want) {
		t.Errorf("unset = %v, want %v", tm.unset, want)
	}
}

// Every open session other than an idle brainstorm on a specced card
// refuses the launch, and a refused launch resolves no options.
func TestLaunchRefusesOpenCarrier(t *testing.T) {
	for name, tc := range map[string]struct {
		card   func(*testing.T, string) string
		step   string
		status string
		optErr error
	}{
		"plan idle, planned":       {plannedCard, "plan", "idle", nil},
		"sdd idle, implementing":   {implementingCard, "sdd", "idle", nil},
		"brainstorm idle, planned": {plannedCard, "brainstorm", "idle", nil},
		"empty step, specced":      {speccedCard, "", "idle", nil},
		"unreadable step":          {speccedCard, "brainstorm", "idle", errors.New("boom")},
		"busy brainstorm":          {speccedCard, "brainstorm", "busy", nil},
		"waiting brainstorm":       {speccedCard, "brainstorm", "waiting", nil},
	} {
		repo := newRepo(t)
		slug := tc.card(t, repo)
		tm := idleCarrier(repo, slug, tc.step)
		tm.panes[0].Claude.Status = tc.status
		tm.optErr = tc.optErr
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

// A brainstorm resumed between the checks and the untag keeps its tags.
func TestLaunchKeepsTagOfCarrierNoLongerIdle(t *testing.T) {
	repo := newRepo(t)
	slug := speccedCard(t, repo)
	tm := idleCarrier(repo, slug, "brainstorm")
	tm.onNew = func() { tm.panes[0].Claude.Status = "busy" }
	if _, err := Launch(tm, repo, slug, plainOpts); err != nil {
		t.Fatal(err)
	}
	if len(tm.unset) != 0 || tm.opts["%9/"+hub.CardMarker] != slug {
		t.Errorf("busy carrier untagged: unset=%v", tm.unset)
	}
}

// A new session whose card tag did not land must not take the card from
// the old carrier, or nothing carries it.
func TestLaunchKeepsCarrierTagWhenNewTagFails(t *testing.T) {
	repo := newRepo(t)
	slug := speccedCard(t, repo)
	tm := idleCarrier(repo, slug, "brainstorm")
	tm.setErr, tm.setErrOn = errors.New("boom"), hub.CardMarker
	if _, err := Launch(tm, repo, slug, plainOpts); err != nil {
		t.Fatal(err)
	}
	if len(tm.unset) != 0 || tm.opts["%9/"+hub.CardMarker] != slug {
		t.Errorf("old carrier untagged: unset=%v opts=%v", tm.unset, tm.opts)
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
