package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"coop/internal/agent"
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
}

func (f *fleetFake) ListSessions() ([]hub.Pane, error) { return f.panes, nil }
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
	oldTmux, oldOpts, oldSleep, oldAgents := fleetTmux, fleetLaunchOptions, fleetSleep, fleetAgents
	t.Cleanup(func() { fleetTmux, fleetLaunchOptions, fleetSleep, fleetAgents = oldTmux, oldOpts, oldSleep, oldAgents })
	fleetTmux = func() fleet.Tmux { return fake }
	fleetLaunchOptions = func(k agent.Kind) fleet.LaunchOptions { return fleet.LaunchOptions{Agent: k, Cmd: string(k)} }
	fleetAgents = func() agent.Set { return agent.Set{Claude: "claude", Codex: "codex"} }
	fleetSleep = func(time.Duration) {}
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

func TestWorkCLILaunch(t *testing.T) {
	repo := newWorkRepo(t)
	slug := plannedWorkCard(t, repo)
	fake := &fleetFake{}
	useFleet(t, fake)
	out := mustWork(t, repo, "launch", slug)
	if len(fake.created) != 1 || out != fake.created[0]+"\n" {
		t.Fatalf("stdout %q, created %v", out, fake.created)
	}
}

func TestWorkCLILaunchAgent(t *testing.T) {
	both := agent.Set{Claude: "claude", Codex: "codex"}
	cases := []struct {
		name    string
		set     agent.Set
		args    []string
		want    agent.Kind
		code    int
		errs    string
		created bool
	}{
		{"flag codex", both, []string{"--agent", "codex"}, agent.Codex, 0, "", true},
		{"both installed", both, nil, agent.Claude, 0, "", true},
		{"neither installed", agent.Set{}, nil, "", 1, "claude is not on PATH", false},
		{"codex alone", agent.Set{Codex: "codex"}, nil, agent.Codex, 0, "", true},
		{"codex missing", agent.Set{Claude: "claude"}, []string{"--agent", "codex"}, "", 1, "codex is not on PATH", false},
		{"unknown agent", both, []string{"--agent", "gemini"}, "", 2, "usage:", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := newWorkRepo(t)
			slug := plannedWorkCard(t, repo)
			fake := &fleetFake{}
			useFleet(t, fake)
			fleetAgents = func() agent.Set { return c.set }
			var got agent.Kind
			fleetLaunchOptions = func(k agent.Kind) fleet.LaunchOptions {
				got = k
				return fleet.LaunchOptions{Agent: k, Cmd: string(k)}
			}
			code, _, errs := runWork(t, repo, append([]string{"launch", slug}, c.args...)...)
			if code != c.code || !strings.Contains(errs, c.errs) {
				t.Fatalf("exit %d, stderr %q", code, errs)
			}
			if got != c.want || (len(fake.created) == 1) != c.created {
				t.Errorf("agent %q, created %v", got, fake.created)
			}
		})
	}
}

func TestWorkCLILaunchBusy(t *testing.T) {
	repo := newWorkRepo(t)
	slug := plannedWorkCard(t, repo)
	fake := &fleetFake{panes: []hub.Pane{{
		Session: "alpha", ID: "%1", Path: repo, Card: slug,
		Claude: &hub.ClaudeState{Status: "busy"},
	}}}
	useFleet(t, fake)
	code, _, errs := runWork(t, repo, "launch", slug)
	if code != 1 || !strings.Contains(errs, "is running in alpha") {
		t.Fatalf("exit %d, stderr %q", code, errs)
	}
	if len(fake.created) != 0 {
		t.Errorf("NewSession called: %v", fake.created)
	}
}

func TestWorkCLILaunchArity(t *testing.T) {
	repo := newWorkRepo(t)
	useFleet(t, &fleetFake{})
	if code, _, _ := runWork(t, repo, "launch"); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}

