package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"coop/internal/agent"
	"coop/internal/fleet"
	"coop/internal/hub"
	"coop/internal/work"
)

type fakeWork struct {
	boards  []work.RepoBoard
	calls   int
	adds    [][2]string
	dones   [][2]string
	reasons []string
	err     error
	removes []removeCall
	held    int // open ledger entries an unforced Remove reports
	parks   [][2]string
	unparks [][2]string
	levels  [][3]string // repo, slug, level
	titles  [][3]string // repo, slug, title
}

type removeCall struct {
	repo, slug string
	force      bool
}

func (f *fakeWork) store() *WorkStore {
	return &WorkStore{
		Boards: func(repos []string) []work.RepoBoard {
			f.calls++
			return f.boards
		},
		Add: func(repo, text string) error {
			f.adds = append(f.adds, [2]string{repo, text})
			return f.err
		},
		Done: func(repo, slug, reason string) error {
			f.dones = append(f.dones, [2]string{repo, slug})
			f.reasons = append(f.reasons, reason)
			return f.err
		},
		Park: func(repo, slug string) error {
			f.parks = append(f.parks, [2]string{repo, slug})
			return f.err
		},
		Unpark: func(repo, slug string) error {
			f.unparks = append(f.unparks, [2]string{repo, slug})
			return f.err
		},
		Priority: func(repo, slug, level string) error {
			f.levels = append(f.levels, [3]string{repo, slug, level})
			return f.err
		},
		Title: func(repo, slug, title string) error {
			f.titles = append(f.titles, [3]string{repo, slug, title})
			return f.err
		},
		Remove: func(repo, slug string, force bool) error {
			f.removes = append(f.removes, removeCall{repo, slug, force})
			if f.held > 0 && !force {
				return &work.HeldError{Slug: slug, Entries: f.held}
			}
			return f.err
		},
	}
}

func workModel(f *fakeTmux, w *fakeWork) Model {
	m := New(f, []string{"claude", "node"}, "roost", "cc", "", "claude", nil, nil, nil, 0)
	if w != nil {
		m = m.WithWork(w.store())
	}
	return m
}

func TestPollScansEveryFifthTick(t *testing.T) {
	f := &fakeTmux{panes: testPanes()}
	w := &fakeWork{boards: []work.RepoBoard{{Repo: "/home/user/alpha"}}}
	m := workModel(f, w)

	msg := m.pollMsgNow(t).(pollMsg)
	if !msg.scanned || w.calls != 1 {
		t.Fatalf("tick 0: scanned=%v calls=%d, want true 1", msg.scanned, w.calls)
	}
	for i := 1; i < scanEvery; i++ {
		m.ticks = i
		msg = m.pollMsgNow(t).(pollMsg)
		if msg.scanned || w.calls != 1 {
			t.Fatalf("tick %d: scanned=%v calls=%d, want false 1", i, msg.scanned, w.calls)
		}
	}
	m.ticks = scanEvery
	msg = m.pollMsgNow(t).(pollMsg)
	if !msg.scanned || w.calls != 2 {
		t.Fatalf("tick %d: scanned=%v calls=%d, want true 2", scanEvery, msg.scanned, w.calls)
	}
}

func TestPollScanDueForcesScan(t *testing.T) {
	f := &fakeTmux{panes: testPanes()}
	w := &fakeWork{boards: []work.RepoBoard{
		{Repo: "/home/user/alpha", Counts: work.Counts{Inbox: 1}},
	}}
	m := workModel(f, w)
	m.ticks, m.scanDue = 3, true

	msg := m.pollMsgNow(t).(pollMsg)
	if !msg.scanned {
		t.Fatal("scanDue poll did not scan")
	}
	next, _ := m.Update(msg)
	m = next.(Model)
	if m.scanDue {
		t.Error("scanDue still set after a scanned poll")
	}
	if !slices.EqualFunc(m.boards, w.boards, func(a, b work.RepoBoard) bool {
		return a.Repo == b.Repo && a.Counts == b.Counts
	}) {
		t.Errorf("boards = %+v, want %+v", m.boards, w.boards)
	}
}

func TestPollWithoutStoreNeverScans(t *testing.T) {
	f := &fakeTmux{panes: testPanes()}
	m := workModel(f, nil)
	if msg := m.pollMsgNow(t).(pollMsg); msg.scanned {
		t.Error("poll without a work store scanned")
	}
}

func TestUnscannedPollKeepsBoards(t *testing.T) {
	f := &fakeTmux{panes: testPanes()}
	w := &fakeWork{}
	m := workModel(f, w)
	m.boards = []work.RepoBoard{{Repo: "/home/user/alpha", Counts: work.Counts{Review: 1}}}
	m.ticks = 1

	msg := m.pollMsgNow(t).(pollMsg)
	if msg.scanned {
		t.Fatal("tick 1 scanned")
	}
	next, _ := m.Update(msg)
	m = next.(Model)
	if len(m.boards) != 1 || m.boards[0].Repo != "/home/user/alpha" {
		t.Errorf("boards = %+v, want the held board kept", m.boards)
	}
}

func TestTickCountsUp(t *testing.T) {
	m := workModel(&fakeTmux{panes: testPanes()}, nil)
	next, _ := m.Update(tickMsg{})
	if got := next.(Model).ticks; got != 1 {
		t.Errorf("ticks = %d, want 1", got)
	}
}

