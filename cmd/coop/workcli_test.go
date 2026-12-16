package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"coop/internal/fleet"
	"coop/internal/hub"
	"coop/internal/work"
)

func workClock() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }

func newWorkRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git", "HEAD"), 0o755); err != nil {
		t.Fatal(err)
	}
	return repo
}

func runWork(t *testing.T, cwd string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := runWorkCLI(append([]string{"work"}, args...), cwd, workClock, &out, &errb)
	return code, out.String(), errb.String()
}

func mustWork(t *testing.T, cwd string, args ...string) string {
	t.Helper()
	code, out, errs := runWork(t, cwd, args...)
	if code != 0 {
		t.Fatalf("work %v: exit %d, stderr %q", args, code, errs)
	}
	return out
}

func TestIsWorkCmd(t *testing.T) {
	for _, c := range []struct {
		args []string
		want bool
	}{{[]string{"work"}, true}, {[]string{"work", "ls"}, true}, {nil, false}, {[]string{"tools"}, false}} {
		if got := isWorkCmd(c.args); got != c.want {
			t.Errorf("isWorkCmd(%v) = %v", c.args, got)
		}
	}
}

func TestWorkCLIAddAndLs(t *testing.T) {
	repo := newWorkRepo(t)
	first := "2026-12-01-footer-stale"
	if got := mustWork(t, repo, "add", "Footer stale"); got != first+"\n" {
		t.Fatalf("add stdout = %q", got)
	}
	mustWork(t, repo, "add", "--after", first, "revisit gh shim")
	mustWork(t, repo, "add", "third", "--from", first)

	want := "inbox         2026-12-01-footer-stale  Footer stale\n" +
		"inbox         2026-12-01-third  third  [from 2026-12-01-footer-stale]\n" +
		"waiting       2026-12-01-revisit-gh-shim  revisit gh shim  [after 2026-12-01-footer-stale]\n"
	if got := mustWork(t, repo, "ls"); got != want {
		t.Fatalf("ls =\n%q\nwant\n%q", got, want)
	}

	var cards []work.Card
	if err := json.Unmarshal([]byte(mustWork(t, repo, "ls", "--json")), &cards); err != nil {
		t.Fatal(err)
	}
	if len(cards) != 3 || cards[0].Slug != first || cards[1].Slug != "2026-12-01-third" || cards[2].Slug != "2026-12-01-revisit-gh-shim" {
		t.Fatalf("json order = %+v", cards)
	}
}

