package work

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestApproveMarksPlannedCard(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha", "spec.md", "plan.md")
	if c, _ := Get(repo, "alpha"); c.Approved {
		t.Fatal("approved before Approve")
	}
	if err := Approve(repo, "alpha"); err != nil {
		t.Fatal(err)
	}
	c, err := Get(repo, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if !c.Approved || c.Stage != StagePlanned {
		t.Fatalf("got %+v", c)
	}
}

// Only a plan can be approved: an approval on a card with none would sit
// there and release whatever plan is written later, unread.
func TestApproveRefusesUnplanned(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha", "spec.md")
	if err := Approve(repo, "alpha"); err == nil {
		t.Fatal("approved a card with no plan")
	}
	if c, _ := Get(repo, "alpha"); c.Approved {
		t.Fatal("card reads approved")
	}
}

// A plan edited after its approval is not the plan that was approved.
func TestApprovalLapsesWhenPlanChanges(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha", "spec.md", "plan.md")
	if err := Approve(repo, "alpha"); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(Root(repo), "alpha", "plan.md"), later, later); err != nil {
		t.Fatal(err)
	}
	if c, _ := Get(repo, "alpha"); c.Approved {
		t.Fatal("still approved after the plan changed")
	}
}

func TestPlanFiles(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha", "spec.md")
	writeFile(t, filepath.Join(Root(repo), "alpha", "plan.md"), "# Plan\r\n\r\n"+
		"### Task 1: valve\n\n**Files:**\n- Create: `internal/valve/valve.go`\n"+
		"- Modify: `cmd/sprocket/main.go:123-145`\n- Test: `internal/valve/valve_test.go`\n\n"+
		"**Covering tests:** `go test ./internal/valve`\n\n- [ ] Step 1: `not/a/file.go`\n\n"+
		"### Task 2: wiring\n\n**Files:**\n- Modify: `cmd/sprocket/main.go`\n- Modify: docs/guide.md\n")
	got, err := PlanFiles(repo, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"internal/valve/valve.go", "cmd/sprocket/main.go", "internal/valve/valve_test.go", "docs/guide.md"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPlanFilesNoPlan(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "alpha", "spec.md")
	if got, err := PlanFiles(repo, "alpha"); err != nil || len(got) != 0 {
		t.Fatalf("got %q, %v", got, err)
	}
}
