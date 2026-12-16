package work

import (
	"path/filepath"
	"reflect"
	"testing"
)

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