func TestWorkReposDedupesConfigAndPanes(t *testing.T) {
	root := t.TempDir()
	mkrepo := func(name string) string {
		t.Helper()
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Join(dir, ".git", "HEAD"), 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	r1, r2, r3 := mkrepo("r1"), mkrepo("r2"), mkrepo("r3")
	sub := filepath.Join(r1, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	loose := filepath.Join(root, "loose")
	if err := os.MkdirAll(loose, 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(root, "not-cloned")
	panes := []hub.Pane{
		{Session: "alpha", Path: sub},
		{Session: "beta", Path: r3},
		{Session: "gamma", Path: loose},
		{Session: "delta"},
	}
	// A configured subdirectory resolves to its repo; a configured path
	// in no repo keeps its cleaned self.
	got, roots := workRepos([]string{sub, r2 + "/", missing + "/", r1}, panes)
	want := []string{r1, r2, missing, r3}
	if !slices.Equal(got, want) {
		t.Errorf("workRepos = %v, want %v", got, want)
	}
	// Only pane paths inside a repo map anywhere.
	wantRoots := map[string]string{sub: r1, r3: r3}
	if !reflect.DeepEqual(roots, wantRoots) {
		t.Errorf("roots = %v, want %v", roots, wantRoots)
	}
}

// Each repo heading in the session list carries that repo's review and
// inbox counts, right-aligned; a heading is matched to its board through
// the pane's repo root, not its directory's name.
func TestNavHeadingShowsRepoCounts(t *testing.T) {
	root := t.TempDir()
	alpha, beta, gamma := filepath.Join(root, "alpha"), filepath.Join(root, "beta"), filepath.Join(root, "gamma")
	for _, r := range []string{alpha, beta, gamma} {
		if err := os.MkdirAll(filepath.Join(r, ".git", "HEAD"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sub := filepath.Join(beta, "internal")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	f := &fakeTmux{panes: []hub.Pane{
		{Session: "a", ID: "%1", Title: "one", Cmd: "claude", Path: alpha},
		{Session: "b", ID: "%2", Title: "two", Cmd: "claude", Path: sub},
		{Session: "c", ID: "%3", Title: "three", Cmd: "claude", Path: gamma},
	}}
	w := &fakeWork{boards: []work.RepoBoard{
		{Repo: alpha, Counts: work.Counts{Review: 1, Inbox: 3, Planned: 2}},
		{Repo: beta, Counts: work.Counts{Inbox: 2}},
		{Repo: gamma, Counts: work.Counts{Implementing: 1}},
	}}
	m := New(f, []string{"claude", "node"}, "roost", "cc", "", "claude", nil, nil, nil, 0).
		WithWork(w.store())
	m = drive(t, m, m.poll())
	m.width = navWidth

	headings := map[string]string{}
	for _, l := range strings.Split(m.viewNav(), "\n") {
		if name, _, _ := strings.Cut(strings.TrimSpace(l), " "); name == "alpha" || name == "internal" || name == "gamma" {
			headings[name] = l
		}
	}
	for name, want := range map[string]string{"alpha": "1 review · 3 inbox", "internal": "2 inbox"} {
		l := headings[name]
		if !strings.HasSuffix(l, want) || lipgloss.Width(l) != navWidth-4 {
			t.Errorf("%s heading = %q (width %d), want it to end %q at %d",
				name, l, lipgloss.Width(l), want, navWidth-4)
		}
	}
	if l := headings["gamma"]; l != "gamma" {
		t.Errorf("gamma heading = %q, want it bare", l)
	}
}

func TestHeaderShowsWorkTotals(t *testing.T) {
	f := &fakeTmux{panes: testPanes()}
	m := pollOnce(t, f)
	m.boards = []work.RepoBoard{
		{Repo: "/home/user/alpha", Counts: work.Counts{Review: 1, Inbox: 2}},
		{Repo: "/home/user/beta", Counts: work.Counts{Review: 1, Inbox: 1}},
	}
	if v := m.View(); !strings.Contains(v, "2 sessions · 2 review · 3 inbox") {
		t.Errorf("header missing work totals:\n%s", v)
	}

	m.boards = []work.RepoBoard{
		{Repo: "/home/user/alpha"},
		{Repo: "/home/user/beta", Counts: work.Counts{Implementing: 2, Planned: 1}},
	}
	header := strings.Split(m.View(), "\n")[1]
	if !strings.Contains(header, "2 sessions") {
		t.Errorf("header lost the session count: %q", header)
	}
	if strings.Contains(header, "review") || strings.Contains(header, "inbox") {
		t.Errorf("zero totals shown in header: %q", header)
	}

	m.panes = nil
	if v := m.View(); !strings.Contains(v, "0 sessions") {
		t.Errorf("header dropped a zero session count:\n%s", v)
	}
}

func key(s string) tea.KeyMsg {
	switch s {
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func press(t *testing.T, m Model, k string) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(key(k))
	return next.(Model), cmd
}

// openWork presses w and lands the workOpenMsg, returning the poll the
// model asked for.
func openWork(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	m, cmd := press(t, m, "w")
	if cmd == nil {
		t.Fatal("w returned no command")
	}
	return driveCmd(t, m, cmd)
}

func twoBoards() []work.RepoBoard {
	return []work.RepoBoard{
		{Repo: "/home/user/alpha", Cards: []work.Card{
			{Slug: "2026-12-01-fix-login", Stage: work.StageReview},
			{Slug: "2026-12-01-add-search", Stage: work.StageInbox},
		}},
		{Repo: "/home/user/beta", Cards: []work.Card{
			{Slug: "2026-12-01-port-ui", Stage: work.StagePlanned},
			{Slug: "2026-12-01-drop-cache", Stage: work.StageInbox},
		}},
	}
}

func TestWorkKeyPinsWideNav(t *testing.T) {
	f := &fakeTmux{panes: livePanes(), marked: "%50", paneW: 80}
	m := bootLive(t, f).WithWork((&fakeWork{boards: twoBoards()}).store())
	m.selfPane, m.width = "%0", navWidth

	m, cmd := press(t, m, "w")
	msg := cmd()
	if got, ok := msg.(workOpenMsg); !ok || got.cols != 129 {
		t.Fatalf("w → %#v, want workOpenMsg{cols: 129}", msg)
	}
	m, cmd = driveCmd(t, m, func() tea.Msg { return msg }) // → poll
	if !m.workMode || m.workNarrow {
		t.Fatalf("workMode=%v workNarrow=%v, want wide work mode", m.workMode, m.workNarrow)
	}
	m, cmd = driveCmd(t, m, cmd) // pollMsg → resizeSelf
	if cmd == nil {
		t.Fatal("poll after opening work mode did not re-pin")
	}
	m, _ = driveCmd(t, m, cmd)
	if len(f.paneResizes) != 1 || f.paneResizes[0] != "%0 72" {
		t.Fatalf("paneResizes = %v, want [%%0 72]", f.paneResizes)
	}
	if m.navCols() != 72 {
		t.Errorf("navCols = %d, want 72", m.navCols())
	}
	if m.repin {
		t.Error("repin still set after the re-pin")
	}

	// The pin lands as a WindowSizeMsg at the wide width.
	next, _ := m.Update(tea.WindowSizeMsg{Width: workNavWidth, Height: 30})
	m = next.(Model)
	m, cmd = press(t, m, "w")
	if m.workMode {
		t.Fatal("w did not leave work mode")
	}
	drive(t, m, cmd)
	if len(f.paneResizes) != 2 || f.paneResizes[1] != "%0 48" {
		t.Fatalf("paneResizes = %v, want [.. %%0 48]", f.paneResizes)
	}
}

func TestWorkNarrowFallback(t *testing.T) {
	f := &fakeTmux{panes: livePanes(), marked: "%50", paneW: 50}
	m := bootLive(t, f).WithWork((&fakeWork{boards: twoBoards()}).store())
	m.selfPane, m.width = "%0", navWidth

	m, cmd := openWork(t, m)
	if !m.workMode || !m.workNarrow {
		t.Fatalf("workMode=%v workNarrow=%v, want narrow work mode", m.workMode, m.workNarrow)
	}
	if m.navCols() != navWidth {
		t.Errorf("navCols = %d, want %d", m.navCols(), navWidth)
	}
	m, cmd = driveCmd(t, m, cmd)
	if cmd != nil {
		driveCmd(t, m, cmd)
	}
	if len(f.paneResizes) != 0 {
		t.Errorf("narrow work mode resized the nav: %v", f.paneResizes)
	}
}

func TestWorkOpenMeasureErrorIsNarrow(t *testing.T) {
	m := workModel(&fakeTmux{}, &fakeWork{})
	next, _ := m.Update(workOpenMsg{})
	if m = next.(Model); !m.workNarrow {
		t.Error("an unmeasured window must read as narrow")
	}
}

func TestWorkKeyWithoutStore(t *testing.T) {
	m := pollOnce(t, &fakeTmux{panes: testPanes()})
	m, cmd := press(t, m, "w")
	if m.actionErr != "work board unavailable" {
		t.Errorf("actionErr = %q", m.actionErr)
	}
	if m.workMode || cmd != nil {
		t.Errorf("workMode=%v cmd=%v, want neither", m.workMode, cmd != nil)
	}
}

func TestWorkFocusMoves(t *testing.T) {
	f := &fakeTmux{panes: testPanes()}
	m := workModel(f, &fakeWork{boards: twoBoards()})
	m, cmd := openWork(t, m)
	m = drive(t, m, cmd)

	m, _ = press(t, m, "j")
	if m.workRepo != "/home/user/beta" {
		t.Fatalf("j: workRepo = %q, want beta", m.workRepo)
	}
	m, _ = press(t, m, "k")
	if b, _ := m.selBoard(); b.Repo != "/home/user/alpha" {
		t.Fatalf("k: selBoard = %q, want alpha", b.Repo)
	}
	m, _ = press(t, m, "l")
	if m.workFocus != focusBoard {
		t.Fatal("l did not focus the board")
	}
	if c, _ := m.selCard(); c.Slug != "2026-12-01-fix-login" {
		t.Fatalf("selCard = %q, want the review card", c.Slug)
	}
	m, _ = press(t, m, "j")
	if c, _ := m.selCard(); c.Slug != "2026-12-01-add-search" {
		t.Fatalf("j: selCard = %q, want the inbox card", c.Slug)
	}
	m, _ = press(t, m, "j") // past the last card stays put
	if c, _ := m.selCard(); c.Slug != "2026-12-01-add-search" {
		t.Fatalf("j at the end: selCard = %q", c.Slug)
	}
	m, _ = press(t, m, "h")
	if m.workFocus != focusRepos {
		t.Fatal("h did not focus the repos")
	}
	m, _ = press(t, m, "esc")
	if m.workMode {
		t.Error("esc in the repo column did not leave work mode")
	}
}

func TestWorkBoardEscReturnsToRepos(t *testing.T) {
	m := workModel(&fakeTmux{panes: testPanes()}, &fakeWork{boards: twoBoards()})
	m, cmd := openWork(t, m)
	m = drive(t, m, cmd)
	m, _ = press(t, m, "enter")
	m, _ = press(t, m, "esc")
	if !m.workMode || m.workFocus != focusRepos {
		t.Errorf("workMode=%v focus=%v, want work mode on repos", m.workMode, m.workFocus)
	}
}

func TestWorkKeysSwallowed(t *testing.T) {
	f := &fakeTmux{panes: testPanes()}
	m := workModel(f, &fakeWork{boards: twoBoards()})
	m, cmd := openWork(t, m)
	m = drive(t, m, cmd)
	for _, k := range []string{"1", "/", "x", "n", "a"} {
		var cmd tea.Cmd
		m, cmd = press(t, m, k)
		if cmd != nil {
			t.Errorf("%q in work mode returned a command", k)
		}
	}
	if len(f.sent) != 0 {
		t.Errorf("keys reached a session: %v", f.sent)
	}
	if m.confirmKill != "" || m.picking || !m.workMode {
		t.Errorf("a board key acted on sessions: confirmKill=%q picking=%v", m.confirmKill, m.picking)
	}
	m, _ = press(t, m, "q")
	if !m.confirmQuit {
		t.Error("q must still arm quit in work mode")
	}
}

func TestWorkSelectionSurvivesRescan(t *testing.T) {
	// Every card carries a preview, so the live pane's command names
	// which card it follows.
	withPreviews := func(boards []work.RepoBoard) []work.RepoBoard {
		for _, b := range boards {
			for i := range b.Cards {
				b.Cards[i].Preview = b.Repo + "/.coop/work/" + b.Cards[i].Slug + "/task.md"
			}
		}
		return boards
	}
	f := &fakeTmux{panes: testPanes()}
	m := workModel(f, &fakeWork{boards: withPreviews(twoBoards())})
	m, cmd := openWork(t, m)
	m = drive(t, m, cmd)
	m, _ = press(t, m, "j")
	m, _ = press(t, m, "l")
	m, _ = press(t, m, "j")
	c, _ := m.selCard()
	if c.Slug != "2026-12-01-drop-cache" {
		t.Fatalf("setup: selCard = %q", c.Slug)
	}
	m.livePane, m.liveCmd = "%50", hub.ViewFileCmd("", c.Preview)

	rescan := func(boards []work.RepoBoard) string {
		t.Helper()
		next, cmd := m.Update(pollMsg{panes: testPanes()[1:], boards: withPreviews(boards), scanned: true})
		var got string
		m, _, got = lastRespawn(t, f, next.(Model), cmd)
		return got
	}
	got := rescan([]work.RepoBoard{
		{Repo: "/home/user/beta", Cards: []work.Card{
			{Slug: "2026-12-01-port-ui", Stage: work.StagePlanned},
		}},
		twoBoards()[0],
	})
	c, ok := m.selCard()
	if !ok || c.Slug != "2026-12-01-port-ui" {
		t.Fatalf("after the card left: selCard = %q %v, want beta's first", c.Slug, ok)
	}
	if got != hub.ViewFileCmd("", c.Preview) {
		t.Errorf("after the card left: respawned %q, want port-ui's preview", got)
	}
	m, _ = press(t, m, "j") // one card: stays put, no panic

	got = rescan([]work.RepoBoard{twoBoards()[0]})
	if b, ok := m.selBoard(); !ok || b.Repo != "/home/user/alpha" {
		t.Fatalf("after the repo left: selBoard = %q %v, want the first board", b.Repo, ok)
	}
	c, _ = m.selCard()
	if c.Slug != "2026-12-01-fix-login" {
		t.Errorf("selCard = %q, want the first board's first card", c.Slug)
	}
	if got != hub.ViewFileCmd("", c.Preview) {
		t.Errorf("after the repo left: respawned %q, want fix-login's preview", got)
	}
	m, _ = press(t, m, "k")
	m, _ = press(t, m, "h")
	m, _ = press(t, m, "j")

	if got := rescan(nil); got != hub.PlaceholderCmd() {
		t.Errorf("empty scan: respawned %q, want the placeholder", got)
	}
	if _, ok := m.selBoard(); ok {
		t.Error("selBoard found a board in an empty scan")
	}
	if _, ok := m.selCard(); ok {
		t.Error("selCard found a card in an empty scan")
	}
}

func TestWorkBoardFocusPinsRepo(t *testing.T) {
	m := workModel(&fakeTmux{panes: testPanes()}, &fakeWork{boards: twoBoards()})
	m, cmd := openWork(t, m)
	m = drive(t, m, cmd)
	m, _ = press(t, m, "l")
	if m.workRepo != "/home/user/alpha" {
		t.Fatalf("l did not pin the repo: workRepo = %q", m.workRepo)
	}
	b := twoBoards()
	next, _ := m.Update(pollMsg{panes: testPanes(), boards: []work.RepoBoard{b[1], b[0]}, scanned: true})
	m = next.(Model)
	if sb, ok := m.selBoard(); !ok || sb.Repo != "/home/user/alpha" {
		t.Errorf("after a re-sorting rescan: selBoard = %q %v, want alpha", sb.Repo, ok)
	}
}

func TestSessionsHelpListsWorkBoard(t *testing.T) {
	m := pollOnce(t, &fakeTmux{panes: testPanes()})
	m, _ = press(t, m, "?")
	if foot := m.viewFooter(); !strings.Contains(foot, "w work board") {
		t.Errorf("sessions help lacks w:\n%s", foot)
	}
}

func TestWorkEmptyBoards(t *testing.T) {
	f := &fakeTmux{panes: testPanes()}
	m := workModel(f, &fakeWork{})
	m, cmd := openWork(t, m)
	m = drive(t, m, cmd)
	if !m.workMode {
		t.Fatal("w did not open an empty board")
	}
	for _, k := range []string{"j", "k", "l", "enter", "D", "+", "j", "h"} {
		var cmd tea.Cmd
		m, cmd = press(t, m, k)
		if cmd != nil {
			t.Errorf("%q on an empty board returned a command", k)
		}
	}
	if _, ok := m.selBoard(); ok {
		t.Error("selBoard true with no boards")
	}
	next, cmd := m.Update(tea.MouseMsg{X: 5, Y: 4,
		Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if m = next.(Model); cmd != nil || !m.workMode {
		t.Errorf("click on an empty board: cmd=%v workMode=%v", cmd != nil, m.workMode)
	}
	if len(f.sent) != 0 || len(f.created) != 0 {
		t.Errorf("empty board acted: sent=%v created=%v", f.sent, f.created)
	}
}

func TestRepoOfLongestPrefix(t *testing.T) {
	boards := []work.RepoBoard{{Repo: "/r/a"}, {Repo: "/r/a/sub"}}
	for path, want := range map[string]string{
		"/r/a/sub/x": "/r/a/sub",
		"/r/a/sub":   "/r/a/sub",
		"/r/a":       "/r/a",
		"/r/a/other": "/r/a",
		"/r/ab":      "",
		"":           "",
	} {
		if got := repoOf(path, boards); got != want {
			t.Errorf("repoOf(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestCardSessionMatchesRepo(t *testing.T) {
	boards := []work.RepoBoard{{Repo: "/r/a"}, {Repo: "/r/b"}}
	panes := []hub.Pane{
		{ID: "%1", Session: "alpha", Path: "/r/a/sub"},
		{ID: "%2", Session: "beta", Path: "/r/a", Card: "x"},
	}
	if got := cardSession(panes, boards, "/r/a", "x"); got != "%2" {
		t.Errorf("cardSession(/r/a, x) = %q, want %%2", got)
	}
	if got := cardSession(panes, boards, "/r/b", "x"); got != "" {
		t.Errorf("cardSession(/r/b, x) = %q, want none", got)
	}
	if got := cardSession(panes, boards, "/r/a", ""); got != "" {
		t.Errorf("cardSession with no slug = %q, want none", got)
	}
}

// wideWork is a model already in wide work mode over boards.
func wideWork(boards []work.RepoBoard, panes []hub.Pane) Model {
	m := workModel(&fakeTmux{panes: panes}, &fakeWork{boards: boards})
	m.boards, m.panes = boards, panes
	m.workMode, m.width, m.height = true, workNavWidth, 30
	return m
}

func lineWith(t *testing.T, view, sub string) string {
	t.Helper()
	for _, l := range strings.Split(view, "\n") {
		if strings.Contains(l, sub) {
			return l
		}
	}
	t.Fatalf("no line contains %q in:\n%s", sub, view)
	return ""
}

func TestWorkViewRows(t *testing.T) {
	boards := []work.RepoBoard{{Repo: "/home/user/sprocket-v2", Cards: []work.Card{
		{Slug: "2026-12-01-fix-login", Stage: work.StageReview},
		{Slug: "2026-12-01-toolbox-v2", Stage: work.StageImplementing, Detail: "4/9"},
		{Slug: "2026-12-01-arbiter-chan", Stage: work.StagePlanned, Detail: "7 tasks"},
		{Slug: "2026-12-01-footer-stale", Stage: work.StageInbox, From: "2026-11-30-arbiter"},
		{Slug: "2026-12-01-revisit-shim", Stage: work.StageInbox, After: "2026-12-01-toolbox-v2",
			Waiting: true, Detail: "secret"},
	}}}
	panes := []hub.Pane{{ID: "%1", Session: "alpha", Path: "/home/user/sprocket-v2",
		Card: "2026-12-01-toolbox-v2"}}
	m := wideWork(boards, panes)
	v := m.viewWork()
	for _, want := range []string{"REVIEW", "IMPLEMENTING", "PLANNED", "INBOX"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %s:\n%s", want, v)
		}
	}
	if strings.Contains(v, "SPECCED") {
		t.Errorf("empty SPECCED heading drawn:\n%s", v)
	}
	if l := lineWith(t, v, "toolbox-v2 "); !strings.Contains(l, "●") || !strings.Contains(l, "4/9") {
		t.Errorf("implementing row = %q, want ● and 4/9", l)
	}
	if l := lineWith(t, v, "revisit-shim"); !strings.Contains(l, "⏳") || strings.Contains(l, "secret") {
		t.Errorf("waiting row = %q, want ⏳ and not its Detail", l)
	}
	if l := lineWith(t, v, "footer-stale"); strings.Contains(l, "from") || strings.Contains(l, "arbiter") {
		t.Errorf("from row = %q, want no lineage drawn", l)
	}
	if strings.Contains(v, "2026-") {
		t.Errorf("a dated slug prefix is drawn:\n%s", v)
	}
	for i, l := range strings.Split(v, "\n") {
		if w := lipgloss.Width(l); w != workNavWidth {
			t.Errorf("line %d is %d wide, want %d: %q", i, w, workNavWidth, l)
		}
	}
}

func TestWorkViewRepoCounts(t *testing.T) {
	boards := []work.RepoBoard{
		{Repo: "/home/user/alpha", Counts: work.Counts{Review: 2, Implementing: 1}},
		{Repo: "/home/user/beta"},
	}
	panes := []hub.Pane{{ID: "%1", Session: "beta", Path: "/home/user/beta/sub"}}
	v := wideWork(boards, panes).viewWork()
	if l := lineWith(t, v, "2  1"); !strings.Contains(l, "alpha") || !strings.Contains(l, "2  1  ·  ·") ||
		strings.Count(l, "●") != 0 {
		t.Errorf("alpha row = %q, want counts 2 1 · · and no live mark", l)
	}
	if l := lineWith(t, v, "beta  "); !strings.Contains(l, "●") {
		t.Errorf("beta row = %q, want a live mark", l)
	}
}

func TestWorkNavWidthFollowsWindow(t *testing.T) {
	for _, tc := range []struct{ cols, want int }{
		{129, workNavWidth}, // 2/5 is under the floor
		{240, 96},
		{400, workNavMax},
	} {
		m := workModel(&fakeTmux{}, &fakeWork{})
		next, _ := m.Update(workOpenMsg{cols: tc.cols})
		if got := next.(Model).navCols(); got != tc.want {
			t.Errorf("window %d: navCols = %d, want %d", tc.cols, got, tc.want)
		}
	}
}

func TestWorkViewWideFillsWidth(t *testing.T) {
	boards := []work.RepoBoard{{Repo: "/home/user/sprocket-admin-console", Cards: []work.Card{
		{Slug: "2026-12-01-run-the-first-real-subject-pass", Stage: work.StageImplementing, Detail: "7/8"},
		{Slug: "2026-12-01-write-the-subject-pass-record", Stage: work.StageInbox},
	}}}
	m := wideWork(boards, nil)
	m.width = workNavMax
	v := m.viewWork()
	for _, want := range []string{"sprocket-admin-console", "run-the-first-real-subject-pass",
		"write-the-subject-pass-record"} {
		if !strings.Contains(v, want) {
			t.Errorf("view cuts %q:\n%s", want, v)
		}
	}
	if l := lineWith(t, v, "run-the-first"); !strings.HasSuffix(strings.TrimRight(l, " │"), "7/8") {
		t.Errorf("detail not right-aligned: %q", l)
	}
	for i, l := range strings.Split(v, "\n") {
		if w := lipgloss.Width(l); w != workNavMax {
			t.Errorf("line %d is %d wide, want %d: %q", i, w, workNavMax, l)
		}
	}
}

func TestWorkViewRepoNamesStayDistinct(t *testing.T) {
	boards := []work.RepoBoard{
		{Repo: "/home/user/enclave-admin"},
		{Repo: "/home/user/enclave-api"},
		{Repo: "/home/user/enclave-auth"},
	}
	v := wideWork(boards, nil).viewWork()
	for _, tail := range []string{"admin", "e-api", "-auth"} {
		lineWith(t, v, tail)
	}
}

func TestTruncateMid(t *testing.T) {
	for _, tc := range []struct {
		s    string
		n    int
		want string
	}{
		{"alpha", 10, "alpha"},
		{"enclave-admin", 10, "encl…admin"},
		{"enclave-api", 10, "encl…e-api"},
		{"abcdef", 2, "…f"},
	} {
		if got := truncateMid(tc.s, tc.n); got != tc.want {
			t.Errorf("truncateMid(%q, %d) = %q, want %q", tc.s, tc.n, got, tc.want)
		}
	}
}

func TestWorkClickWideRepoColumn(t *testing.T) {
	m := wideWork(twoBoards(), nil)
	m.width, m.focused = workNavMax, true
	m, _ = click(t, m, 35, 3) // inside the widened repo box, past the old 28
	if m.workRepo != "/home/user/beta" || m.workFocus != focusRepos {
		t.Fatalf("repo click: repo=%q focus=%v", m.workRepo, m.workFocus)
	}
}

func TestWorkViewNarrowShowsOneColumn(t *testing.T) {
	m := wideWork(twoBoards(), nil)
	m.workNarrow, m.width = true, navWidth
	v := m.View()
	if !strings.Contains(v, "rv im pl in") || strings.Contains(v, "REVIEW") {
		t.Errorf("narrow repos view:\n%s", v)
	}
	m, _ = press(t, m, "l")
	v = m.View()
	if !strings.Contains(v, "REVIEW") || strings.Contains(v, "rv im pl in") {
		t.Errorf("narrow board view:\n%s", v)
	}
}

func click(t *testing.T, m Model, x, y int) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(tea.MouseMsg{X: x, Y: y,
		Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	return next.(Model), cmd
}

func TestWorkClickSelects(t *testing.T) {
	m := wideWork(twoBoards(), nil)
	m.focused = true
	m, _ = click(t, m, 2, 3)
	if m.workRepo != "/home/user/beta" || m.workFocus != focusRepos {
		t.Fatalf("repo click: repo=%q focus=%v", m.workRepo, m.workFocus)
	}
	m, _ = click(t, m, 30, 2)
	if m.workFocus != focusBoard || m.workCard != "2026-12-01-port-ui" {
		t.Fatalf("card click: focus=%v card=%q", m.workFocus, m.workCard)
	}
	m, _ = click(t, m, 30, 3) // INBOX heading
	if m.workCard != "2026-12-01-port-ui" || m.workFocus != focusBoard {
		t.Errorf("heading click moved the selection: card=%q", m.workCard)
	}
	m, _ = click(t, m, 30, 4)
	if m.workCard != "2026-12-01-drop-cache" {
		t.Errorf("second card click: card=%q", m.workCard)
	}
	m, _ = click(t, m, 2, 1) // the column header
	if m.workFocus != focusBoard {
		t.Errorf("header click changed focus")
	}
}

func TestWorkLayoutScrolls(t *testing.T) {
	var cards []work.Card
	for i := range 40 {
		cards = append(cards, work.Card{Slug: fmt.Sprintf("2026-12-01-card-%02d", i), Stage: work.StageInbox})
	}
	m := wideWork([]work.RepoBoard{{Repo: "/home/user/alpha", Cards: cards}}, nil)
	m.height = 20
	m.workFocus, m.workCard = focusBoard, cards[39].Slug
	l := m.workLayout()
	if l.boardStart == 0 {
		t.Fatalf("boardStart = 0 with the last of 40 cards selected in %d rows", l.rows)
	}
	v := m.viewWork()
	if !strings.Contains(v, "card-39") {
		t.Errorf("last card not drawn:\n%s", v)
	}
	if got := strings.Count(v, "\n") + 1; got != m.height {
		t.Errorf("view is %d lines, want %d", got, m.height)
	}
	_, idx, ok := m.workRowAt(30, l.rows) // the last body row
	if !ok || idx != 39 {
		t.Errorf("last body row maps to %d %v, want card 39", idx, ok)
	}
}

func TestWorkHelpListsKeys(t *testing.T) {
	m := wideWork(twoBoards(), nil)
	m, _ = press(t, m, "?")
	foot := m.viewFooter()
	for _, want := range []string{"D done", "enter launch"} {
		if !strings.Contains(foot, want) {
			t.Errorf("work help lacks %q:\n%s", want, foot)
		}
	}
}

const previewRepo = "/home/user/sprocket-v2"

func previewPath(slug, file string) string {
	return previewRepo + "/.coop/work/" + slug + "/" + file
}

// previewWork is a booted hub (live pane %50) already in work mode over
// boards, with the selection on the board column.
func previewWork(t *testing.T, f *fakeTmux, boards []work.RepoBoard) Model {
	t.Helper()
	f.splitID = "%50"
	m := bootLive(t, f).WithWork((&fakeWork{boards: boards}).store())
	m.boards, m.workMode, m.workFocus = boards, true, focusBoard
	return m
}

// lastRespawn runs retarget's command, checks it respawned the live
// pane, and lands its message.
func lastRespawn(t *testing.T, f *fakeTmux, m Model, cmd tea.Cmd) (Model, retargetMsg, string) {
	t.Helper()
	if cmd == nil {
		t.Fatal("retarget returned no command")
	}
	n := len(f.respawns)
	msg, ok := cmd().(retargetMsg)
	if !ok || msg.err != nil {
		t.Fatalf("retarget → %#v, want a retargetMsg", msg)
	}
	if len(f.respawns) != n+1 || f.respawns[n][0] != "%50" {
		t.Fatalf("respawns = %v, want one more on %%50", f.respawns)
	}
	next, _ := m.Update(msg)
	return next.(Model), msg, f.respawns[n][1]
}

func TestWorkPreviewShowsCardFile(t *testing.T) {
	slug := "2026-11-30-fix-login"
	path := previewPath(slug, "plan.md")
	f := &fakeTmux{panes: livePanes()}
	m := previewWork(t, f, []work.RepoBoard{{Repo: previewRepo, Cards: []work.Card{
		{Slug: slug, Stage: work.StagePlanned, Title: "fix login", Preview: path},
	}}})

	m, msg, got := lastRespawn(t, f, m, m.retarget())
	if got != hub.ViewFileCmd("", path) {
		t.Fatalf("respawned %q, want the card's file", got)
	}
	if msg.title != "fix login" {
		t.Errorf("title = %q, want the card title", msg.title)
	}
	if m.liveTarget != "" || m.liveCmd != hub.ViewFileCmd("", path) {
		t.Errorf("liveTarget=%q liveCmd=%q, want no session and the file view", m.liveTarget, m.liveCmd)
	}
	if m.resizeLive() != nil {
		t.Error("a file view must not resize any session")
	}
	if m.retarget() != nil {
		t.Error("retarget onto the same file must be a no-op")
	}
}

// The store names the running coop, so the preview renders the card as
// markdown rather than paging its raw text.
func TestWorkPreviewRendersWithCoop(t *testing.T) {
	slug := "2026-11-30-fix-login"
	path := previewPath(slug, "plan.md")
	boards := []work.RepoBoard{{Repo: previewRepo, Cards: []work.Card{
		{Slug: slug, Stage: work.StagePlanned, Title: "fix login", Preview: path},
	}}}
	f := &fakeTmux{panes: livePanes()}
	m := previewWork(t, f, boards)
	store := (&fakeWork{boards: boards}).store()
	store.Coop = "/home/user/bin/coop"
	m = m.WithWork(store)

	_, _, got := lastRespawn(t, f, m, m.retarget())
	if got != hub.ViewFileCmd("/home/user/bin/coop", path) {
		t.Fatalf("respawned %q, want the file rendered through coop", got)
	}
}

func TestWorkPreviewAttachesTaggedSession(t *testing.T) {
	slug := "2026-11-30-fix-login"
	panes := append(livePanes(), hub.Pane{Session: "gamma", ID: "%3", Title: "✳ Claude Code",
		Cmd: "claude", Path: previewRepo + "/internal", Card: slug})
	f := &fakeTmux{panes: panes}
	m := previewWork(t, f, []work.RepoBoard{{Repo: previewRepo, Cards: []work.Card{
		{Slug: slug, Stage: work.StageImplementing, Preview: previewPath(slug, "run/progress.md")},
	}}})

	m, msg, got := lastRespawn(t, f, m, m.retarget())
	if got != hub.AttachCmd("cc", "gamma") {
		t.Fatalf("respawned %q, want the tagged session attached", got)
	}
	if want := liveTitleFor(m.panes, "%3"); msg.title != want {
		t.Errorf("title = %q, want %q", msg.title, want)
	}
	if m.liveTarget != "gamma" {
		t.Errorf("liveTarget = %q, want gamma", m.liveTarget)
	}
}

func TestWorkRepoFocusPreviewsFirstCard(t *testing.T) {
	first, second := "2026-11-30-fix-login", "2026-11-30-add-search"
	f := &fakeTmux{panes: livePanes()}
	m := previewWork(t, f, []work.RepoBoard{
		{Repo: previewRepo, Cards: []work.Card{
			{Slug: first, Stage: work.StageReview, Preview: previewPath(first, "plan.md")},
			{Slug: second, Stage: work.StageInbox, Preview: previewPath(second, "task.md")},
		}},
		{Repo: "/home/user/beta"},
	})
	m.workFocus, m.workRepo, m.workCard = focusRepos, previewRepo, second

	m, _, got := lastRespawn(t, f, m, m.retarget())
	if got != hub.ViewFileCmd("", previewPath(first, "plan.md")) {
		t.Fatalf("respawned %q, want the first card's file", got)
	}

	m, cmd := press(t, m, "j") // the empty beta board
	m, msg, got := lastRespawn(t, f, m, cmd)
	if got != hub.PlaceholderCmd() || msg.title != "no card" {
		t.Fatalf("respawned %q titled %q, want the placeholder titled no card", got, msg.title)
	}
}

func TestWorkFileViewNeverMarksVisited(t *testing.T) {
	slug := "2026-11-30-fix-login"
	pane := func(title string) []hub.Pane {
		return []hub.Pane{
			{Session: "roost", ID: "%9", Title: "coop", Cmd: "coop", Hub: true},
			{Session: "roost", ID: "%50", Title: "live", Cmd: "tmux", Hub: true},
			{Session: "alpha", ID: "%1", Title: title, Cmd: "claude", Path: "/repos/alpha-repo"},
		}
	}
	boards := []work.RepoBoard{{Repo: previewRepo, Cards: []work.Card{
		{Slug: slug, Stage: work.StagePlanned, Preview: previewPath(slug, "plan.md")},
	}}}
	f := &fakeTmux{panes: pane("⠂ compiling")}
	m := New(f, []string{"claude", "node"}, "roost", "cc", "", "claude", nil, nil, nil,
		5*time.Minute).WithWork((&fakeWork{boards: boards}).store())
	m = drive(t, m, m.poll())
	f.panes = pane("✳ Claude Code")
	m = drive(t, m, m.poll())
	if m.panes[0].Status != hub.StatusDone {
		t.Fatalf("finished session should show done, got %v", m.panes[0].Status)
	}

	m.boards, m.workMode, m.workFocus = boards, true, focusBoard
	m.livePane, m.liveTarget, m.liveCmd = "%50", "", hub.ViewFileCmd("", previewPath(slug, "plan.md"))
	f.activePane, f.titles = "%50", nil
	m = drive(t, m, m.poll())
	if m.panes[0].Status != hub.StatusDone {
		t.Fatalf("a file view must not visit a session, got %v", m.panes[0].Status)
	}
	if len(f.titles) != 0 {
		t.Errorf("poll retitled a file view: %v", f.titles)
	}
}

func TestRetargetComparesCommand(t *testing.T) {
	first, second := "2026-11-30-fix-login", "2026-11-30-add-search"
	f := &fakeTmux{panes: livePanes()}
	m := previewWork(t, f, []work.RepoBoard{{Repo: previewRepo, Cards: []work.Card{
		{Slug: first, Stage: work.StagePlanned, Preview: previewPath(first, "plan.md")},
		{Slug: second, Stage: work.StageInbox, Preview: previewPath(second, "task.md")},
	}}})

	m, _, got := lastRespawn(t, f, m, m.retarget())
	if got != hub.ViewFileCmd("", previewPath(first, "plan.md")) || m.liveTarget != "" {
		t.Fatalf("respawned %q liveTarget %q, want the first file", got, m.liveTarget)
	}
	m, cmd := press(t, m, "j")
	m, _, got = lastRespawn(t, f, m, cmd)
	if got != hub.ViewFileCmd("", previewPath(second, "task.md")) || m.liveTarget != "" {
		t.Fatalf("respawned %q liveTarget %q, want the second file", got, m.liveTarget)
	}
}

func TestLeavingWorkRetargetsSession(t *testing.T) {
	slug := "2026-11-30-fix-login"
	f := &fakeTmux{panes: livePanes()}
	m := previewWork(t, f, []work.RepoBoard{{Repo: previewRepo, Cards: []work.Card{
		{Slug: slug, Stage: work.StagePlanned, Preview: previewPath(slug, "plan.md")},
	}}})
	m, _, _ = lastRespawn(t, f, m, m.retarget())

	m, cmd := press(t, m, "w")
	if m.workMode {
		t.Fatal("w did not leave work mode")
	}
	session := m.panes[m.indexOf(m.selectedID)].Session
	m, _, got := lastRespawn(t, f, m, cmd)
	if got != hub.AttachCmd("cc", session) || m.liveTarget != session {
		t.Fatalf("respawned %q liveTarget %q, want %s attached", got, m.liveTarget, session)
	}
}

func TestWorkPreviewTitleIsFlattened(t *testing.T) {
	slug := "2026-11-30-fix-login"
	f := &fakeTmux{panes: livePanes()}
	m := previewWork(t, f, []work.RepoBoard{{Repo: previewRepo, Cards: []work.Card{
		{Slug: slug, Stage: work.StagePlanned, Title: "fix\x1b]2;pwn\x07 login",
			Preview: previewPath(slug, "plan.md")},
	}}})

	_, msg, _ := lastRespawn(t, f, m, m.retarget())
	if strings.ContainsFunc(msg.title, unicode.IsControl) {
		t.Fatalf("title %q carries a control rune", msg.title)
	}
	for _, tt := range f.titles {
		if strings.ContainsFunc(tt[1], unicode.IsControl) {
			t.Fatalf("pane title %q carries a control rune", tt[1])
		}
	}
}

func typeText(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m, _ = press(t, m, string(r))
	}
	return m
}

func addModel(w *fakeWork) Model {
	m := wideWork(twoBoards(), nil)
	m.work, m.workRepo = w.store(), "/home/user/alpha"
	return m
}

func TestWorkAddRoundTrip(t *testing.T) {
	w := &fakeWork{boards: twoBoards()}
	m := addModel(w)
	m, _ = press(t, m, "+")
	if !m.workAdding || !strings.Contains(m.viewFooter(), "add to alpha: ") {
		t.Fatalf("prompt not up: %q", m.viewFooter())
	}
	m = typeText(t, m, "fix the thing")
	m, cmd := press(t, m, "enter")
	m, cmd = driveCmd(t, m, cmd)
	if len(w.adds) != 1 || w.adds[0] != [2]string{"/home/user/alpha", "fix the thing"} {
		t.Fatalf("adds = %v", w.adds)
	}
	if m.workAdding {
		t.Error("still adding")
	}
	if cmd == nil {
		t.Fatal("no poll")
	}
	if pm, ok := cmd().(pollMsg); !ok || !pm.scanned {
		t.Errorf("follow-up poll msg = %+v, want scanned", cmd())
	}
}

func TestWorkAddKeepsRepoAcrossRescan(t *testing.T) {
	w := &fakeWork{}
	m := addModel(w)
	m, _ = press(t, m, "+")
	next, _ := m.Update(pollMsg{boards: twoBoards()[1:], scanned: true})
	m = next.(Model)
	if foot := m.viewFooter(); !strings.Contains(foot, "add to alpha: ") {
		t.Errorf("prompt label moved: %q", foot)
	}
	m = typeText(t, m, "fix the thing")
	m, cmd := press(t, m, "enter")
	driveCmd(t, m, cmd)
	if len(w.adds) != 1 || w.adds[0] != [2]string{"/home/user/alpha", "fix the thing"} {
		t.Errorf("adds = %v, want alpha's", w.adds)
	}
}

func TestWorkAddBlankDoesNothing(t *testing.T) {
	w := &fakeWork{}
	m := addModel(w)
	m, _ = press(t, m, "+")
	m, cmd := press(t, m, "enter")
	if cmd != nil || !m.workAdding {
		t.Errorf("blank enter: cmd=%v adding=%v", cmd != nil, m.workAdding)
	}
}

func TestWorkAddErrorKeepsPrompt(t *testing.T) {
	w := &fakeWork{err: errors.New("disk full")}
	m := addModel(w)
	m, _ = press(t, m, "+")
	m = typeText(t, m, "x y")
	m, cmd := press(t, m, "enter")
	m, _ = driveCmd(t, m, cmd)
	if !strings.HasPrefix(m.actionErr, "add: ") || !m.workAdding || m.workText != "x y" {
		t.Errorf("err=%q adding=%v text=%q", m.actionErr, m.workAdding, m.workText)
	}
}

func TestWorkAddNoRepo(t *testing.T) {
	m := wideWork(nil, nil)
	m, _ = press(t, m, "+")
	if m.workAdding || m.actionErr != "no repo selected" {
		t.Errorf("adding=%v err=%q", m.workAdding, m.actionErr)
	}
}

func boardCard(w *fakeWork) Model {
	m := addModel(w)
	m.workFocus, m.workCard = focusBoard, "2026-12-01-fix-login"
	return m
}

func TestWorkDoneConfirm(t *testing.T) {
	w := &fakeWork{}
	m := boardCard(w)
	m, _ = press(t, m, "D")
	if !strings.Contains(m.viewFooter(), "done fix-login?") {
		t.Fatalf("footer = %q", m.viewFooter())
	}
	m, cmd := press(t, m, "y")
	m, cmd = driveCmd(t, m, cmd)
	if len(w.dones) != 1 || w.dones[0] != [2]string{"/home/user/alpha", "2026-12-01-fix-login"} ||
		w.reasons[0] != "dismissed in coop" {
		t.Fatalf("dones=%v reasons=%v", w.dones, w.reasons)
	}
	if pm, ok := cmd().(pollMsg); !ok || !pm.scanned {
		t.Errorf("follow-up poll not scanned")
	}
}

func TestWorkDoneCancelled(t *testing.T) {
	w := &fakeWork{}
	m := boardCard(w)
	m, _ = press(t, m, "D")
	m, cmd := press(t, m, "n")
	if cmd != nil || m.confirmDone != "" || len(w.dones) != 0 {
		t.Errorf("cmd=%v armed=%q dones=%v", cmd != nil, m.confirmDone, w.dones)
	}
}

func TestWorkDropConfirm(t *testing.T) {
	w := &fakeWork{}
	m := boardCard(w)
	m, _ = press(t, m, "X")
	if !strings.Contains(m.viewFooter(), "drop fix-login?") {
		t.Fatalf("footer = %q", m.viewFooter())
	}
	m, cmd := press(t, m, "y")
	m, cmd = driveCmd(t, m, cmd)
	if want := []removeCall{{"/home/user/alpha", "2026-12-01-fix-login", false}}; !reflect.DeepEqual(w.removes, want) {
		t.Fatalf("removes = %v", w.removes)
	}
	if pm, ok := cmd().(pollMsg); !ok || !pm.scanned {
		t.Errorf("follow-up poll not scanned")
	}
}

func TestWorkDropCancelled(t *testing.T) {
	w := &fakeWork{}
	m := boardCard(w)
	m, _ = press(t, m, "X")
	m, cmd := press(t, m, "n")
	if cmd != nil || m.confirmDrop != "" || len(w.removes) != 0 {
		t.Errorf("cmd=%v armed=%q removes=%v", cmd != nil, m.confirmDrop, w.removes)
	}
}

// A card open ledger entries carry asks a second time, naming them, and
// that yes is the force.
func TestWorkDropHeldAsksAgain(t *testing.T) {
	w := &fakeWork{held: 2}
	m := boardCard(w)
	m, _ = press(t, m, "X")
	m, cmd := press(t, m, "y")
	m, cmd = driveCmd(t, m, cmd)
	if cmd != nil || m.actionErr != "" {
		t.Fatalf("cmd=%v actionErr=%q", cmd != nil, m.actionErr)
	}
	if f := m.viewFooter(); !strings.Contains(f, "fix-login has 2 open ledger entries") ||
		!strings.Contains(f, "drop anyway?") {
		t.Fatalf("footer = %q", f)
	}
	m, cmd = press(t, m, "y")
	_, cmd = driveCmd(t, m, cmd)
	want := []removeCall{
		{"/home/user/alpha", "2026-12-01-fix-login", false},
		{"/home/user/alpha", "2026-12-01-fix-login", true},
	}
	if !reflect.DeepEqual(w.removes, want) {
		t.Fatalf("removes = %v", w.removes)
	}
	if pm, ok := cmd().(pollMsg); !ok || !pm.scanned {
		t.Errorf("follow-up poll not scanned")
	}
}

func TestWorkDropRefusesImplementing(t *testing.T) {
	w := &fakeWork{}
	m := boardCard(w)
	m.boards[0].Cards[0].Stage = work.StageImplementing
	m, cmd := press(t, m, "X")
	if cmd != nil || m.confirmDrop != "" || !strings.Contains(m.actionErr, "run in progress") {
		t.Fatalf("cmd=%v armed=%q actionErr=%q", cmd != nil, m.confirmDrop, m.actionErr)
	}
}

func TestWorkDropError(t *testing.T) {
	w := &fakeWork{err: errors.New("run in progress")}
	m := boardCard(w)
	m, _ = press(t, m, "X")
	m, cmd := press(t, m, "y")
	m, _ = driveCmd(t, m, cmd)
	if m.actionErr != "drop: run in progress" {
		t.Fatalf("actionErr = %q", m.actionErr)
	}
}

func TestWorkClickInertWhileConfirming(t *testing.T) {
	m := boardCard(&fakeWork{})
	m.focused = true
	m, _ = press(t, m, "D")
	m, _ = click(t, m, 2, 3)
	if m.workRepo != "/home/user/alpha" || m.confirmDone == "" {
		t.Errorf("repo=%q armed=%q", m.workRepo, m.confirmDone)
	}
}

const (
	launchRepo = "/home/user/sprocket-v2"
	launchSlug = "2026-11-30-fix-login"
)

// launchModel is a hub in work mode with the board focused on one card.
func launchModel(f *fakeTmux, c work.Card, panes []hub.Pane) Model {
	if f.activePane == "" {
		f.activePane = "%7"
	}
	f.panes = panes
	boards := []work.RepoBoard{{Repo: launchRepo, Cards: []work.Card{c}}}
	m := workModel(f, &fakeWork{boards: boards})
	m.boards, m.panes = boards, panes
	m.workMode, m.workFocus = true, focusBoard
	m.workRepo, m.workCard = launchRepo, c.Slug
	m.width, m.height = workNavWidth, 30
	return m
}

func launchCardOf(stage work.Stage) work.Card {
	return work.Card{Slug: launchSlug, Stage: stage}
}

// runLaunch presses enter and runs the command it returns, which must be
// a create.
func runLaunch(t *testing.T, m Model) (Model, createdMsg) {
	t.Helper()
	m, cmd := press(t, m, "enter")
	if cmd == nil {
		t.Fatalf("enter returned no command (actionErr %q)", m.actionErr)
	}
	msg, ok := cmd().(createdMsg)
	if !ok {
		t.Fatalf("enter's command did not create a session")
	}
	return m, msg
}

func TestLaunchInboxCard(t *testing.T) {
	f := &fakeTmux{}
	m, msg := runLaunch(t, launchModel(f, launchCardOf(work.StageInbox), nil))
	if msg.err != nil {
		t.Fatalf("createdMsg.err = %v", msg.err)
	}
	want := [3]string{"sprocket-v2-fix-login", launchRepo,
		"claude '/coop:brainstorm 2026-11-30-fix-login'"}
	if len(f.created) != 1 || f.created[0] != want {
		t.Fatalf("created = %v, want [%v]", f.created, want)
	}
	if got := f.paneOpts["%7/"+hub.CardMarker]; got != launchSlug {
		t.Errorf("card tag = %q, want %q", got, launchSlug)
	}
	if got := f.paneOpts["%7/"+fleet.StepMarker]; got != "brainstorm" {
		t.Errorf("step tag = %q, want brainstorm", got)
	}
	if m.workMode {
		t.Error("launch did not leave work mode")
	}
	if m.pendingSession != "sprocket-v2-fix-login" {
		t.Errorf("pendingSession = %q", m.pendingSession)
	}
}

func TestLaunchPromptByStage(t *testing.T) {
	for stage, want := range map[work.Stage]string{
		work.StageSpecced:      "/coop:plan ",
		work.StagePlanned:      "/coop:sdd ",
		work.StageImplementing: "/coop:sdd ",
	} {
		f := &fakeTmux{}
		runLaunch(t, launchModel(f, launchCardOf(stage), nil))
		if len(f.created) != 1 || f.created[0][2] != "claude '"+want+launchSlug+"'" {
			t.Errorf("%s: created = %v, want %s%s", stage, f.created, want, launchSlug)
		}
	}
	if got := fleet.Prompt(agent.Claude, work.StageReview, launchSlug); got != "" {
		t.Errorf("fleet.Prompt(review) = %q, want none", got)
	}
}

func TestLaunchReviewCardRefuses(t *testing.T) {
	f := &fakeTmux{}
	m, cmd := press(t, launchModel(f, launchCardOf(work.StageReview), nil), "enter")
	if cmd != nil || len(f.created) != 0 {
		t.Fatalf("review card launched: cmd=%v created=%v", cmd != nil, f.created)
	}
	if !strings.Contains(m.actionErr, "/coop:ledger close") {
		t.Errorf("actionErr = %q", m.actionErr)
	}
}

func TestLaunchJumpsToTaggedSession(t *testing.T) {
	f := &fakeTmux{}
	panes := []hub.Pane{
		{ID: "%1", Session: "alpha", Cmd: "claude", Path: "/home/user/alpha"},
		{ID: "%3", Session: "gamma", Cmd: "claude", Path: launchRepo, Card: launchSlug},
	}
	m, cmd := press(t, launchModel(f, launchCardOf(work.StagePlanned), panes), "enter")
	if cmd != nil {
		cmd()
	}
	if len(f.created) != 0 {
		t.Fatalf("jump created a session: %v", f.created)
	}
	if m.selectedID != "%3" || m.workMode {
		t.Errorf("selectedID=%q workMode=%v, want %%3 and sessions mode", m.selectedID, m.workMode)
	}
}

func TestLaunchTagInOtherRepoIsNotAJump(t *testing.T) {
	f := &fakeTmux{}
	panes := []hub.Pane{
		{ID: "%3", Session: "gamma", Cmd: "claude", Path: "/home/user/alpha", Card: launchSlug},
	}
	m := launchModel(f, launchCardOf(work.StagePlanned), panes)
	m.boards = append(m.boards, work.RepoBoard{Repo: "/home/user/alpha"})
	runLaunch(t, m)
	if len(f.created) != 1 {
		t.Errorf("created = %v, want a launch", f.created)
	}
}

func TestLaunchWaitingConfirms(t *testing.T) {
	f := &fakeTmux{}
	c := launchCardOf(work.StageInbox)
	c.After, c.Waiting = "2026-11-29-auth-rework", true
	m := launchModel(f, c, nil)

	m, cmd := press(t, m, "enter")
	foot := m.viewFooter()
	if cmd != nil || !strings.Contains(foot, "fix-login waits on auth-rework") ||
		!strings.Contains(foot, "launch anyway?") {
		t.Fatalf("cmd=%v footer=%q", cmd != nil, foot)
	}
	m, cmd = press(t, m, "n")
	if cmd != nil || m.confirmLaunch != "" || len(f.created) != 0 {
		t.Fatalf("n: cmd=%v armed=%q created=%v", cmd != nil, m.confirmLaunch, f.created)
	}

	m, _ = press(t, m, "enter")
	m, cmd = press(t, m, "y")
	if cmd == nil {
		t.Fatalf("y returned no command (actionErr %q)", m.actionErr)
	}
	cmd()
	if len(f.created) != 1 || m.confirmLaunch != "" {
		t.Errorf("y: created=%v armed=%q", f.created, m.confirmLaunch)
	}
}

func TestLaunchClickInertWhileConfirming(t *testing.T) {
	c := launchCardOf(work.StageInbox)
	c.After, c.Waiting = "2026-11-29-auth-rework", true
	m := launchModel(&fakeTmux{}, c, nil)
	m.focused = true
	m, _ = press(t, m, "enter")
	m, _ = click(t, m, 2, 2)
	if m.confirmLaunch == "" || m.workFocus != focusBoard {
		t.Errorf("click while armed: armed=%q focus=%v", m.confirmLaunch, m.workFocus)
	}
}

func TestLaunchNameUnique(t *testing.T) {
	f := &fakeTmux{}
	panes := []hub.Pane{
		{ID: "%1", Session: "sprocket-v2-fix-login", Cmd: "claude", Path: launchRepo},
	}
	runLaunch(t, launchModel(f, launchCardOf(work.StageInbox), panes))
	if len(f.created) != 1 || f.created[0][0] != "sprocket-v2-fix-login-2" {
		t.Errorf("created = %v, want sprocket-v2-fix-login-2", f.created)
	}
}

func TestLaunchRefusedWhilePending(t *testing.T) {
	f := &fakeTmux{}
	m, _ := runLaunch(t, launchModel(f, launchCardOf(work.StageInbox), nil))

	m, cmd := press(t, m, "w")
	if cmd == nil {
		t.Fatal("w returned no command")
	}
	next, _ := m.Update(cmd())
	m = next.(Model)
	m, _ = press(t, m, "l")
	if c, ok := m.selCard(); !ok || c.Slug != launchSlug {
		t.Fatalf("setup: selCard = %q %v", c.Slug, ok)
	}
	m, cmd = press(t, m, "enter")
	if cmd != nil {
		cmd()
	}
	if len(f.created) != 1 {
		t.Errorf("second launch created: %v", f.created)
	}
	if m.actionErr != "a session is still starting" {
		t.Errorf("actionErr = %q", m.actionErr)
	}
}

// relaunch re-opens the board after a launch and focuses the board column
// with the cursor on slug.
func relaunch(t *testing.T, m Model, slug string) Model {
	t.Helper()
	m, cmd := press(t, m, "w")
	if cmd == nil {
		t.Fatal("w returned no command")
	}
	next, _ := m.Update(cmd())
	m = next.(Model)
	m, _ = press(t, m, "l")
	m.workCard = slug
	if c, ok := m.selCard(); !ok || c.Slug != slug {
		t.Fatalf("setup: selCard = %q %v, want %s", c.Slug, ok, slug)
	}
	return m
}

func TestLaunchOtherCardWhilePending(t *testing.T) {
	f := &fakeTmux{}
	other := work.Card{Slug: "2026-11-30-add-search", Stage: work.StageInbox}
	m := launchModel(f, launchCardOf(work.StageInbox), nil)
	m.boards[0].Cards = append(m.boards[0].Cards, other)
	m, _ = runLaunch(t, m)

	runLaunch(t, relaunch(t, m, other.Slug))
	if len(f.created) != 2 || f.created[1][0] != "sprocket-v2-add-search" {
		t.Errorf("created = %v, want a second launch on add-search", f.created)
	}
}

func TestLaunchSameCardAfterWindow(t *testing.T) {
	f := &fakeTmux{}
	m, _ := runLaunch(t, launchModel(f, launchCardOf(work.StageInbox), nil))
	m.ticks += launchWindow

	runLaunch(t, relaunch(t, m, launchSlug))
	if len(f.created) != 2 {
		t.Errorf("created = %v, want a relaunch once the window passed", f.created)
	}
}

func TestLaunchRecordClearedOnCreateError(t *testing.T) {
	m, _ := runLaunch(t, launchModel(&fakeTmux{}, launchCardOf(work.StageInbox), nil))
	next, _ := m.Update(createdMsg{err: errors.New("boom")})
	if m = next.(Model); m.launchSlug != "" || m.launchRepo != "" {
		t.Errorf("launch record = %q %q, want cleared", m.launchRepo, m.launchSlug)
	}
}

func TestLaunchTagFailureStillCreates(t *testing.T) {
	f := &fakeTmux{unknownOpts: []string{hub.CardMarker}}
	_, msg := runLaunch(t, launchModel(f, launchCardOf(work.StageInbox), nil))
	if msg.err != nil || len(f.created) != 1 {
		t.Errorf("err=%v created=%v, want the session created", msg.err, f.created)
	}
}

func TestLaunchRepinsNav(t *testing.T) {
	f := &fakeTmux{panes: livePanes(), activePane: "%7"}
	boards := []work.RepoBoard{{Repo: launchRepo, Cards: []work.Card{launchCardOf(work.StageInbox)}}}
	m := previewWork(t, f, boards)
	m.selfPane, m.width = "%0", workNavWidth
	m.workRepo, m.workCard = launchRepo, launchSlug

	m, cmd := press(t, m, "enter")
	m, cmd = driveCmd(t, m, cmd) // createdMsg → poll
	m, cmd = driveCmd(t, m, cmd) // pollMsg → resizeSelf
	if cmd == nil {
		t.Fatal("poll after a launch did not re-pin")
	}
	cmd()
	if len(f.paneResizes) != 1 || f.paneResizes[0] != "%0 48" {
		t.Errorf("paneResizes = %v, want [%%0 48]", f.paneResizes)
	}
	if m.repin {
		t.Error("repin still set")
	}
}

// Parked cards sit under one PARKED heading after every open card, whatever
// their stage, and show their age where an open card shows its detail.
func TestWorkViewParked(t *testing.T) {
	boards := []work.RepoBoard{{Repo: "/home/user/sprocket-v2", Cards: []work.Card{
		{Slug: "2026-12-01-footer-stale", Stage: work.StageInbox},
		{Slug: "2026-10-22-sqlite-export", Stage: work.StagePlanned, Detail: "7 tasks",
			Parked: true, ParkedOn: "2026-10-22"},
		{Slug: "2026-11-29-theme-support", Stage: work.StageInbox, Parked: true, ParkedOn: "2026-11-29"},
		{Slug: "2026-11-01-undated", Stage: work.StageInbox, Parked: true},
	}}}
	m := wideWork(boards, nil)
	m.now = func() time.Time { return time.Date(2026, 12, 2, 9, 0, 0, 0, time.Local) }
	v := m.viewWork()
	inbox, parked := strings.Index(v, "INBOX"), strings.Index(v, "PARKED")
	if inbox < 0 || parked < inbox || strings.Index(v, "sqlite-export") < parked {
		t.Fatalf("parked section not last:\n%s", v)
	}
	if strings.Contains(v, "PLANNED") {
		t.Errorf("a parked planned card drew a PLANNED heading:\n%s", v)
	}
	if l := lineWith(t, v, "sqlite-export"); !strings.Contains(l, "41d") || strings.Contains(l, "7 tasks") {
		t.Errorf("parked row = %q, want 41d and not its Detail", l)
	}
	if l := lineWith(t, v, "theme-support"); !strings.Contains(l, " 3d") {
		t.Errorf("parked row = %q, want 3d", l)
	}
	l := lineWith(t, v, "undated")
	if rest := l[strings.Index(l, "undated")+len("undated"):]; strings.ContainsAny(rest, "0123456789") {
		t.Errorf("undated row = %q, want no age", l)
	}
}

func TestWorkParkToggle(t *testing.T) {
	w := &fakeWork{}
	m := boardCard(w)
	m, cmd := press(t, m, "P")
	m, cmd = driveCmd(t, m, cmd)
	if len(w.parks) != 1 || w.parks[0] != [2]string{"/home/user/alpha", "2026-12-01-fix-login"} || len(w.unparks) != 0 {
		t.Fatalf("parks=%v unparks=%v", w.parks, w.unparks)
	}
	if pm, ok := cmd().(pollMsg); !ok || !pm.scanned {
		t.Errorf("follow-up poll not scanned")
	}

	m.boards[0].Cards[0].Parked = true
	m, cmd = press(t, m, "P")
	driveCmd(t, m, cmd)
	if len(w.unparks) != 1 || w.unparks[0] != [2]string{"/home/user/alpha", "2026-12-01-fix-login"} {
		t.Fatalf("unparks=%v", w.unparks)
	}
}

func TestWorkParkError(t *testing.T) {
	w := &fakeWork{err: errors.New("fix-login is review; only cards not yet started can be parked")}
	m := boardCard(w)
	m, cmd := press(t, m, "P")
	m, _ = driveCmd(t, m, cmd)
	if m.actionErr != "park: fix-login is review; only cards not yet started can be parked" {
		t.Fatalf("actionErr = %q", m.actionErr)
	}
}

// p cycles normal → high → low → normal with no confirm, since the next
// press moves it on again.
func TestWorkPriorityKeyCycles(t *testing.T) {
	for _, tc := range []struct{ from, want string }{
		{"", "high"}, {"high", "low"}, {"low", "normal"},
	} {
		w := &fakeWork{}
		m := boardCard(w)
		m.boards[0].Cards[0].Priority = tc.from
		m, cmd := press(t, m, "p")
		m, cmd = driveCmd(t, m, cmd)
		want := [][3]string{{"/home/user/alpha", "2026-12-01-fix-login", tc.want}}
		if !reflect.DeepEqual(w.levels, want) {
			t.Fatalf("from %q: levels = %v, want %v", tc.from, w.levels, want)
		}
		if pm, ok := cmd().(pollMsg); !ok || !pm.scanned {
			t.Errorf("from %q: follow-up poll not scanned", tc.from)
		}
	}

	w := &fakeWork{}
	m := addModel(w)
	m.workFocus = focusBoard
	m.boards[0].Cards = nil
	if _, cmd := press(t, m, "p"); cmd != nil || len(w.levels) != 0 {
		t.Errorf("p with no card: cmd=%v levels=%v", cmd != nil, w.levels)
	}
}

func TestWorkPriorityError(t *testing.T) {
	w := &fakeWork{err: errors.New("fix-login is done")}
	m := boardCard(w)
	m, cmd := press(t, m, "p")
	m, _ = driveCmd(t, m, cmd)
	if m.actionErr != "priority: fix-login is done" {
		t.Fatalf("actionErr = %q", m.actionErr)
	}
}

func TestWorkTitlePrompt(t *testing.T) {
	w := &fakeWork{}
	m := boardCard(w)
	m.boards[0].Cards[0].Name = "Login fix"
	m, _ = press(t, m, "t")
	if !m.workTitling || m.workText != "Login fix" {
		t.Fatalf("titling=%v text=%q", m.workTitling, m.workText)
	}
	if foot := m.viewFooter(); !strings.Contains(foot, "title fix-login: Login fix") {
		t.Fatalf("footer = %q", foot)
	}
	// The prompt owns the keyboard: these are text, not commands.
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	m = typeText(t, next.(Model), "x qwp")
	if cmd != nil || !m.workMode || !m.workTitling || m.confirmQuit || len(w.levels) != 0 {
		t.Fatalf("keys escaped the prompt: mode=%v titling=%v quit=%v levels=%v",
			m.workMode, m.workTitling, m.confirmQuit, w.levels)
	}
	if m.workText != "Login fix qwp" {
		t.Fatalf("text = %q", m.workText)
	}
	m, cmd = press(t, m, "enter")
	m, cmd = driveCmd(t, m, cmd)
	want := [][3]string{{"/home/user/alpha", "2026-12-01-fix-login", "Login fix qwp"}}
	if !reflect.DeepEqual(w.titles, want) {
		t.Fatalf("titles = %v", w.titles)
	}
	if m.workTitling || m.workText != "" {
		t.Errorf("prompt still up: titling=%v text=%q", m.workTitling, m.workText)
	}
	if pm, ok := cmd().(pollMsg); !ok || !pm.scanned {
		t.Errorf("follow-up poll not scanned")
	}
}

func TestWorkTitleErrorKeepsPrompt(t *testing.T) {
	w := &fakeWork{err: errors.New("invalid title")}
	m := boardCard(w)
	m, _ = press(t, m, "t")
	m = typeText(t, m, "Short")
	m, cmd := press(t, m, "enter")
	m, _ = driveCmd(t, m, cmd)
	if m.actionErr != "title: invalid title" || !m.workTitling || m.workText != "Short" {
		t.Errorf("err=%q titling=%v text=%q", m.actionErr, m.workTitling, m.workText)
	}
}

func TestWorkTitleEscAndBlank(t *testing.T) {
	w := &fakeWork{}
	m := boardCard(w)
	m, _ = press(t, m, "t")
	m = typeText(t, m, "  ")
	m, cmd := press(t, m, "enter")
	if cmd != nil || !m.workTitling {
		t.Fatalf("blank enter: cmd=%v titling=%v", cmd != nil, m.workTitling)
	}
	m, cmd = press(t, m, "esc")
	if cmd != nil || m.workTitling || m.workText != "" || len(w.titles) != 0 || !m.workMode {
		t.Errorf("esc: cmd=%v titling=%v text=%q titles=%v mode=%v",
			cmd != nil, m.workTitling, m.workText, w.titles, m.workMode)
	}
}

func TestWorkBoardRowShowsTitleAndPriority(t *testing.T) {
	boards := []work.RepoBoard{{Repo: "/home/user/sprocket-v2", Cards: []work.Card{
		{Slug: "2026-12-01-image-gc", Stage: work.StageInbox, Name: "Toolbox image cleanup",
			Priority: "high"},
		{Slug: "2026-12-01-footer-stale", Stage: work.StageInbox, Priority: "low"},
		{Slug: "2026-12-01-theme-support", Stage: work.StageInbox},
	}}}
	m := wideWork(boards, nil)
	m.workFocus = focusBoard
	v := m.viewWork()
	if strings.Contains(v, "image-gc") {
		t.Errorf("titled card drew its slug:\n%s", v)
	}
	for text, mark := range map[string]string{
		"Toolbox image cleanup": "↑", "footer-stale": "↓", "theme-support": " ",
	} {
		l := lineWith(t, v, text)
		i := strings.Index(l, text)
		before := []rune(l[:i])
		if got := string(before[len(before)-1]); got != mark {
			t.Errorf("row %q: marker %q, want %q", l, got, mark)
		}
	}
	for i, l := range strings.Split(v, "\n") {
		if w := lipgloss.Width(l); w != workNavWidth {
			t.Errorf("line %d is %d wide, want %d: %q", i, w, workNavWidth, l)
		}
	}
}

func TestWorkHintsNamePriorityAndTitle(t *testing.T) {
	m := boardCard(&fakeWork{})
	for _, hints := range [][]string{m.workHints(), func() []string { m.showHelp = true; return m.workHints() }()} {
		for _, want := range []string{"p priority", "t title"} {
			if !slices.Contains(hints, want) {
				t.Errorf("hints %v lack %q", hints, want)
			}
		}
	}
}

// Launching a parked card asks first, and a yes unparks it on the way,
// so a card being worked on is back in the counts.
func TestLaunchParkedConfirms(t *testing.T) {
	f := &fakeTmux{}
	c := launchCardOf(work.StageInbox)
	c.Parked = true
	m := launchModel(f, c, nil)
	w := &fakeWork{}
	m.work = w.store()

	m, cmd := press(t, m, "enter")
	if foot := m.viewFooter(); cmd != nil || !strings.Contains(foot, "fix-login is parked — unpark and launch?") {
		t.Fatalf("cmd=%v footer=%q", cmd != nil, foot)
	}
	m, cmd = press(t, m, "n")
	if cmd != nil || len(w.unparks) != 0 || len(f.created) != 0 {
		t.Fatalf("n: cmd=%v unparks=%v created=%v", cmd != nil, w.unparks, f.created)
	}

	m, _ = press(t, m, "enter")
	_, cmd = press(t, m, "y")
	if cmd == nil {
		t.Fatal("y returned no command")
	}
	if _, ok := cmd().(createdMsg); !ok {
		t.Fatal("y's command did not create a session")
	}
	if len(w.unparks) != 1 || w.unparks[0] != [2]string{launchRepo, launchSlug} || len(f.created) != 1 {
		t.Fatalf("unparks=%v created=%v", w.unparks, f.created)
	}
}

// A finished session reads ⊘ whether or not it has been seen, but a
// status that needs attention still wins: the mark only says the skill
// ended, not that nothing has happened since.
func TestNavFinishedRows(t *testing.T) {
	m := New(&fakeTmux{}, nil, "roost", "cc", "", "claude", nil, nil, nil, 0)
	m.panes = []hub.Pane{
		{Session: "a", ID: "%1", Title: "idle-done", Status: hub.StatusIdle, Finished: true},
		{Session: "b", ID: "%2", Title: "unseen-done", Status: hub.StatusDone, Finished: true},
		{Session: "c", ID: "%3", Title: "busy-again", Status: hub.StatusWorking, Finished: true},
		{Session: "d", ID: "%4", Title: "plain-idle", Status: hub.StatusIdle},
	}
	m.width = navWidth
	nav := m.viewNav()
	for title, glyph := range map[string]string{
		"idle-done": "⊘", "unseen-done": "⊘", "busy-again": "●", "plain-idle": "○",
	} {
		if l := lineWith(t, nav, title); !strings.Contains(l, glyph+"  "+title) {
			t.Errorf("row %q = %q, want glyph %s", title, l, glyph)
		}
	}
	if !strings.Contains(nav, "4 sessions · 2 finished") {
		t.Errorf("header lacks the finished count:\n%s", nav)
	}
	if lipgloss.Width(finishedGlyph) != 1 {
		t.Errorf("finishedGlyph %q is %d cells wide, want 1", finishedGlyph, lipgloss.Width(finishedGlyph))
	}
}

func TestWorkViewFinishedCarrier(t *testing.T) {
	repo := "/home/user/sprocket-v2"
	boards := []work.RepoBoard{{Repo: repo, Cards: []work.Card{
		{Slug: "2026-12-01-all-done", Stage: work.StageReview},
		{Slug: "2026-12-01-one-live", Stage: work.StageReview},
	}}}
	panes := []hub.Pane{
		{ID: "%1", Session: "a", Path: repo, Card: "2026-12-01-all-done", Status: hub.StatusIdle, Finished: true},
		{ID: "%2", Session: "b", Path: repo, Card: "2026-12-01-one-live", Status: hub.StatusIdle, Finished: true},
		{ID: "%3", Session: "c", Path: repo, Card: "2026-12-01-one-live", Status: hub.StatusIdle},
	}
	v := wideWork(boards, panes).viewWork()
	// The repo column shares the line and has a live mark of its own.
	card := func(sub string) string {
		_, after, _ := strings.Cut(lineWith(t, v, sub), "││")
		return after
	}
	if l := card("all-done"); !strings.Contains(l, "⊘") || strings.Contains(l, "●") {
		t.Errorf("all-finished row = %q, want ⊘", l)
	}
	if l := card("one-live"); !strings.Contains(l, "●") {
		t.Errorf("row with an unfinished carrier = %q, want ●", l)
	}
}

func bothAgents(m Model) Model {
	return m.WithAgents(agent.Set{Claude: "claude", Codex: "codex"}, wrapCodexTest)
}

// wrapCodexTest leaves a mark, so a Codex choice launched as a Claude
// session shows.
func wrapCodexTest(_, cmd string) string { return "wrap-codex " + cmd }

func TestLaunchCardAsksAgent(t *testing.T) {
	f := &fakeTmux{}
	m := bothAgents(launchModel(f, launchCardOf(work.StageSpecced), nil))

	m, cmd := press(t, m, "enter")
	foot := m.viewFooter()
	if cmd != nil || len(f.created) != 0 {
		t.Fatalf("enter created a session before asking: cmd=%v created=%v", cmd != nil, f.created)
	}
	for _, want := range []string{"start with claude or codex?", "c claude", "x codex", "enter claude", "esc cancel"} {
		if !strings.Contains(foot, want) {
			t.Errorf("footer lacks %q:\n%s", want, foot)
		}
	}

	m2, cmd := press(t, m, "x")
	if cmd == nil {
		t.Fatalf("x returned no command (actionErr %q)", m2.actionErr)
	}
	cmd()
	if len(f.created) != 1 || f.created[0][2] != "wrap-codex codex '$coop-plan "+launchSlug+"'" {
		t.Fatalf("x created %v, want codex $coop-plan", f.created)
	}
	if got := f.paneOpts["%7/"+hub.CardMarker]; got != launchSlug {
		t.Errorf("card tag = %q, want %q", got, launchSlug)
	}
	if got := f.paneOpts["%7/"+hub.AgentMarker]; got != "codex" {
		t.Errorf("agent tag = %q, want codex", got)
	}

	f.created, f.paneOpts = nil, nil
	m2, cmd = press(t, m, "c")
	cmd()
	if got := f.paneOpts["%7/"+hub.AgentMarker]; got != "" {
		t.Errorf("agent tag on a claude session = %q, want none", got)
	}
	if len(f.created) != 1 || f.created[0][2] != "claude '/coop:plan "+launchSlug+"'" {
		t.Fatalf("c created %v, want claude", f.created)
	}

	f.created = nil
	m2, cmd = press(t, m, "enter")
	cmd()
	if len(f.created) != 1 || !strings.HasPrefix(f.created[0][2], "claude ") {
		t.Fatalf("enter created %v, want the remembered claude", f.created)
	}

	f.created = nil
	m2, cmd = press(t, m, "q")
	if cmd != nil || len(f.created) != 0 || m2.confirmAgent != "" {
		t.Errorf("other key: cmd=%v created=%v armed=%q", cmd != nil, f.created, m2.confirmAgent)
	}
}

func TestLaunchCardAgentAfterConfirm(t *testing.T) {
	f := &fakeTmux{}
	c := launchCardOf(work.StageSpecced)
	c.Parked = true
	m := bothAgents(launchModel(f, c, nil))
	w := &fakeWork{}
	var unparked []string
	st := w.store()
	st.Unpark = func(repo, slug string) error { unparked = append(unparked, slug); return nil }
	m = m.WithWork(st)

	m, _ = press(t, m, "enter")
	if m.confirmLaunch == "" || m.confirmAgent != "" {
		t.Fatalf("want the unpark question first: launch=%q agent=%q", m.confirmLaunch, m.confirmAgent)
	}
	m, cmd := press(t, m, "y")
	if cmd != nil || m.confirmAgent == "" {
		t.Fatalf("y should ask for the agent: cmd=%v agent=%q", cmd != nil, m.confirmAgent)
	}
	if len(unparked) != 0 {
		t.Fatalf("unparked before a provider was chosen: %v", unparked)
	}
	m, cmd = press(t, m, "x")
	if cmd == nil {
		t.Fatalf("x returned no command (actionErr %q)", m.actionErr)
	}
	cmd()
	if len(unparked) != 1 || len(f.created) != 1 {
		t.Errorf("unparked=%v created=%v", unparked, f.created)
	}
	if len(f.created) == 1 && !strings.HasPrefix(f.created[0][2], "wrap-codex ") || f.paneOpts["%7/"+hub.AgentMarker] != "codex" {
		t.Errorf("not a codex session: created=%v opts=%v", f.created, f.paneOpts)
	}
}

func TestLaunchCardOneAgent(t *testing.T) {
	f := &fakeTmux{}
	m := launchModel(f, launchCardOf(work.StageSpecced), nil)
	m = m.WithAgents(agent.Set{Codex: "codex"}, wrapCodexTest)
	m, _ = runLaunch(t, m)
	if m.confirmAgent != "" || len(f.created) != 1 || f.created[0][2] != "wrap-codex codex '$coop-plan "+launchSlug+"'" {
		t.Errorf("created=%v armed=%q", f.created, m.confirmAgent)
	}
	if got := f.paneOpts["%7/"+hub.AgentMarker]; got != "codex" {
		t.Errorf("agent tag = %q, want codex", got)
	}
}

func TestLaunchCardJumpNeverAsks(t *testing.T) {
	f := &fakeTmux{}
	panes := []hub.Pane{{ID: "%1", Session: "sprocket-v2-fix-login", Cmd: "claude", Path: launchRepo, Card: launchSlug}}
	m := bothAgents(launchModel(f, launchCardOf(work.StageSpecced), panes))
	m, _ = press(t, m, "enter")
	if m.confirmAgent != "" || len(f.created) != 0 || m.workMode {
		t.Errorf("armed=%q created=%v workMode=%v", m.confirmAgent, f.created, m.workMode)
	}
}

func TestLaunchCardRemembers(t *testing.T) {
	f := &fakeTmux{}
	m := bothAgents(launchModel(f, launchCardOf(work.StageSpecced), nil))
	m, _ = press(t, m, "enter")
	m, _ = press(t, m, "x")
	m.workMode = true
	m.launchSlug = ""
	m, _ = press(t, m, "enter")
	if foot := m.viewFooter(); !strings.Contains(foot, "enter codex") {
		t.Errorf("footer should offer enter codex:\n%s", foot)
	}
}

func TestLaunchCardNoAgent(t *testing.T) {
	f := &fakeTmux{}
	m := launchModel(f, launchCardOf(work.StageSpecced), nil)
	m = m.WithAgents(agent.Set{}, func(_, cmd string) string { return cmd })
	m, cmd := press(t, m, "enter")
	if cmd != nil || len(f.created) != 0 || m.actionErr != "neither claude nor codex is on PATH" {
		t.Errorf("cmd=%v created=%v actionErr=%q", cmd != nil, f.created, m.actionErr)
	}
}

func TestLaunchClickInertWhileAskingAgent(t *testing.T) {
	m := bothAgents(launchModel(&fakeTmux{}, launchCardOf(work.StageSpecced), nil))
	m.focused = true
	m, _ = press(t, m, "enter")
	m, _ = click(t, m, 2, 2)
	if m.confirmAgent == "" || m.workFocus != focusBoard {
		t.Errorf("click while asking: armed=%q focus=%v", m.confirmAgent, m.workFocus)
	}
}

// The frame between workOpenMsg and the resize landing draws the wide
// layout at the session nav's width, where a card's right-hand text can
// leave the slug no columns at all.
func TestWorkViewBeforeResizeLands(t *testing.T) {
	m := workModel(&fakeTmux{panes: testPanes()}, nil)
	m.width, m.height = navWidth, 40
	m.boards = []work.RepoBoard{{Repo: "/home/user/sprocket-v2", Cards: []work.Card{
		{Slug: "2026-12-01-toolbox-v2", Stage: work.StagePlanned},
		{Slug: "2026-12-01-revisit-shim", Stage: work.StageInbox,
			After: "2026-12-01-toolbox-v2-follow-up", Waiting: true},
	}}}
	next, _ := m.Update(workOpenMsg{cols: 250})
	for w := 0; w <= workNavMax; w++ {
		m := next.(Model)
		m.width = w
		m.View()
	}
}
