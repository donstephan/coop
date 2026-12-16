package work

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var hdrNow = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)

func taskText(t *testing.T, repo, slug string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(Root(repo), slug, "task.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestHeaderReadsPriorityAndTitle(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "a")
	mkCard(t, repo, "b")
	writeTask(t, repo, "c", "from: a\nafter: b\npriority: high\ntitle: Toolbox image cleanup\n\nDelete old images\n")
	c, err := Get(repo, "c")
	if err != nil {
		t.Fatal(err)
	}
	if c.From != "a" || c.After != "b" || c.Priority != "high" || c.Name != "Toolbox image cleanup" || c.Title != "Delete old images" {
		t.Fatalf("got %+v", c)
	}
	for name, task := range map[string]string{
		"urgent":  "priority: urgent\n\nx\n",
		"normal":  "priority: normal\n\nx\n",
		"long":    "title: " + strings.Repeat("x", 51) + "\n\nx\n",
		"control": "title: \x1b[31m\n\nx\n",
	} {
		writeTask(t, repo, "d", task)
		c, _ := Get(repo, "d")
		if c.Priority != "" || c.Name != "" || c.Title != "x" {
			t.Errorf("%s: got %+v", name, c)
		}
	}
}

func TestSetPriority(t *testing.T) {
	repo := t.TempDir()
	c, err := Add(repo, "do a thing", AddOptions{}, hdrNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, lvl := range []string{"high", "low"} {
		if err := SetPriority(repo, c.Slug, lvl); err != nil {
			t.Fatal(err)
		}
		got, _ := Get(repo, c.Slug)
		if got.Priority != lvl || got.Title != "do a thing" {
			t.Fatalf("%s: %+v", lvl, got)
		}
	}
	if err := SetPriority(repo, c.Slug, "normal"); err != nil {
		t.Fatal(err)
	}
	if got, _ := Get(repo, c.Slug); got.Priority != "" {
		t.Fatalf("got %+v", got)
	}
	if strings.Contains(taskText(t, repo, c.Slug), "priority:") {
		t.Fatal("priority line remains")
	}
	before := taskText(t, repo, c.Slug)
	if err := SetPriority(repo, c.Slug, "urgent"); err == nil {
		t.Fatal("urgent accepted")
	}
	if taskText(t, repo, c.Slug) != before {
		t.Fatal("file changed")
	}
	if err := Done(repo, []string{c.Slug}, "x", hdrNow); err != nil {
		t.Fatal(err)
	}
	if err := SetPriority(repo, c.Slug, "high"); err == nil {
		t.Fatal("done card accepted")
	}
	if err := SetPriority(repo, "nope", "high"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("got %v", err)
	}
}

func TestSetTitle(t *testing.T) {
	repo := t.TempDir()
	c, _ := Add(repo, "do a thing", AddOptions{}, hdrNow)
	if err := SetTitle(repo, c.Slug, "  First  "); err != nil {
		t.Fatal(err)
	}
	if err := SetTitle(repo, c.Slug, "Second"); err != nil {
		t.Fatal(err)
	}
	if got, _ := Get(repo, c.Slug); got.Name != "Second" {
		t.Fatalf("got %+v", got)
	}
	if n := strings.Count(taskText(t, repo, c.Slug), "title:"); n != 1 {
		t.Fatalf("%d title lines", n)
	}
	before := taskText(t, repo, c.Slug)
	for _, bad := range []string{"", "   ", strings.Repeat("é", 51), "a\nb", "a\tb"} {
		if err := SetTitle(repo, c.Slug, bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if taskText(t, repo, c.Slug) != before {
		t.Fatal("file changed")
	}
	if err := SetTitle(repo, c.Slug, strings.Repeat("é", 50)); err != nil {
		t.Fatalf("50 runes refused: %v", err)
	}
	Done(repo, []string{c.Slug}, "x", hdrNow)
	if err := SetTitle(repo, c.Slug, "Late"); err != nil {
		t.Fatalf("done card refused: %v", err)
	}
}

func TestSetHeaderKeepsOtherFields(t *testing.T) {
	repo := t.TempDir()
	a, _ := Add(repo, "first", AddOptions{}, hdrNow)
	b, _ := Add(repo, "second", AddOptions{}, hdrNow)
	c, err := Add(repo, "third thing\nmore body", AddOptions{From: a.Slug, After: b.Slug}, hdrNow)
	if err != nil {
		t.Fatal(err)
	}
	before := taskText(t, repo, c.Slug)
	body := before[strings.Index(before, "\n\n")+2:]
	if err := SetTitle(repo, c.Slug, "Third"); err != nil {
		t.Fatal(err)
	}
	if err := SetPriority(repo, c.Slug, "high"); err != nil {
		t.Fatal(err)
	}
	got, _ := Get(repo, c.Slug)
	if got.From != a.Slug || got.After != b.Slug || got.Priority != "high" || got.Name != "Third" || got.Title != "third thing" {
		t.Fatalf("got %+v", got)
	}
	want := "from: " + a.Slug + "\nafter: " + b.Slug + "\npriority: high\ntitle: Third\n\n" + body
	if txt := taskText(t, repo, c.Slug); txt != want {
		t.Fatalf("got %q want %q", txt, want)
	}
}

func TestSetHeaderKeepsHeaderLikeText(t *testing.T) {
	repo := t.TempDir()
	c, _ := Add(repo, "after: not a header", AddOptions{}, hdrNow)
	if err := SetTitle(repo, c.Slug, "Named"); err != nil {
		t.Fatal(err)
	}
	got, _ := Get(repo, c.Slug)
	if got.Title != "after: not a header" || got.After != "" {
		t.Fatalf("got %+v", got)
	}
	d, _ := Add(repo, "priority: sneaky", AddOptions{}, hdrNow)
	for _, lvl := range []string{"high", "normal"} {
		if err := SetPriority(repo, d.Slug, lvl); err != nil {
			t.Fatal(err)
		}
		if got, _ := Get(repo, d.Slug); got.Title != "priority: sneaky" || got.Priority != "" && lvl == "normal" {
			t.Fatalf("%s: %+v", lvl, got)
		}
	}
	// The title is set back off too: the text must survive that.
	e, _ := Add(repo, "title: not a name", AddOptions{}, hdrNow)
	SetPriority(repo, e.Slug, "high")
	SetPriority(repo, e.Slug, "normal")
	if got, _ := Get(repo, e.Slug); got.Title != "title: not a name" || got.Name != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestSetHeaderNeedsTaskFile(t *testing.T) {
	repo := t.TempDir()
	mkCard(t, repo, "bare")
	if err := SetPriority(repo, "bare", "high"); err == nil {
		t.Error("SetPriority succeeded")
	}
	if err := SetTitle(repo, "bare", "x"); err == nil {
		t.Error("SetTitle succeeded")
	}
	if _, err := os.Stat(filepath.Join(Root(repo), "bare", "task.md")); err == nil {
		t.Fatal("task.md created")
	}
}

func TestAddTitle(t *testing.T) {
	repo := t.TempDir()
	c, err := Add(repo, "Delete superseded toolbox images automatically", AddOptions{Title: "Toolbox image cleanup"}, hdrNow)
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Toolbox image cleanup" || c.Slug != "2026-12-16-toolbox-image-cleanup" {
		t.Fatalf("got %+v", c)
	}
	c, err = Add(repo, "text", AddOptions{Title: "Some title", Slug: "custom"}, hdrNow)
	if err != nil || c.Slug != "2026-12-16-custom" {
		t.Fatalf("got %+v, %v", c, err)
	}
	before, _ := os.ReadDir(Root(repo))
	if _, err := Add(repo, "text", AddOptions{Title: "a\nb"}, hdrNow); err == nil {
		t.Fatal("bad title accepted")
	}
	after, _ := os.ReadDir(Root(repo))
	if len(before) != len(after) {
		t.Fatal("card directory created")
	}
}
