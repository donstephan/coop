package fleet

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"coop/internal/hub"
	"coop/internal/work"
)

// wroteNothing fails the test if tm saw any option set or unset.
func wroteNothing(t *testing.T, name string, tm *fakeTmux) {
	t.Helper()
	if len(tm.opts) != 0 || len(tm.unset) != 0 {
		t.Errorf("%s: opts %v, unset %v", name, tm.opts, tm.unset)
	}
}

func TestTakeTagsPane(t *testing.T) {
	repo := nextRepo(t)
	slug := cardAt(t, repo, "alpha", work.StagePlanned, work.AddOptions{})
	tm := &fakeTmux{panes: []hub.Pane{paneAt("alpha", "%1", "busy", repo, "", "")}}
	step, err := Take(tm, repo, slug, "%1")
	if err != nil || step != "sdd" {
		t.Fatalf("step %q, err %v", step, err)
	}
	want := map[string]string{"%1/" + hub.CardMarker: slug, "%1/" + hub.StepMarker: "sdd"}
	if !reflect.DeepEqual(tm.opts, want) {
		t.Errorf("opts = %v, want %v", tm.opts, want)
	}
	if want := []string{"%1/" + hub.FinishedMarker}; !reflect.DeepEqual(tm.unset, want) {
		t.Errorf("unset = %v, want %v", tm.unset, want)
	}
}

func TestTakeRefuses(t *testing.T) {
	repo := nextRepo(t)
	blocker := cardAt(t, repo, "alpha", work.StageInbox, work.AddOptions{})
	waiting := cardAt(t, repo, "beta", work.StageInbox, work.AddOptions{After: blocker})
	parked := cardAt(t, repo, "gamma", work.StageInbox, work.AddOptions{})
	if err := work.Park(repo, parked, "later", nextNow); err != nil {
		t.Fatal(err)
	}
	review := cardAt(t, repo, "delta", work.StageReview, work.AddOptions{})
	done := cardAt(t, repo, "epsilon", work.StageDone, work.AddOptions{})
	self := func() *fakeTmux {
		return &fakeTmux{panes: []hub.Pane{paneAt("mine", "%1", "busy", repo, "", "")}}
	}
	for name, tc := range map[string]struct{ slug, reason string }{
		"waiting": {waiting, "is waiting on " + blocker},
		"parked":  {parked, "is parked"},
		"review":  {review, "is awaiting review"},
		"done":    {done, "is done"},
	} {
		tm := self()
		_, err := Take(tm, repo, tc.slug, "%1")
		if err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%s: err = %v, want it to contain %q", name, err, tc.reason)
		}
		wroteNothing(t, name, tm)
	}

	tm := self()
	if _, err := Take(tm, repo, "2026-01-01-nope", "%1"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("unknown: err = %v", err)
	}
	wroteNothing(t, "unknown", tm)

	t.Run("carried", func(t *testing.T) {
		slug := cardAt(t, repo, "zeta", work.StagePlanned, work.AddOptions{})
		tm := self()
		tm.panes = append(tm.panes, paneAt("other", "%2", "idle", repo, slug, "plan"))
		_, err := Take(tm, repo, slug, "%1")
		var be *BusyError
		if !errors.As(err, &be) || be.Session != "other" {
			t.Errorf("err = %v", err)
		}
		wroteNothing(t, "carried", tm)

		tm = self()
		done := paneAt("other", "%2", "idle", repo, slug, "plan")
		done.Finished = true
		tm.panes = append(tm.panes, done)
		if step, err := Take(tm, repo, slug, "%1"); err != nil || step != "sdd" {
			t.Errorf("finished carrier: step %q, err %v", step, err)
		}
	})

	t.Run("overlaps a run", func(t *testing.T) {
		repo := nextRepo(t)
		running := cardAt(t, repo, "alpha", work.StagePlanned, work.AddOptions{})
		holds(t, repo, running, "x.go")
		slug := cardAt(t, repo, "beta", work.StagePlanned, work.AddOptions{})
		declares(t, repo, slug, "docs/guide.md", "x.go")
		tm := &fakeTmux{panes: []hub.Pane{paneAt("mine", "%1", "busy", repo, "", "")}}
		_, err := Take(tm, repo, slug, "%1")
		var over *OverlapError
		if !errors.As(err, &over) || over.Run != running || over.Path != "x.go" {
			t.Errorf("err = %v", err)
		}
		wroteNothing(t, "overlaps a run", tm)
	})

	t.Run("overlaps a taken card", func(t *testing.T) {
		repo := nextRepo(t)
		taken := cardAt(t, repo, "alpha", work.StagePlanned, work.AddOptions{})
		declares(t, repo, taken, "y.go")
		slug := cardAt(t, repo, "beta", work.StagePlanned, work.AddOptions{})
		declares(t, repo, slug, "y.go")
		tm := &fakeTmux{panes: []hub.Pane{
			paneAt("mine", "%1", "busy", repo, "", ""),
			paneAt("other", "%2", "busy", repo, taken, "sdd"),
		}}
		_, err := Take(tm, repo, slug, "%1")
		var over *OverlapError
		if !errors.As(err, &over) || over.Run != taken || over.Path != "y.go" {
			t.Errorf("err = %v", err)
		}
		wroteNothing(t, "overlaps a taken card", tm)
	})
}

