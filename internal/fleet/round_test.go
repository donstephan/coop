package fleet

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"coop/internal/agent"
)

func writeRound(t *testing.T, repo, text string) {
	t.Helper()
	dir := filepath.Join(repo, ".coop", "commander")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "round.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseRound(t *testing.T) {
	r := ParseRound("limit: 2\n1. alpha sdd\n2. beta plan\n3. gamma brainstorm\n")
	want := Round{Limit: 2, Entries: []Entry{{Slug: "alpha", Step: "sdd"}, {Slug: "beta", Step: "plan"}, {Slug: "gamma", Step: "brainstorm"}}}
	if !reflect.DeepEqual(r, want) {
		t.Fatalf("got %+v", r)
	}
}

func TestParseRoundLenient(t *testing.T) {
	r := ParseRound("# Round\r\n\r\n- alpha sdd  \r\n2) beta plan\r\n* gamma brainstorm\r\ndelta sdd\r\n")
	if r.Limit != 3 {
		t.Errorf("limit %d, want default 3", r.Limit)
	}
	if got := []Entry{{Slug: "alpha", Step: "sdd"}, {Slug: "beta", Step: "plan"}, {Slug: "gamma", Step: "brainstorm"}, {Slug: "delta", Step: "sdd"}}; !reflect.DeepEqual(r.Entries, got) {
		t.Errorf("entries %+v", r.Entries)
	}
	if !reflect.DeepEqual(r.Unreadable, []string{"# Round"}) {
		t.Errorf("unreadable %q", r.Unreadable)
	}
}

func TestParseRoundBadLines(t *testing.T) {
	r := ParseRound("limit: 0\nalpha deploy\n../x sdd\nalpha\nlimit: many\nbeta sdd extra\n")
	if r.Limit != 3 || len(r.Entries) != 0 || len(r.Unreadable) != 4 {
		t.Fatalf("got %+v", r) // the two limit lines are not entries and not unreadable; the other four are unreadable
	}
}

func TestParseRoundDuplicateSlug(t *testing.T) {
	r := ParseRound("1. alpha plan\n2. beta sdd\n3. alpha sdd\n")
	if want := []Entry{{Slug: "alpha", Step: "plan"}, {Slug: "beta", Step: "sdd"}}; !reflect.DeepEqual(r.Entries, want) {
		t.Fatalf("got %+v", r.Entries)
	}
}

func TestReadRoundAbsentCreatesNothing(t *testing.T) {
	repo := t.TempDir()
	if _, ok := ReadRound(repo); ok {
		t.Fatal("ok with no round.md")
	}
	if _, err := os.Stat(filepath.Join(repo, ".coop")); !os.IsNotExist(err) {
		t.Fatalf(".coop was created: %v", err)
	}
}

func TestReadRoundEmptyIsARound(t *testing.T) {
	repo := t.TempDir()
	writeRound(t, repo, "")
	if r, ok := ReadRound(repo); !ok || r.Limit != 3 || len(r.Entries) != 0 {
		t.Fatalf("got %+v %v", r, ok)
	}
}

func TestParseRoundLimitForms(t *testing.T) {
	for _, in := range []string{"Limit: 2\n", "- limit: 2\n", "LIMIT:2\n", "* Limit: 2\n"} {
		r := ParseRound(in + "alpha sdd\n")
		if r.Limit != 2 || len(r.Unreadable) != 0 || len(r.Entries) != 1 {
			t.Errorf("%q: got %+v", in, r)
		}
	}
}

func TestParseRoundAgent(t *testing.T) {
	r := ParseRound("alpha sdd codex\nbeta plan Codex\ngamma plan claude\ndelta plan\nepsilon sdd extra\n")
	want := []Entry{
		{Slug: "alpha", Step: "sdd", Agent: agent.Codex},
		{Slug: "beta", Step: "plan", Agent: agent.Codex},
		{Slug: "gamma", Step: "plan", Agent: agent.Claude},
		{Slug: "delta", Step: "plan"},
	}
	if !reflect.DeepEqual(r.Entries, want) {
		t.Errorf("entries %+v", r.Entries)
	}
	if len(r.Unreadable) != 1 || r.Unreadable[0] != "epsilon sdd extra" {
		t.Errorf("unreadable %q", r.Unreadable)
	}
}