func TestWorkCLILsWaitingOnlyInInbox(t *testing.T) {
	repo := newWorkRepo(t)
	first := strings.TrimSpace(mustWork(t, repo, "add", "Footer stale"))
	second := strings.TrimSpace(mustWork(t, repo, "add", "--after", first, "revisit gh shim"))
	third := strings.TrimSpace(mustWork(t, repo, "add", "--after", first, "third"))
	if err := os.WriteFile(filepath.Join(repo, ".coop", "work", second, "plan.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".coop", "work", third, "done.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	want := "planned       " + second + "  revisit gh shim  [after " + first + "]\n" +
		"inbox         " + first + "  Footer stale\n" +
		"done          " + third + "  third\n"
	if got := mustWork(t, repo, "ls", "--all"); got != want {
		t.Fatalf("ls --all =\n%q\nwant\n%q", got, want)
	}
}

func TestWorkCLILsEmptyJSON(t *testing.T) {
	repo := newWorkRepo(t)
	if got := strings.TrimSpace(mustWork(t, repo, "ls", "--json")); got != "[]" {
		t.Fatalf("empty json = %q", got)
	}
	if got := mustWork(t, repo, "ls"); got != "" {
		t.Fatalf("empty ls = %q", got)
	}
}

func TestWorkCLIDoneHidesAndUnblocks(t *testing.T) {
	repo := newWorkRepo(t)
	first := strings.TrimSpace(mustWork(t, repo, "add", "Footer stale"))
	mustWork(t, repo, "add", "--after", first, "revisit gh shim")

	if got := mustWork(t, repo, "done", first, "--reason", "shipped"); got != "" {
		t.Fatalf("done stdout = %q", got)
	}
	ls := mustWork(t, repo, "ls")
	if strings.Contains(ls, "Footer stale") {
		t.Fatalf("done card still listed:\n%s", ls)
	}
	if !strings.HasPrefix(ls, "inbox         2026-12-01-revisit-gh-shim") {
		t.Fatalf("after-card not unblocked:\n%s", ls)
	}
	all := mustWork(t, repo, "ls", "--all")
	if !strings.Contains(all, "done          "+first+"  Footer stale") {
		t.Fatalf("ls --all missing done card:\n%s", all)
	}
	if !strings.HasSuffix(all, "\n") || strings.Index(all, "inbox") > strings.Index(all, "done") {
		t.Fatalf("done should sort last:\n%s", all)
	}
}

func TestWorkCLIRm(t *testing.T) {
	repo := newWorkRepo(t)
	first := strings.TrimSpace(mustWork(t, repo, "add", "Footer stale"))
	second := strings.TrimSpace(mustWork(t, repo, "add", "--after", first, "revisit gh shim"))
	mustWork(t, repo, "ledger", "add", "--files", "a.go", "--slug", first, "did a")

	code, out, errOut := runWork(t, repo, "rm", first)
	if code != 1 || out != "" || !strings.Contains(errOut, "--force") {
		t.Fatalf("held rm: code=%d out=%q err=%q", code, out, errOut)
	}
	if got := mustWork(t, repo, "rm", "--force", first); got != "unblocked: "+second+"\n" {
		t.Fatalf("rm stdout = %q", got)
	}
	if ls := mustWork(t, repo, "ls"); strings.Contains(ls, "Footer stale") {
		t.Fatalf("removed card still listed:\n%s", ls)
	}
	if code, _, _ := runWork(t, repo, "rm"); code != 2 {
		t.Fatalf("bare rm: code=%d", code)
	}
}

func TestWorkCLIPaths(t *testing.T) {
	repo := newWorkRepo(t)
	slug := strings.TrimSpace(mustWork(t, repo, "add", "Footer stale"))
	card := filepath.Join(repo, ".coop", "work", slug)

	if got := mustWork(t, repo, "path", slug); got != card+"\n" {
		t.Fatalf("path = %q", got)
	}
	if got := mustWork(t, repo, "run", slug); got != filepath.Join(card, "run")+"\n" {
		t.Fatalf("run = %q", got)
	}
	if b, err := os.ReadFile(filepath.Join(card, "run", ".gitignore")); err != nil || string(b) != "*\n" {
		t.Fatalf("run/.gitignore = %q, %v", b, err)
	}
	if got := mustWork(t, repo, "ledger"); got != filepath.Join(repo, ".coop", "ledger")+"\n" {
		t.Fatalf("ledger = %q", got)
	}

	code, out, errs := runWork(t, repo, "path", "nope")
	if code != 1 || out != "" || !strings.Contains(errs, "coop work:") {
		t.Fatalf("path nope = %d %q %q", code, out, errs)
	}
}

func TestWorkCLIClaims(t *testing.T) {
	repo := newWorkRepo(t)
	if got := mustWork(t, repo, "claims"); got != "" {
		t.Fatalf("no claims = %q", got)
	}
	slug := strings.TrimSpace(mustWork(t, repo, "add", "Footer stale"))
	runDir := strings.TrimSpace(mustWork(t, repo, "run", slug))
	runMD := filepath.Join(runDir, "run.md")
	if err := os.WriteFile(runMD, []byte("# run\n\n## Manifest\n- a.go\n- `b.go`\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(runMD)
	if err != nil {
		t.Fatal(err)
	}
	want := slug + "  " + info.ModTime().Format("2006-01-02") + "\n  a.go\n  b.go\n"
	if got := mustWork(t, repo, "claims"); got != want {
		t.Fatalf("claims = %q, want %q", got, want)
	}
}

func TestWorkCLIRepoResolution(t *testing.T) {
	repo := newWorkRepo(t)
	deep := filepath.Join(repo, "internal", "deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	slug := strings.TrimSpace(mustWork(t, deep, "add", "Footer stale"))
	if _, err := os.Stat(filepath.Join(repo, ".coop", "work", slug, "task.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(deep, ".coop")); err == nil {
		t.Fatal(".coop created in the subdirectory")
	}

	bare := t.TempDir()
	if _, err := work.RepoRoot(bare); err == nil {
		t.Skip("temp dir is inside a repo")
	}
	code, _, errs := runWork(t, bare, "add", "x")
	if code != 1 || !strings.Contains(errs, "coop work:") {
		t.Fatalf("outside repo = %d %q", code, errs)
	}
	if _, err := os.Stat(filepath.Join(bare, ".coop")); err == nil {
		t.Fatal(".coop created outside any repo")
	}
}

func TestWorkCLIUsage(t *testing.T) {
	repo := newWorkRepo(t)
	for _, args := range [][]string{
		{}, {"frob"}, {"add"}, {"add", "a", "b"}, {"path"}, {"done"},
		{"add", "a", "--bogus"}, {"add", "a", "--after"},
	} {
		code, out, errs := runWork(t, repo, args...)
		if code != 2 || out != "" || !strings.Contains(errs, "usage:") {
			t.Errorf("work %v = %d %q %q", args, code, out, errs)
		}
	}
}

// A traversal in --slug is an error, not a slug quietly cleaned into
// something else, and it fails before the store exists.
func TestWorkCLIAddRejectsBadSlug(t *testing.T) {
	for _, slug := range []string{"../y", ""} {
		repo := newWorkRepo(t)
		code, out, errs := runWork(t, repo, "add", "x", "--slug", slug)
		if code != 1 || out != "" || !strings.Contains(errs, "coop work:") {
			t.Errorf("--slug %q = %d %q %q", slug, code, out, errs)
		}
		if _, err := os.Stat(filepath.Join(repo, ".coop")); !os.IsNotExist(err) {
			t.Errorf("--slug %q: .coop exists after a rejected add: %v", slug, err)
		}
	}
}

func TestWorkCLILedger(t *testing.T) {
	repo := newWorkRepo(t)
	slug := strings.TrimSpace(mustWork(t, repo, "add", "Footer stale"))

	line1 := "- 2026-12-01 09:00 | a.go, b.go | Fix the footer | " + slug
	if got := mustWork(t, repo, "ledger", "add", "--files", "a.go, b.go", "--slug", slug, "Fix the footer"); got != line1+"\n" {
		t.Fatalf("ledger add = %q", got)
	}
	line2 := "- 2026-12-01 09:00 | c.go | Tidy up"
	mustWork(t, repo, "ledger", "add", "Tidy up", "--files=c.go")

	if got := mustWork(t, repo, "ledger", "ls"); got != "1 "+line1+"\n2 "+line2+"\n" {
		t.Fatalf("ledger ls = %q", got)
	}

	got := mustWork(t, repo, "ledger", "close", "--subject", "fixed footer", "1")
	if want := line1 + "\nfinished: " + slug + "\n"; got != want {
		t.Fatalf("ledger close = %q, want %q", got, want)
	}
	if got := mustWork(t, repo, "ledger", "ls"); got != "1 "+line2+"\n" {
		t.Fatalf("ls after close = %q", got)
	}
	closed, err := os.ReadFile(filepath.Join(repo, ".coop", "ledger", "closed.md"))
	if err != nil || string(closed) != line1+"\n  ↳ fixed footer\n" {
		t.Fatalf("closed.md = %q, %v", closed, err)
	}

	for _, args := range [][]string{
		{"ledger", "add", "--files", "/abs.go", "s"},
		{"ledger", "add", "--files", "a.go", "--slug", "2026-12-01-nope", "s"},
		{"ledger", "close", "--subject", "s", "9"},
	} {
		if code, out, errs := runWork(t, repo, args...); code != 1 || out != "" || !strings.Contains(errs, "coop work:") {
			t.Errorf("work %v = %d %q %q", args, code, out, errs)
		}
	}
}

func TestWorkCLILedgerUsage(t *testing.T) {
	repo := newWorkRepo(t)
	for _, args := range [][]string{
		{"ledger", "frob"}, {"ledger", "ls", "x"}, {"ledger", "--subject", "s"},
		{"ledger", "add", "s"}, {"ledger", "add", "--files", "a.go"},
		{"ledger", "add", "--files", "a.go", "s", "t"}, {"ledger", "add", "--subject", "x", "--files", "a.go", "s"},
		{"ledger", "close", "1"}, {"ledger", "close", "--subject", "s"},
		{"ledger", "close", "--subject", "s", "one"},
	} {
		code, out, errs := runWork(t, repo, args...)
		if code != 2 || out != "" || !strings.Contains(errs, "usage:") {
			t.Errorf("work %v = %d %q %q", args, code, out, errs)
		}
	}
}

func TestWorkCLIParkAndUnpark(t *testing.T) {
	repo := newWorkRepo(t)
	first := strings.TrimSpace(mustWork(t, repo, "add", "Sqlite export"))
	second := strings.TrimSpace(mustWork(t, repo, "add", "Footer stale"))

	if got := mustWork(t, repo, "park", first, "--reason", "after the release"); got != "" {
		t.Fatalf("park stdout = %q", got)
	}
	ls := mustWork(t, repo, "ls")
	if strings.Contains(ls, "Sqlite export") || !strings.Contains(ls, "Footer stale") {
		t.Fatalf("ls should hide only the parked card:\n%s", ls)
	}
	mustWork(t, repo, "done", second)
	all := mustWork(t, repo, "ls", "--all")
	want := "inbox         " + first + "  Sqlite export  [parked since 2026-12-01]\n" +
		"done          " + second + "  Footer stale\n"
	if all != want {
		t.Fatalf("ls --all:\n%s\nwant:\n%s", all, want)
	}

	if got := mustWork(t, repo, "unpark", first); got != "" {
		t.Fatalf("unpark stdout = %q", got)
	}
	if ls := mustWork(t, repo, "ls"); !strings.Contains(ls, "Sqlite export") {
		t.Fatalf("unparked card not listed:\n%s", ls)
	}

	if code, _, errs := runWork(t, repo, "park", "2026-12-01-nope"); code != 1 || !strings.Contains(errs, "coop work:") {
		t.Fatalf("park missing: exit %d, %q", code, errs)
	}
	for _, args := range [][]string{{"park"}, {"unpark"}, {"park", "a", "b"}, {"unpark", first, "--reason", "x"}} {
		if code, _, _ := runWork(t, repo, args...); code != 2 {
			t.Errorf("%v: exit %d, want usage", args, code)
		}
	}
}

// Parked sorts after every open card and before done ones.
func TestWorkCLILsParkedOrder(t *testing.T) {
	repo := newWorkRepo(t)
	a := strings.TrimSpace(mustWork(t, repo, "add", "alpha"))
	b := strings.TrimSpace(mustWork(t, repo, "add", "beta"))
	c := strings.TrimSpace(mustWork(t, repo, "add", "gamma"))
	mustWork(t, repo, "park", a)
	mustWork(t, repo, "done", c)
	all := mustWork(t, repo, "ls", "--all")
	ia, ib, ic := strings.Index(all, a), strings.Index(all, b), strings.Index(all, c)
	if !(ib < ia && ia < ic) {
		t.Fatalf("order wrong:\n%s", all)
	}
}

type fleetFake struct {
	panes   []hub.Pane
	created []string
	opts    map[string]string
	listErr error
}

func (f *fleetFake) ListSessions() ([]hub.Pane, error) { return f.panes, f.listErr }
func (f *fleetFake) NewSession(name, dir, cmd string, width, height int) error {
	f.created = append(f.created, name)
	return nil
}
func (f *fleetFake) ActivePane(session string) (string, error) { return "%99", nil }
func (f *fleetFake) SetPaneOption(pane, name, value string) error {
	if f.opts == nil {
		f.opts = map[string]string{}
	}
	f.opts[pane+"/"+name] = value
	return nil
}
func (f *fleetFake) UnsetPaneOption(pane, name string) error { return nil }

// useFleet installs fake as the tmux behind the fleet verbs and restores the
// real seams afterwards.
func useFleet(t *testing.T, fake *fleetFake) {
	t.Helper()
	oldTmux := fleetTmux
	t.Cleanup(func() { fleetTmux = oldTmux })
	fleetTmux = func() fleet.Tmux { return fake }
}

func plannedWorkCard(t *testing.T, repo string) string {
	t.Helper()
	slug := strings.TrimSpace(mustWork(t, repo, "add", "Sprocket valve"))
	dir := strings.TrimSpace(mustWork(t, repo, "path", slug))
	for _, f := range []string{"spec.md", "plan.md"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return slug
}

func TestWorkCLIFinishedMarksOwnPane(t *testing.T) {
	fake := &fleetFake{}
	useFleet(t, fake)
	t.Setenv("TMUX_PANE", "%7")
	// No repo needed: the mark is on the session, not on a card.
	mustWork(t, t.TempDir(), "finished")
	if got := fake.opts["%7/"+hub.FinishedMarker]; got != "1" {
		t.Fatalf("opts = %v, want %s=1 on %%7", fake.opts, hub.FinishedMarker)
	}
}

func TestWorkCLIFinishedOutsideTmux(t *testing.T) {
	fake := &fleetFake{}
	useFleet(t, fake)
	t.Setenv("TMUX_PANE", "")
	code, _, errs := runWork(t, t.TempDir(), "finished")
	if code != 1 || !strings.Contains(errs, "TMUX_PANE") {
		t.Fatalf("exit %d, stderr %q", code, errs)
	}
	if len(fake.opts) != 0 {
		t.Errorf("wrote %v", fake.opts)
	}
}

func TestWorkCLIFinishedArity(t *testing.T) {
	useFleet(t, &fleetFake{})
	t.Setenv("TMUX_PANE", "%7")
	if code, _, _ := runWork(t, t.TempDir(), "finished", "extra"); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}

func TestWorkCLISandboxedVerbsAsk(t *testing.T) {
	old := codexSandboxed
	t.Cleanup(func() { codexSandboxed = old })

	repo := newWorkRepo(t)
	slug := strings.TrimSpace(mustWork(t, repo, "add", "Footer stale"))

	codexSandboxed = func() bool { return true }
	for _, args := range [][]string{{"done", slug}, {"rm", slug}, {"park", slug}} {
		code, out, errOut := runWork(t, repo, args...)
		want := "coop work: " + args[0] + " asks your partner first: run it again with escalated permissions\n"
		if code != 1 || out != "" || errOut != want {
			t.Fatalf("%v: code=%d out=%q err=%q", args, code, out, errOut)
		}
	}
	ls := mustWork(t, repo, "ls")
	if !strings.Contains(ls, "Footer stale") || strings.Contains(ls, "parked") {
		t.Fatalf("a refused verb changed the card:\n%s", ls)
	}
	mustWork(t, repo, "add", "Another")

	codexSandboxed = func() bool { return false }
	mustWork(t, repo, "park", slug)
	mustWork(t, repo, "unpark", slug)
	mustWork(t, repo, "done", slug)
	other := strings.TrimSpace(mustWork(t, repo, "add", "Third"))
	mustWork(t, repo, "rm", other)
}

func TestWorkCLINote(t *testing.T) {
	repo := newWorkRepo(t)
	slug := strings.TrimSpace(mustWork(t, repo, "add", "Footer stale"))

	if got := mustWork(t, repo, "note", slug, "also stale in work mode"); got != "" {
		t.Fatalf("note stdout = %q", got)
	}
	raw, err := os.ReadFile(filepath.Join(repo, ".coop", "work", slug, "task.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "Footer stale\n\nalso stale in work mode\n" {
		t.Fatalf("task.md = %q", raw)
	}

	if code, _, errs := runWork(t, repo, "note", "2026-12-01-nope", "x"); code != 1 || !strings.Contains(errs, "coop work:") {
		t.Fatalf("note missing: exit %d, %q", code, errs)
	}
	for _, args := range [][]string{{"note"}, {"note", slug}, {"note", slug, "a", "b"}} {
		if code, _, _ := runWork(t, repo, args...); code != 2 {
			t.Errorf("%v: exit %d, want usage", args, code)
		}
	}
}

func TestWorkLsShowsTitleAndPriority(t *testing.T) {
	repo := newWorkRepo(t)
	plain := strings.TrimSpace(mustWork(t, repo, "add", "Plain thing"))
	first := strings.TrimSpace(mustWork(t, repo, "add", "Clean the images"))
	if err := work.SetTitle(repo, first, "Toolbox image cleanup"); err != nil {
		t.Fatal(err)
	}
	low := strings.TrimSpace(mustWork(t, repo, "add", "Someday"))
	if err := work.SetPriority(repo, first, "high"); err != nil {
		t.Fatal(err)
	}
	if err := work.SetPriority(repo, low, "low"); err != nil {
		t.Fatal(err)
	}
	want := "inbox         " + first + "  Toolbox image cleanup — Clean the images  [high]\n" +
		"inbox         " + plain + "  Plain thing\n" +
		"inbox         " + low + "  Someday  [low]\n"
	if got := mustWork(t, repo, "ls"); got != want {
		t.Fatalf("ls =\n%q\nwant\n%q", got, want)
	}
	var cards []work.Card
	if err := json.Unmarshal([]byte(mustWork(t, repo, "ls", "--json")), &cards); err != nil {
		t.Fatal(err)
	}
	if cards[0].Priority != "high" || cards[0].Name != "Toolbox image cleanup" {
		t.Fatalf("json = %+v", cards[0])
	}
}

// useTake stubs the take lock's home so a test never writes under a real one.
func useTake(t *testing.T, fake *fleetFake, pane string) {
	t.Helper()
	useFleet(t, fake)
	oldHome := fleetHome
	t.Cleanup(func() { fleetHome = oldHome })
	home := t.TempDir()
	fleetHome = func() string { return home }
	if pane == "" {
		t.Setenv("TMUX_PANE", "")
	} else {
		t.Setenv("TMUX_PANE", pane)
	}
}

func TestWorkNext(t *testing.T) {
	repo := newWorkRepo(t)
	slug := plannedWorkCard(t, repo)
	useTake(t, &fleetFake{}, "")
	out := mustWork(t, repo, "next")
	if !strings.Contains(out, slug) {
		t.Fatalf("next = %q, want it to offer %s", out, slug)
	}
}

func TestWorkTake(t *testing.T) {
	repo := newWorkRepo(t)
	slug := plannedWorkCard(t, repo)
	fake := &fleetFake{panes: []hub.Pane{{Session: "alpha", ID: "%1", Path: repo}}}
	useTake(t, fake, "%1")
	if out := mustWork(t, repo, "take", slug); out != "sdd\n" {
		t.Fatalf("take = %q", out)
	}
	if fake.opts["%1/"+hub.CardMarker] != slug || fake.opts["%1/"+hub.StepMarker] != "sdd" {
		t.Fatalf("opts = %v", fake.opts)
	}
}

func TestWorkTakeRefusals(t *testing.T) {
	repo := newWorkRepo(t)
	slug := plannedWorkCard(t, repo)
	other := &fleetFake{panes: []hub.Pane{
		{Session: "alpha", ID: "%1", Path: repo},
		{Session: "beta", ID: "%2", Path: repo, Card: slug, Claude: &hub.ClaudeState{Status: "busy"}},
	}}
	useTake(t, other, "%1")
	code, out, errs := runWork(t, repo, "take", slug)
	if code != 1 || out != "" || errs != "coop work: "+slug+" is running in beta\n" {
		t.Fatalf("busy: %d %q %q", code, out, errs)
	}

	useTake(t, &fleetFake{}, "")
	code, _, errs = runWork(t, repo, "take", slug)
	if code != 1 || errs != "coop work: this session was not started by coop\n" {
		t.Fatalf("no pane: %d %q", code, errs)
	}
}

// A session that already carries a card with nothing left to run is not
// refused, but must not be handed an empty step to go on with.
func TestWorkTakeCarriedCardWithNoStep(t *testing.T) {
	repo := newWorkRepo(t)
	slug := plannedWorkCard(t, repo)
	dir := strings.TrimSpace(mustWork(t, repo, "path", slug))
	if err := os.WriteFile(filepath.Join(dir, "done.md"), []byte("2026-01-02\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	useTake(t, &fleetFake{panes: []hub.Pane{{Session: "alpha", ID: "%1", Path: repo, Card: slug}}}, "%1")
	code, out, errs := runWork(t, repo, "take", slug)
	if code != 0 || out != "" || errs != "coop work: "+slug+" is done: no step left to run\n" {
		t.Fatalf("carried done card: %d %q %q", code, out, errs)
	}
}

func TestWorkTakeOverlapRefusal(t *testing.T) {
	repo := newWorkRepo(t)
	slug := plannedWorkCard(t, repo)
	dir := strings.TrimSpace(mustWork(t, repo, "path", slug))
	plan := "### Task 1\n\n**Files:**\n- Modify: `valve.go`\n"
	if err := os.WriteFile(filepath.Join(dir, "plan.md"), []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	other := strings.TrimSpace(mustWork(t, repo, "add", "Gasket seal"))
	run := strings.TrimSpace(mustWork(t, repo, "run", other))
	if err := os.WriteFile(filepath.Join(run, "run.md"), []byte("## Manifest\n\nvalve.go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := &fleetFake{panes: []hub.Pane{{Session: "alpha", ID: "%1", Path: repo}}}
	useTake(t, fake, "%1")
	code, out, errs := runWork(t, repo, "take", slug)
	if code != 1 || out != "" || errs != "coop work: "+slug+" overlaps "+other+": valve.go\n" {
		t.Fatalf("overlap: %d %q %q", code, out, errs)
	}
	if len(fake.opts) != 0 {
		t.Fatalf("a refused take tagged the pane: %v", fake.opts)
	}
}

func TestWorkNextWithoutTmux(t *testing.T) {
	repo := newWorkRepo(t)
	slug := plannedWorkCard(t, repo)
	useTake(t, &fleetFake{listErr: errors.New("no server")}, "")
	out := mustWork(t, repo, "next")
	if !strings.Contains(out, "card\t"+slug+"\t") || !strings.HasSuffix(out, "note\tsessions not checked: tmux unreachable\n") {
		t.Fatalf("next = %q", out)
	}
}

// The lock lives under home, never in a repo, and a second taker waits
// for the first to release.
func TestLockTake(t *testing.T) {
	home := t.TempDir()
	release, err := lockTake(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".local", "state", "coop", "take.lock")); err != nil {
		t.Fatalf("lock file: %v", err)
	}
	got := make(chan struct{})
	go func() {
		if r, err := lockTake(home); err == nil {
			r()
		}
		close(got)
	}()
	select {
	case <-got:
		t.Fatal("second lockTake did not wait for the first")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("second lockTake never got the lock after release")
	}
}

func TestWorkPriority(t *testing.T) {
	repo := newWorkRepo(t)
	slug := strings.TrimSpace(mustWork(t, repo, "add", "Footer stale"))
	old := codexSandboxed
	t.Cleanup(func() { codexSandboxed = old })
	codexSandboxed = func() bool { return false }

	mustWork(t, repo, "priority", slug, "high")
	if c, _ := work.Get(repo, slug); c.Priority != "high" {
		t.Fatalf("priority = %q", c.Priority)
	}
	mustWork(t, repo, "priority", slug, "normal")
	if c, _ := work.Get(repo, slug); c.Priority != "" && c.Priority != "normal" {
		t.Fatalf("priority = %q after normal", c.Priority)
	}
	if code, _, _ := runWork(t, repo, "priority", slug, "urgent"); code != 1 {
		t.Errorf("urgent: exit %d, want 1", code)
	}
	for _, args := range [][]string{{"priority", slug}, {"priority", slug, "high", "x"}} {
		if code, _, _ := runWork(t, repo, args...); code != 2 {
			t.Errorf("%v: exit %d, want usage", args, code)
		}
	}
}

func TestWorkPrioritySandboxed(t *testing.T) {
	repo := newWorkRepo(t)
	slug := strings.TrimSpace(mustWork(t, repo, "add", "Footer stale"))
	old := codexSandboxed
	t.Cleanup(func() { codexSandboxed = old })
	codexSandboxed = func() bool { return true }
	code, out, errs := runWork(t, repo, "priority", slug, "high")
	want := "coop work: priority asks your partner first: run it again with escalated permissions\n"
	if code != 1 || out != "" || errs != want {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
	if c, _ := work.Get(repo, slug); c.Priority == "high" {
		t.Fatal("a refused priority changed the card")
	}
}

func TestWorkTitle(t *testing.T) {
	repo := newWorkRepo(t)
	slug := strings.TrimSpace(mustWork(t, repo, "add", "Clean the images"))
	mustWork(t, repo, "title", slug, "Toolbox image cleanup")
	if c, _ := work.Get(repo, slug); c.Name != "Toolbox image cleanup" {
		t.Fatalf("name = %q", c.Name)
	}
	if code, _, _ := runWork(t, repo, "title", slug, strings.Repeat("x", 51)); code != 1 {
		t.Errorf("long title: exit %d, want 1", code)
	}
}

func TestWorkAddTitle(t *testing.T) {
	repo := newWorkRepo(t)
	slug := strings.TrimSpace(mustWork(t, repo, "add", "Clean the images", "--title", "Toolbox image cleanup"))
	if !strings.HasSuffix(slug, "-toolbox-image-cleanup") {
		t.Fatalf("slug = %q", slug)
	}
}

// The commander's verbs are gone: each is an unknown verb, and the usage
// text no longer advertises any of them.
func TestWorkRemovedVerbs(t *testing.T) {
	repo := newWorkRepo(t)
	for _, verb := range []string{"launch", "sessions", "status", "watch", "round", "approve"} {
		code, out, errs := runWork(t, repo, verb, "alpha")
		if code != 2 || out != "" || !strings.Contains(errs, "usage:") {
			t.Errorf("work %s = %d %q %q", verb, code, out, errs)
		}
		for _, line := range strings.Split(errs, "\n") {
			for _, w := range strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '|' || r == '<' || r == '>' }) {
				if w == verb {
					t.Errorf("usage still names %s: %q", verb, line)
				}
			}
		}
	}
}