func TestTakeSameCardIsNoOp(t *testing.T) {
	repo := nextRepo(t)
	slug := cardAt(t, repo, "alpha", work.StageSpecced, work.AddOptions{})
	tm := &fakeTmux{panes: []hub.Pane{paneAt("mine", "%1", "busy", repo, slug, "plan")}}
	step, err := Take(tm, repo, slug, "%1")
	if err != nil || step != "plan" {
		t.Fatalf("step %q, err %v", step, err)
	}
	wroteNothing(t, "same card", tm)
}

// A session already on the card is its own: enter's "launch anyway?" on a
// waiting card, or a run that reached review, must not be refused by its own
// skill's take.
func TestTakeCarriedIgnoresStage(t *testing.T) {
	repo := nextRepo(t)
	blocker := cardAt(t, repo, "alpha", work.StageInbox, work.AddOptions{})
	waiting := cardAt(t, repo, "beta", work.StageInbox, work.AddOptions{After: blocker})
	tm := &fakeTmux{panes: []hub.Pane{paneAt("mine", "%1", "busy", repo, waiting, "brainstorm")}}
	step, err := Take(tm, repo, waiting, "%1")
	if err != nil || step != "brainstorm" {
		t.Errorf("waiting: step %q, err %v", step, err)
	}
	wroteNothing(t, "waiting", tm)

	review := cardAt(t, repo, "gamma", work.StageReview, work.AddOptions{})
	tm = &fakeTmux{panes: []hub.Pane{paneAt("mine", "%1", "idle", repo, review, "sdd")}}
	step, err = Take(tm, repo, review, "%1")
	if err != nil || step != "" {
		t.Errorf("review: step %q, err %v", step, err)
	}
	wroteNothing(t, "review", tm)
}

// A session that went plan → sdd in place must read sdd, or holders would
// not count its plan's files.
func TestTakeCarriedUpdatesStep(t *testing.T) {
	repo := nextRepo(t)
	slug := cardAt(t, repo, "alpha", work.StagePlanned, work.AddOptions{})
	p := paneAt("mine", "%1", "busy", repo, slug, "plan")
	p.Finished = true
	tm := &fakeTmux{panes: []hub.Pane{p}}
	step, err := Take(tm, repo, slug, "%1")
	if err != nil || step != "sdd" {
		t.Fatalf("step %q, err %v", step, err)
	}
	if want := map[string]string{"%1/" + hub.StepMarker: "sdd"}; !reflect.DeepEqual(tm.opts, want) {
		t.Errorf("opts = %v, want %v", tm.opts, want)
	}
	if len(tm.unset) != 0 {
		t.Errorf("unset = %v", tm.unset)
	}
}

func TestTakeRetags(t *testing.T) {
	repo := nextRepo(t)
	old := cardAt(t, repo, "alpha", work.StagePlanned, work.AddOptions{})
	slug := cardAt(t, repo, "beta", work.StageInbox, work.AddOptions{})
	tm := &fakeTmux{panes: []hub.Pane{paneAt("mine", "%1", "idle", repo, old, "sdd")}}
	step, err := Take(tm, repo, slug, "%1")
	if err != nil || step != "brainstorm" {
		t.Fatalf("step %q, err %v", step, err)
	}
	if tm.opts["%1/"+hub.CardMarker] != slug || tm.opts["%1/"+hub.StepMarker] != "brainstorm" {
		t.Errorf("opts = %v", tm.opts)
	}
}

func TestTakeNeedsOwnPane(t *testing.T) {
	repo, other := nextRepo(t), nextRepo(t)
	slug := cardAt(t, repo, "alpha", work.StagePlanned, work.AddOptions{})
	for _, pane := range []string{"", "%9"} {
		tm := &fakeTmux{panes: []hub.Pane{paneAt("mine", "%1", "busy", repo, "", "")}}
		if _, err := Take(tm, repo, slug, pane); !errors.Is(err, ErrNoPane) {
			t.Errorf("pane %q: err = %v", pane, err)
		}
		wroteNothing(t, "pane "+pane, tm)
	}

	tm := &fakeTmux{panes: []hub.Pane{paneAt("mine", "%1", "busy", other, "", "")}}
	_, err := Take(tm, repo, slug, "%1")
	if err == nil || !strings.Contains(err.Error(), repo) || !strings.Contains(err.Error(), other) {
		t.Errorf("other repo: err = %v", err)
	}
	wroteNothing(t, "other repo", tm)
}
