package fleet

import (
	"errors"
	"testing"

	"coop/internal/hub"
	"coop/internal/work"
)

func TestPrompt(t *testing.T) {
	for stage, want := range map[work.Stage]string{
		work.StageInbox:        "/coop:brainstorm alpha",
		work.StageSpecced:      "/coop:plan alpha",
		work.StagePlanned:      "/coop:sdd alpha",
		work.StageImplementing: "/coop:sdd alpha",
		work.StageReview:       "",
		work.StageDone:         "",
	} {
		if got := Prompt(stage, "alpha"); got != want {
			t.Errorf("Prompt(%s) = %q, want %q", stage, got, want)
		}
	}
}

func TestStepOf(t *testing.T) {
	for stage, want := range map[work.Stage]string{
		work.StageInbox:        "brainstorm",
		work.StageSpecced:      "plan",
		work.StagePlanned:      "sdd",
		work.StageImplementing: "sdd",
		work.StageReview:       "",
		work.StageDone:         "",
	} {
		if got := StepOf(stage); got != want {
			t.Errorf("StepOf(%s) = %q, want %q", stage, got, want)
		}
	}
}

func TestSessionName(t *testing.T) {
	const repo, slug = "/home/user/sprocket-v2", "2026-01-02-fix-tabs"
	if got := SessionName(nil, repo, slug); got != "sprocket-v2-fix-tabs" {
		t.Errorf("got %q", got)
	}
	existing := []string{"sprocket-v2-fix-tabs"}
	want := hub.UniqueSessionName(existing, "sprocket-v2-fix-tabs")
	if got := SessionName(existing, repo, slug); got != want || got == "sprocket-v2-fix-tabs" {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestStartTagsCard(t *testing.T) {
	f := &fakeTmux{}
	tagged, err := Start(f, "sprocket-v2-fix", "/home/user/sprocket-v2", "claude", "2026-01-02-fix", "plan", 0, 0)
	if err != nil || !tagged {
		t.Fatalf("Start = %v, %v", tagged, err)
	}
	id, err := f.ActivePane("sprocket-v2-fix")
	if err != nil {
		t.Fatal(err)
	}
	if got := f.opts[id+"/"+hub.CardMarker]; got != "2026-01-02-fix" {
		t.Errorf("card option = %q", got)
	}
	if got := f.opts[id+"/"+StepMarker]; got != "plan" {
		t.Errorf("step option = %q", got)
	}
}

func TestStartNoCardNoTag(t *testing.T) {
	f := &fakeTmux{}
	tagged, err := Start(f, "sprocket-v2-fix", "/home/user/sprocket-v2", "claude", "", "plan", 0, 0)
	if err != nil || tagged {
		t.Fatalf("Start = %v, %v", tagged, err)
	}
	if len(f.opts) != 0 {
		t.Errorf("options set: %v", f.opts)
	}
}

func TestStartTagFailureIsNotAnError(t *testing.T) {
	f := &fakeTmux{setErr: errors.New("boom")}
	tagged, err := Start(f, "sprocket-v2-fix", "/home/user/sprocket-v2", "claude", "2026-01-02-fix", "plan", 0, 0)
	if err != nil || tagged {
		t.Errorf("Start = %v, %v, want false, nil", tagged, err)
	}
}
