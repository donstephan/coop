package fleet

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"coop/internal/hub"
	"coop/internal/work"
)

func snapOf(stage work.Stage, status string) Snapshot {
	s := Snapshot{Stages: map[string]work.Stage{"alpha": stage}, Tagged: map[string]Session{}, Live: map[string]bool{}}
	if status != "" {
		s.Tagged["%1"] = Session{Name: "sprocket-v2-alpha", Pane: "%1", Card: "alpha", Status: status}
		s.Live["%1"] = true
	}
	return s
}

// changes is Changes for a single step, where base and prev are one poll.
func changes(old, cur Snapshot) []string { return Changes(old, old, cur) }

func TestChangesStage(t *testing.T) {
	got := changes(snapOf(work.StagePlanned, ""), snapOf(work.StageImplementing, ""))
	if want := []string{"stage alpha planned implementing"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestChangesIgnoresBusyWaitingFlip(t *testing.T) {
	busy, waiting := snapOf(work.StagePlanned, "busy"), snapOf(work.StagePlanned, "waiting")
	if got := changes(busy, waiting); len(got) != 0 {
		t.Errorf("busy->waiting: %v", got)
	}
	if got := changes(waiting, busy); len(got) != 0 {
		t.Errorf("waiting->busy: %v", got)
	}
}

func TestChangesReportsIdle(t *testing.T) {
	got := changes(snapOf(work.StagePlanned, "busy"), snapOf(work.StagePlanned, "idle"))
	if want := []string{"idle sprocket-v2-alpha alpha"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestChangesReportsEndedSession(t *testing.T) {
	got := changes(snapOf(work.StagePlanned, "busy"), snapOf(work.StagePlanned, ""))
	if want := []string{"ended sprocket-v2-alpha alpha"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Launch untags an idle carrier it takes over; the pane lives on, so it
// has not ended.
func TestChangesUntaggedPaneHasNotEnded(t *testing.T) {
	cur := snapOf(work.StagePlanned, "")
	cur.Live["%1"] = true
	if got := changes(snapOf(work.StagePlanned, "idle"), cur); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

// Stages are compared with base, not the previous poll.
func TestChangesStageAgainstBase(t *testing.T) {
	base := snapOf(work.StageSpecced, "")
	moved := snapOf(work.StagePlanned, "")
	got := Changes(base, moved, moved)
	if want := []string{"stage alpha specced planned"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestChangesIgnoresNewCardsAndSessions(t *testing.T) {
	old := Snapshot{Stages: map[string]work.Stage{}, Tagged: map[string]Session{}}
	if got := changes(old, snapOf(work.StagePlanned, "busy")); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

func TestSnapFiltersRepo(t *testing.T) {
	repo, other := newRepo(t), newRepo(t)
	slug := addCard(t, repo, "fix thing", work.AddOptions{})
	tagged := func(session, id, path, card string) hub.Pane {
		p := claudePane(session, id, "busy")
		p.Path, p.Card = path, card
		return p
	}
	tm := &fakeTmux{panes: []hub.Pane{
		tagged("mine", "%1", repo, slug),
		tagged("elsewhere", "%2", other, slug),
		tagged("untagged", "%3", repo, ""),
	}}
	snap, err := Snap(tm, repo)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := snap.Tagged["%1"]; !ok || len(snap.Tagged) != 1 {
		t.Errorf("Tagged = %+v", snap.Tagged)
	}
	if want := map[string]bool{"%1": true, "%3": true}; !reflect.DeepEqual(snap.Live, want) {
		t.Errorf("Live = %+v", snap.Live)
	}
	if snap.Stages[slug] != work.StageInbox {
		t.Errorf("Stages = %+v", snap.Stages)
	}
}

// Snap runs every second, so it must not read a step per tagged pane.
func TestSnapReadsNoSteps(t *testing.T) {
	repo := newRepo(t)
	slug := addCard(t, repo, "fix thing", work.AddOptions{})
	p := claudePane("mine", "%1", "busy")
	p.Path, p.Card = repo, slug
	tm := &fakeTmux{panes: []hub.Pane{p}, optErr: errors.New("step read")}
	snap, err := Snap(tm, repo)
	if err != nil {
		t.Fatal(err)
	}
	if s := snap.Tagged["%1"]; s.Step != "" || s.Card != slug {
		t.Errorf("Tagged = %+v", snap.Tagged)
	}
	if tm.optReads != 0 {
		t.Errorf("PaneOption called %d times", tm.optReads)
	}
}

func TestWatchReturnsFirstChange(t *testing.T) {
	snaps := []Snapshot{snapOf(work.StagePlanned, ""), snapOf(work.StagePlanned, ""), snapOf(work.StageImplementing, "")}
	i, sleeps := 0, 0
	got, err := Watch(
		func() (Snapshot, error) { s := snaps[i]; i++; return s, nil },
		func(time.Duration) { sleeps++ },
		time.Now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"stage alpha planned implementing"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if sleeps != 2 {
		t.Errorf("sleeps = %d, want 2", sleeps)
	}
}

func watchSeq(t *testing.T, snaps ...Snapshot) []string {
	t.Helper()
	i := 0
	got, err := Watch(
		func() (Snapshot, error) {
			if i == len(snaps) {
				t.Fatalf("polled past the last snapshot")
			}
			s := snaps[i]
			i++
			return s, nil
		},
		func(time.Duration) {}, time.Now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// idle in base, busy next poll, idle the poll after: a finished turn the
// base snapshot alone cannot see.
func TestWatchIdleAfterBusy(t *testing.T) {
	got := watchSeq(t,
		snapOf(work.StagePlanned, "idle"),
		snapOf(work.StagePlanned, "busy"),
		snapOf(work.StagePlanned, "idle"))
	if want := []string{"idle sprocket-v2-alpha alpha"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A pane tagged after base is tracked from its first sighting: appearing
// says nothing, going idle afterwards does.
func TestWatchTracksPaneTaggedAfterBase(t *testing.T) {
	got := watchSeq(t,
		snapOf(work.StagePlanned, ""),
		snapOf(work.StagePlanned, "busy"),
		snapOf(work.StagePlanned, "idle"))
	if want := []string{"idle sprocket-v2-alpha alpha"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestWatchEndedWhenPaneGone(t *testing.T) {
	got := watchSeq(t,
		snapOf(work.StagePlanned, "busy"),
		snapOf(work.StagePlanned, "busy"),
		snapOf(work.StagePlanned, ""))
	if want := []string{"ended sprocket-v2-alpha alpha"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestWatchTimeout(t *testing.T) {
	clock := launchNow
	got, err := Watch(
		func() (Snapshot, error) { return snapOf(work.StagePlanned, "busy"), nil },
		func(d time.Duration) { clock = clock.Add(d) },
		func() time.Time { return clock },
		5*time.Second)
	if err != nil || !reflect.DeepEqual(got, []string{"timeout"}) {
		t.Errorf("got %v, %v", got, err)
	}
}