func TestWorkCLISessions(t *testing.T) {
	repo := newWorkRepo(t)
	at := workClock().Add(-5 * time.Minute)
	useFleet(t, &fleetFake{panes: []hub.Pane{
		{Session: "roost", ID: "%0", Hub: true, Path: repo},
		{Session: "alpha", ID: "%1", Card: "c1", Step: "plan", Created: at, Path: repo},
		{Session: "beta", ID: "%2", Created: at, Path: repo},
		{Session: "gamma", ID: "%3", Created: at, Path: newWorkRepo(t)},
	}})
	got := mustWork(t, repo, "sessions")
	want := "alpha\tc1\tplan\tidle\t5m\nbeta\t-\t-\tidle\t5m\n"
	if got != want {
		t.Fatalf("sessions = %q, want %q", got, want)
	}
}

func TestWorkCLIWatch(t *testing.T) {
	repo := newWorkRepo(t)
	slug := strings.TrimSpace(mustWork(t, repo, "add", "Sprocket valve"))
	dir := strings.TrimSpace(mustWork(t, repo, "path", slug))
	if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	round := strings.TrimSpace(mustWork(t, repo, "round"))
	if err := os.WriteFile(filepath.Join(round, "round.md"), []byte("1. "+slug+" plan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := &fleetFake{panes: []hub.Pane{{
		Session: "alpha", ID: "%1", Card: slug, Step: "plan", Path: repo,
		Claude: &hub.ClaudeState{Status: "busy"},
	}}}
	useFleet(t, fake)
	fleetSleep = func(time.Duration) {
		if err := os.WriteFile(filepath.Join(dir, "plan.md"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		fake.panes[0].Claude = &hub.ClaudeState{Status: "idle"}
	}
	want := "plan-review " + slug + "\n"
	if got := mustWork(t, repo, "watch"); got != want {
		t.Fatalf("watch = %q, want %q", got, want)
	}
}

func TestWorkCLIWatchNoRound(t *testing.T) {
	repo := newWorkRepo(t)
	useFleet(t, &fleetFake{})
	fleetSleep = func(time.Duration) { t.Fatal("watch polled with no round") }
	code, out, errs := runWork(t, repo, "watch")
	if code != 0 || out != "no round\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
}

// A second watch on a repo exits at once, saying one is running.
func TestWorkCLIWatchRunning(t *testing.T) {
	repo := newWorkRepo(t)
	dir := strings.TrimSpace(mustWork(t, repo, "round"))
	f, err := os.OpenFile(filepath.Join(dir, ".watch.lock"), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	useFleet(t, &fleetFake{})
	fleetSleep = func(time.Duration) { t.Fatal("watch polled while another held the lock") }
	code, out, errs := runWork(t, repo, "watch")
	if code != 0 || out != "running\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
}

func TestWorkCLIWatchBadTimeout(t *testing.T) {
	repo := newWorkRepo(t)
	useFleet(t, &fleetFake{})
	if code, _, _ := runWork(t, repo, "watch", "--timeout", "nope"); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}

func TestWorkCLIRound(t *testing.T) {
	repo := newWorkRepo(t)
	if got, want := mustWork(t, repo, "round"), filepath.Join(repo, ".coop", "commander")+"\n"; got != want {
		t.Fatalf("round = %q, want %q", got, want)
	}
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

func TestWorkCLIStatus(t *testing.T) {
	repo := newWorkRepo(t)
	slug := strings.TrimSpace(mustWork(t, repo, "add", "Sprocket valve"))
	dir := strings.TrimSpace(mustWork(t, repo, "path", slug))
	if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	round := strings.TrimSpace(mustWork(t, repo, "round"))
	if err := os.WriteFile(filepath.Join(round, "round.md"), []byte("limit: 2\n1. "+slug+" plan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	useFleet(t, &fleetFake{})
	want := "round\tlimit 2\tin flight 0\tfree 2\n1\tready\t" + slug + "\tplan\tspecced\n"
	if got := mustWork(t, repo, "status"); got != want {
		t.Fatalf("status = %q, want %q", got, want)
	}
}

func TestWorkCLIStatusNoRound(t *testing.T) {
	repo := newWorkRepo(t)
	useFleet(t, &fleetFake{})
	if got := mustWork(t, repo, "status"); got != "no round\n" {
		t.Fatalf("status = %q", got)
	}
	if _, err := os.Stat(filepath.Join(repo, ".coop", "commander")); !os.IsNotExist(err) {
		t.Fatalf("status created the commander directory: %v", err)
	}
}

func TestWorkCLIStatusArity(t *testing.T) {
	repo := newWorkRepo(t)
	useFleet(t, &fleetFake{})
	if code, _, _ := runWork(t, repo, "status", "x"); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}

func TestWorkCLIApprove(t *testing.T) {
	repo := newWorkRepo(t)
	slug := plannedWorkCard(t, repo)
	mustWork(t, repo, "approve", slug)
	c, err := work.Get(repo, slug)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Approved {
		t.Fatal("card does not read approved")
	}
}

func TestWorkCLIApproveUnplanned(t *testing.T) {
	repo := newWorkRepo(t)
	slug := strings.TrimSpace(mustWork(t, repo, "add", "Sprocket valve"))
	code, _, errs := runWork(t, repo, "approve", slug)
	if code != 1 || !strings.Contains(errs, "only a planned card") {
		t.Fatalf("exit %d, stderr %q", code, errs)
	}
	if code, _, _ := runWork(t, repo, "approve"); code != 2 {
		t.Errorf("bare approve: exit %d, want 2", code)
	}
}

func TestWorkCLILaunchOverlap(t *testing.T) {
	repo := newWorkRepo(t)
	other := plannedWorkCard(t, repo)
	run := strings.TrimSpace(mustWork(t, repo, "run", other))
	if err := os.WriteFile(filepath.Join(run, "run.md"), []byte("## Manifest\n\ncmd/sprocket/main.go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	slug := plannedWorkCard(t, repo)
	dir := strings.TrimSpace(mustWork(t, repo, "path", slug))
	plan := "### Task 1: valve\n\n**Files:**\n- Modify: `cmd/sprocket/main.go:10-20`\n"
	if err := os.WriteFile(filepath.Join(dir, "plan.md"), []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := &fleetFake{}
	useFleet(t, fake)
	code, _, errs := runWork(t, repo, "launch", slug)
	want := "coop work: " + slug + " overlaps " + other + ": cmd/sprocket/main.go\n"
	if code != 1 || errs != want {
		t.Fatalf("exit %d, stderr %q, want %q", code, errs, want)
	}
	if len(fake.created) != 0 {
		t.Errorf("NewSession called: %v", fake.created)
	}
}

// The heartbeat is what recovers a lost watch, so the watch's own timeout
// is long: a short one is a second idle wake doing the same job.
func TestWorkCLIWatchDefaultTimeout(t *testing.T) {
	repo := newWorkRepo(t)
	slug := plannedWorkCard(t, repo)
	round := strings.TrimSpace(mustWork(t, repo, "round"))
	if err := os.WriteFile(filepath.Join(round, "round.md"), []byte("1. "+slug+" sdd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	useFleet(t, &fleetFake{})
	clock, sleeps := workClock(), 0
	fleetSleep = func(time.Duration) { sleeps++; clock = clock.Add(time.Hour) }
	var out, errb bytes.Buffer
	code := runWorkCLI([]string{"work", "watch"}, repo, func() time.Time { return clock }, &out, &errb)
	if code != 0 || out.String() != "timeout\n" || sleeps != 4 {
		t.Fatalf("exit %d, stdout %q, stderr %q, %d hourly polls (want 4)", code, out.String(), errb.String(), sleeps)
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
