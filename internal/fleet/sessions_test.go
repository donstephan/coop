package fleet

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"coop/internal/hub"
)

func claudePane(session, id, status string) hub.Pane {
	return hub.Pane{Session: session, ID: id, Claude: &hub.ClaudeState{Status: status}}
}

// inRepo is p with its session path set to repo.
func inRepo(p hub.Pane, repo string) hub.Pane {
	p.Path = repo
	return p
}

func TestSessionsSkipsHub(t *testing.T) {
	repo := newRepo(t)
	tm := &fakeTmux{panes: []hub.Pane{
		{Session: "roost", ID: "%0", Hub: true, Path: repo},
		inRepo(claudePane("alpha", "%1", "idle"), repo),
	}}
	got, err := Sessions(tm, repo)
	if err != nil || len(got) != 1 || got[0].Name != "alpha" {
		t.Fatalf("Sessions = %+v, %v", got, err)
	}
}

// Only panes whose session path is in repo are listed.
func TestSessionsFiltersRepo(t *testing.T) {
	repo, other := newRepo(t), newRepo(t)
	sub := filepath.Join(repo, "internal")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	tm := &fakeTmux{panes: []hub.Pane{
		inRepo(claudePane("mine", "%1", "idle"), repo),
		inRepo(claudePane("elsewhere", "%2", "idle"), other),
		inRepo(claudePane("below", "%3", "idle"), sub),
		inRepo(claudePane("nowhere", "%4", "idle"), t.TempDir()),
	}}
	got, err := Sessions(tm, repo)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range got {
		names = append(names, s.Name)
	}
	if want := []string{"mine", "below"}; !reflect.DeepEqual(names, want) {
		t.Errorf("names = %v, want %v", names, want)
	}
}

func TestSessionsStatus(t *testing.T) {
	repo := newRepo(t)
	tm := &fakeTmux{panes: []hub.Pane{
		inRepo(claudePane("a", "%1", "busy"), repo),
		inRepo(claudePane("b", "%2", "waiting"), repo),
		inRepo(claudePane("c", "%3", "idle"), repo),
	}}
	got, _ := Sessions(tm, repo)
	want := []string{"busy", "waiting", "idle"}
	for i, w := range want {
		if got[i].Status != w {
			t.Errorf("session %d status = %q, want %q", i, got[i].Status, w)
		}
	}
}

func TestSessionsStep(t *testing.T) {
	repo := newRepo(t)
	tagged := inRepo(claudePane("a", "%1", "idle"), repo)
	tagged.Card = "2026-01-02-fix"
	untagged := inRepo(claudePane("b", "%2", "idle"), repo)
	tm := &fakeTmux{panes: []hub.Pane{tagged, untagged}, opts: map[string]string{
		"%1/" + StepMarker: "plan",
		"%2/" + StepMarker: "sdd", // no card: never read
	}}
	got, err := Sessions(tm, repo)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Step != "plan" || got[1].Step != "" {
		t.Errorf("steps = %q, %q", got[0].Step, got[1].Step)
	}
}

func TestFormatSession(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	s := Session{Name: "sprocket-v2-fix", Card: "2026-01-02-fix", Step: "sdd", Status: "busy", Since: now.Add(-12 * time.Minute)}
	if got, want := FormatSession(s, now), "sprocket-v2-fix\t2026-01-02-fix\tsdd\tbusy\t12m"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	s.Card, s.Step = "", ""
	if got, want := FormatSession(s, now), "sprocket-v2-fix\t-\t-\tbusy\t12m"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	s.Since = now.Add(-3*time.Hour - 5*time.Minute)
	if got, want := FormatSession(s, now), "sprocket-v2-fix\t-\t-\tbusy\t3h"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
