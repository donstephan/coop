package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	ansitrunc "github.com/muesli/reflow/truncate"

	"coop/internal/agent"
	"coop/internal/fleet"
	"coop/internal/hub"
	"coop/internal/work"
)

// WorkStore is the work store as the TUI sees it; nil disables work mode.
type WorkStore struct {
	Boards func(repos []string) []work.RepoBoard
	Add    func(repo, text string) error
	Done   func(repo, slug, reason string) error
	// Remove deletes a card; it returns a *work.HeldError when open ledger
	// entries carry the card and force is false.
	Remove func(repo, slug string, force bool) error
	// Park and Unpark set and clear a card's decided "not now".
	Park   func(repo, slug string) error
	Unpark func(repo, slug string) error
	// Priority sets a card's level ("high", "normal" or "low"); Title its
	// short title.
	Priority func(repo, slug, level string) error
	Title    func(repo, slug, title string) error
	// Coop is the running binary, which renders a card file as markdown
	// in the preview (hub.ViewFileCmd); "" pages the raw text instead.
	Coop string
}

// scanEvery is how many poll ticks pass between work store scans: the
// scan reads every repo's cards, which the 1-second path must not pay for.
const scanEvery = 5

// WithWork injects the work store. A setter rather than another New
// parameter, so existing callers stay as they are.
func (m Model) WithWork(w *WorkStore) Model {
	m.work = w
	return m
}

// workRepos is the set of repos to scan: the configured ones, then the
// repo root of every watched session, de-duplicated in first-seen order.
// A configured entry resolves to its repo root like a pane's path does,
// so a subdirectory shares its repo's board; one in no repo (not cloned
// yet) keeps its cleaned path and shows as an empty board. A pane whose
// path is in no repo is skipped. roots maps each pane path that is in a
// repo to that repo's root, so the session list can find a heading's
// board without walking the filesystem itself.
func workRepos(config []string, panes []hub.Pane) (out []string, roots map[string]string) {
	roots = map[string]string{}
	seen := map[string]bool{}
	add := func(r string) {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	for _, r := range config {
		if root, err := work.RepoRoot(r); err == nil {
			add(root)
		} else {
			add(filepath.Clean(r))
		}
	}
	for _, p := range panes {
		if p.Path == "" {
			continue
		}
		if r, err := work.RepoRoot(p.Path); err == nil {
			add(r)
			roots[p.Path] = r
		}
	}
	return out, roots
}

// workTotals sums review and inbox counts across every scanned repo.
func (m Model) workTotals() (review, inbox int) {
	for _, b := range m.boards {
		review += b.Counts.Review
		inbox += b.Counts.Inbox
	}
	return review, inbox
}

// headerCounts is the sessions header: the session count, always, then
// the cross-repo review and inbox totals when they are non-zero.
func (m Model) headerCounts() string {
	s := fmt.Sprintf("%d sessions", m.sessionCount())
	finished := 0
	for _, p := range m.panes {
		if isFinished(p) {
			finished++
		}
	}
	if finished > 0 {
		s += fmt.Sprintf(" · %d finished", finished)
	}
	if c := countsText(m.workTotals()); c != "" {
		s += " · " + c
	}
	return s
}

// countsText is "1 review · 3 inbox", leaving out a zero count.
func countsText(review, inbox int) string {
	var parts []string
	if review > 0 {
		parts = append(parts, fmt.Sprintf("%d review", review))
	}
	if inbox > 0 {
		parts = append(parts, fmt.Sprintf("%d inbox", inbox))
	}
	return strings.Join(parts, " · ")
}

// repoCounts is the counts for the repo a pane path is in, "" until a
// scan has resolved that path.
func (m Model) repoCounts(path string) string {
	root, ok := m.paneRoots[path]
	if !ok {
		return ""
	}
	for _, b := range m.boards {
		if b.Repo == root {
			return countsText(b.Counts.Review, b.Counts.Inbox)
		}
	}
	return ""
}

// Work-mode geometry: the wide nav is at least a 28-column repo box
// beside a 44-column board box, and it is only worth taking when the
// preview still gets minPreview columns beside it (plus the split's
// divider). A wider window gives it two fifths of its width, up to
// workNavMax, shared evenly between the two boxes.
const (
	workNavWidth  = 72
	workNavMax    = 110
	workRepoCols  = 28
	workBoardCols = 44
	minPreview    = 40
)

// workNavFor is the wide nav's width for a window cols wide.
func workNavFor(cols int) int {
	return min(max(cols*2/5, workNavWidth), workNavMax)
}

// workRepoWidth is the repo box's width when the nav is drawn width wide:
// the floor plus half of whatever the nav has beyond its own.
func workRepoWidth(width int) int {
	return workRepoCols + max(width-workNavWidth, 0)/2
}

// workFocus is the board column the keys drive.
type workFocus int

const (
	focusRepos workFocus = iota
	focusBoard
)

// workOpenMsg carries the window's width as measured when w was pressed;
// 0 when it could not be measured, which reads as narrow.
type workOpenMsg struct{ cols int }

// workOpenCmd measures the window — the nav plus the divider plus the
// live pane — so work mode can choose the wide or the narrow layout.
// Narrowness is decided here only: a later resize re-pins to navCols()
// without re-measuring.
func (m Model) workOpenCmd() tea.Cmd {
	tm, live, width := m.tmux, m.livePane, m.width
	return func() tea.Msg {
		if live == "" {
			return workOpenMsg{cols: width}
		}
		w, _, err := tm.PaneSize(live)
		if err != nil {
			return workOpenMsg{}
		}
		return workOpenMsg{cols: width + 1 + w}
	}
}

// leaveWork returns to the session list, handing the nav back its
// session width; resizedMsg chains into the retarget when it pins.
func (m Model) leaveWork() (Model, tea.Cmd) {
	m.workMode = false
	if cmd := m.resizeSelf(); cmd != nil {
		return m, cmd
	}
	return m, m.retarget()
}

// selBoardIdx is the index of the selected repo's board: the one named
// by workRepo, else the first; -1 when there are no boards.
func (m Model) selBoardIdx() int {
	for i, b := range m.boards {
		if b.Repo == m.workRepo {
			return i
		}
	}
	if len(m.boards) == 0 {
		return -1
	}
	return 0
}

// selBoard is the selected repo's board, falling back to the first when
// the selected repo has left the scan; false when there are none.
func (m Model) selBoard() (work.RepoBoard, bool) {
	i := m.selBoardIdx()
	if i < 0 {
		return work.RepoBoard{}, false
	}
	return m.boards[i], true
}

// selCardIdx is the index of the selected card in the selected board:
// the first card while the repo column has focus, else the card named by
// workCard, else the first; -1 when the board is empty.
func (m Model) selCardIdx() int {
	b, ok := m.selBoard()
	if !ok || len(b.Cards) == 0 {
		return -1
	}
	if m.workFocus == focusBoard {
		for i, c := range b.Cards {
			if c.Slug == m.workCard {
				return i
			}
		}
	}
	return 0
}

// selCard is the card the board's selection rests on.
func (m Model) selCard() (work.Card, bool) {
	i := m.selCardIdx()
	if i < 0 {
		return work.Card{}, false
	}
	b, _ := m.selBoard()
	return b.Cards[i], true
}

// handleWorkKey drives the board. The bool is false only for the keys
// that keep their sessions-mode meaning (quit, help, message scroll);
// every other key is consumed, so digits, backspace and / can never
// reach a session from the board.
func (m Model) handleWorkKey(msg tea.KeyMsg) (Model, tea.Cmd, bool) {
	switch msg.String() {
	case "q", "ctrl+c", "?", "pgup", "pgdown":
		return m, nil, false
	case "+":
		b, ok := m.selBoard()
		if !ok {
			m.actionErr = "no repo selected"
			return m, nil, true
		}
		m.workRepo, m.workAddRepo = b.Repo, b.Repo
		m.workAdding, m.workText = true, ""
		return m, nil, true
	case "w":
		next, cmd := m.leaveWork()
		return next, cmd, true
	}
	if m.workFocus == focusRepos {
		switch msg.String() {
		case "up", "k", "down", "j":
			i := m.selBoardIdx()
			if i < 0 {
				return m, nil, true
			}
			if msg.String() == "up" || msg.String() == "k" {
				i = max(0, i-1)
			} else {
				i = min(len(m.boards)-1, i+1)
			}
			m.workRepo, m.workCard = m.boards[i].Repo, ""
			return m, m.retarget(), true
		case "right", "l", "enter":
			m.workFocus = focusBoard
			// Pin the repo, or a rescan that re-sorts the boards moves
			// the board out from under enter and D.
			if b, ok := m.selBoard(); ok {
				m.workRepo = b.Repo
			}
			return m, m.retarget(), true
		case "esc":
			next, cmd := m.leaveWork()
			return next, cmd, true
		}
		return m, nil, true
	}
	switch msg.String() {
	case "enter":
		c, ok := m.selCard()
		if !ok {
			return m, nil, true
		}
		b, _ := m.selBoard()
		next, cmd := m.launchCard(c, b.Repo, false, "")
		return next, cmd, true
	case "D":
		if c, ok := m.selCard(); ok {
			b, _ := m.selBoard()
			m.confirmDone, m.confirmDoneRepo = c.Slug, b.Repo
		}
		return m, nil, true
	case "P":
		// No confirm: the same key undoes it.
		if c, ok := m.selCard(); ok {
			b, _ := m.selBoard()
			return m, m.workParkCmd(b.Repo, c.Slug, !c.Parked), true
		}
		return m, nil, true
	case "p":
		// No confirm either: the next press moves it on again.
		if c, ok := m.selCard(); ok {
			b, _ := m.selBoard()
			return m, m.workPriorityCmd(b.Repo, c.Slug, nextPriority(c.Priority)), true
		}
		return m, nil, true
	case "t":
		if c, ok := m.selCard(); ok {
			b, _ := m.selBoard()
			m.workTitling, m.workTitleRepo, m.workTitleSlug = true, b.Repo, c.Slug
			m.workText = c.Name
		}
		return m, nil, true
	case "X":
		if c, ok := m.selCard(); ok {
			b, _ := m.selBoard()
			// Refused before asking: the store would refuse it anyway.
			if c.Stage == work.StageImplementing {
				m.actionErr = work.ShortSlug(c.Slug) + " has a run in progress — delete its run.md to abandon it"
				return m, nil, true
			}
			m.confirmDrop, m.confirmDropRepo, m.confirmDropHeld = c.Slug, b.Repo, 0
		}
		return m, nil, true
	case "up", "k", "down", "j":
		i := m.selCardIdx()
		if i < 0 {
			return m, nil, true
		}
		b, _ := m.selBoard()
		if msg.String() == "up" || msg.String() == "k" {
			i = max(0, i-1)
		} else {
			i = min(len(b.Cards)-1, i+1)
		}
		m.workRepo, m.workCard = b.Repo, b.Cards[i].Slug
		return m, m.retarget(), true
	case "left", "h", "esc":
		m.workFocus = focusRepos
		return m, m.retarget(), true
	}
	return m, nil, true
}

// repoOf is the scanned repo a path belongs to: the longest board Repo
// equal to it or a parent of it at a path boundary, "" if none. Every
// live pane's repo root is in the scanned set, so this resolves a pane's
// repo without touching the filesystem.
func repoOf(path string, boards []work.RepoBoard) string {
	best := ""
	for _, b := range boards {
		r := b.Repo
		if r == "" || len(r) <= len(best) {
			continue
		}
		if path == r || strings.HasPrefix(path, strings.TrimSuffix(r, "/")+"/") {
			best = r
		}
	}
	return best
}

// cardSession is the ID of a live pane working on the card slug in repo,
// "" if none.
func cardSession(panes []hub.Pane, boards []work.RepoBoard, repo, slug string) string {
	if slug == "" {
		return ""
	}
	for _, p := range panes {
		if p.Card == slug && repoOf(p.Path, boards) == repo {
			return p.ID
		}
	}
	return ""
}

// cardMark is a board card's live mark: ● while any session on it has
// work left, a faint ⊘ once every one has finished, blank with none.
func cardMark(panes []hub.Pane, boards []work.RepoBoard, repo, slug string) string {
	mark := " "
	for _, p := range panes {
		if p.Card != slug || repoOf(p.Path, boards) != repo {
			continue
		}
		if !isFinished(p) {
			return "●"
		}
		mark = finishedStyle.Render(finishedGlyph)
	}
	return mark
}

// findCard is the card slug in repo's board as of the latest scan.
func (m Model) findCard(repo, slug string) (work.Card, bool) {
	for _, b := range m.boards {
		if b.Repo != repo {
			continue
		}
		for _, c := range b.Cards {
			if c.Slug == slug {
				return c, true
			}
		}
	}
	return work.Card{}, false
}

// launchQuestion is the confirm a waiting or parked card's launch asks.
// Parked wins: it is the decision the human made themselves.
func (m Model) launchQuestion() string {
	short := work.ShortSlug(m.confirmLaunch)
	c, ok := m.findCard(m.confirmLaunchRepo, m.confirmLaunch)
	if ok && c.Parked {
		return short + " is parked — unpark and launch?"
	}
	after := ""
	if ok {
		after = work.ShortSlug(c.After)
	}
	return short + " waits on " + after + " — launch anyway?"
}

// agentQuestion is the confirm a card launch asks when both agents are
// installed.
func (m Model) agentQuestion() string {
	return "start with claude or codex?"
}

// agentKeys are the hints beside agentQuestion; enter names the
// remembered choice.
func (m Model) agentKeys() []string {
	return []string{"c claude", "x codex", "enter " + string(m.pickedAgent()), "esc cancel"}
}

// launchWindow is how many ticks a launched card refuses a second
// launch while its session has yet to appear. Bounded, because a session
// that exits before the first poll never appears and would otherwise
// block that card for good.
const launchWindow = 10

// launchCard is enter on a card: jump to the session already on it, or
// start one on its next step and tag the pane with the card. Never a
// second session on a card — a launch still starting has no tag to find
// yet, so the card just launched refuses for launchWindow ticks; every
// other card launches.
func (m Model) launchCard(c work.Card, repo string, confirmed bool, kind agent.Kind) (Model, tea.Cmd) {
	short := work.ShortSlug(c.Slug)
	if m.launchSlug == c.Slug && m.launchRepo == repo && m.ticks-m.launchTick < launchWindow {
		m.actionErr = "a session is still starting"
		return m, nil
	}
	if id := cardSession(m.panes, m.boards, repo, c.Slug); id != "" {
		m.selectedID = id
		return m.leaveWork()
	}
	if (c.Waiting || c.Parked) && !confirmed {
		m.confirmLaunch, m.confirmLaunchRepo = c.Slug, repo
		return m, nil
	}
	if c.Stage == work.StageReview {
		m.actionErr = short + " is in review — waiting on your commit and /coop:ledger close"
		return m, nil
	}
	if fleet.StepOf(c.Stage) == "" {
		return m, nil
	}
	if kind == "" {
		switch ks := m.agents.Kinds(); len(ks) {
		case 0:
			m.actionErr = "neither claude nor codex is on PATH"
			return m, nil
		case 1:
			kind = ks[0]
		default:
			// Asked last, so a card that cannot launch never asks, and a
			// parked one is unparked only once a provider is chosen.
			m.confirmAgent, m.confirmAgentRepo = c.Slug, repo
			return m, nil
		}
	}
	prompt := fleet.Prompt(kind, c.Stage, c.Slug)
	name := fleet.SessionName(m.sessionNames(), repo, c.Slug)
	m.pendingSession = name
	m.launchRepo, m.launchSlug, m.launchTick = repo, c.Slug, m.ticks
	m.workMode = false
	// The pollMsg after createdMsg re-pins the nav to its session width.
	m.repin = true
	cmd := m.newSessionCmd(kind, name, repo, hub.PromptCommand(m.agents.Command(kind), prompt), c.Slug, fleet.StepOf(c.Stage))
	if c.Parked && m.work != nil && m.work.Unpark != nil {
		// Unparked on the way so a card being worked on is back in the
		// counts. Best-effort: a failure leaves it parked, which the board
		// shows, and the session starts either way.
		unpark, start := m.work.Unpark, cmd
		cmd = func() tea.Msg {
			_ = unpark(repo, c.Slug)
			return start()
		}
	}
	return m, cmd
}

// workLayout is the board's geometry, shared by the draw and the click
// map so what you click is always what you see — pickerLayout's job for
// the board.
type workLayout struct {
	twoCol     bool // wide: both boxes; narrow: one box, the focused column
	rows       int  // visible body rows per column
	repoStart  int  // first visible repo index
	boardStart int  // first visible board-row index
	board      []boardRow
}

// boardRow is one line of the board column: a stage heading or a card.
type boardRow struct {
	heading string // non-empty for a heading row
	card    int    // index into the selected board's Cards; -1 for a heading
}

func (m Model) workLayout() workLayout {
	l := workLayout{twoCol: !m.workNarrow}
	chrome := 2 // top and bottom borders
	if l.twoCol {
		chrome = 3 // plus the joiner closing the two boxes over the footer
	}
	h := max(m.height, chrome+2)
	feet := strings.Count(strings.TrimRight(m.viewFooter(), "\n"), "\n") + 1
	l.rows = h - chrome - min(feet, h-chrome)

	// The repo column's first row is its column header.
	if sel := m.selBoardIdx(); sel >= 0 {
		l.repoStart = max(0, sel-(l.rows-1)+1)
	}
	b, ok := m.selBoard()
	if !ok {
		return l
	}
	selCard, selRow := m.selCardIdx(), 0
	// Parked cards come last (work.Boards sorts them there) under one
	// heading of their own, whatever stage each reached.
	heading := func(c work.Card) string {
		if c.Parked {
			return "PARKED"
		}
		return strings.ToUpper(string(c.Stage))
	}
	for i, c := range b.Cards {
		if i == 0 || heading(c) != heading(b.Cards[i-1]) {
			l.board = append(l.board, boardRow{heading: heading(c), card: -1})
		}
		if i == selCard {
			selRow = len(l.board)
		}
		l.board = append(l.board, boardRow{card: i})
	}
	l.boardStart = max(0, selRow-l.rows+1)
	return l
}

// workRowAt maps a click to the column and the repo index (repos) or card
// index (board) drawn there; false for headers, headings, borders and the
// footer.
func (m Model) workRowAt(x, y int) (focus workFocus, idx int, ok bool) {
	l := m.workLayout()
	line := y - 1 // the top border
	if line < 0 || line >= l.rows {
		return 0, 0, false
	}
	focus = m.workFocus
	if l.twoCol {
		focus = focusBoard
		if x < workRepoWidth(m.width) {
			focus = focusRepos
		}
	}
	if focus == focusRepos {
		i := l.repoStart + line - 1
		if line == 0 || i >= len(m.boards) {
			return 0, 0, false
		}
		return focusRepos, i, true
	}
	j := l.boardStart + line
	if j >= len(l.board) || l.board[j].card < 0 {
		return 0, 0, false
	}
	return focusBoard, l.board[j].card, true
}

// workClick selects the row under a click and focuses its column; false
// when nothing selectable is there.
func (m Model) workClick(x, y int) (Model, bool) {
	focus, idx, ok := m.workRowAt(x, y)
	if !ok {
		return m, false
	}
	if focus == focusRepos {
		m.workRepo, m.workCard = m.boards[idx].Repo, ""
	} else {
		b, _ := m.selBoard()
		m.workRepo, m.workCard = b.Repo, b.Cards[idx].Slug
	}
	m.workFocus = focus
	return m, true
}

// workCursor is the selection mark for a column: bold where the keys
// are, dim in the other column.
func (m Model) workCursor(col workFocus) string {
	if m.workFocus == col {
		return cursorStyle.Render("▸")
	}
	return footStyle.Render("▸")
}

// workRepoLines is the repo column's visible rows: the column header,
// then one row per repo — cursor, name, live mark, rv im pl in.
func (m Model) workRepoLines(l workLayout) []string {
	// cursor, live mark and four 3-wide counts take 14 of the box's inner
	// width; the name gets the rest.
	nameW := workRepoWidth(m.width) - 4 - 14
	lines := []string{footStyle.Render(pad(" repo", nameW+2) + " rv im pl in")}
	sel := m.selBoardIdx()
	for i := l.repoStart; i < len(m.boards) && len(lines) < l.rows; i++ {
		b := m.boards[i]
		cur := " "
		if i == sel {
			cur = m.workCursor(focusRepos)
		}
		live := " "
		for _, p := range m.panes {
			if repoOf(p.Path, m.boards) == b.Repo {
				live = "●"
				break
			}
		}
		line := cur + pad(truncateMid(filepath.Base(b.Repo), nameW), nameW) + live
		for _, n := range []int{b.Counts.Review, b.Counts.Implementing, b.Counts.Planned, b.Counts.Inbox} {
			s := "·"
			if n > 0 {
				s = fmt.Sprint(n)
			}
			line += fmt.Sprintf("%3s", s)
		}
		lines = append(lines, line)
	}
	return lines
}

// workBoardLines is the board column's visible rows: stage headings and
// cards — cursor, live mark, priority marker, label, then, flush right,
// what the card waits on or its progress.
func (m Model) workBoardLines(l workLayout) []string {
	inner := m.width - workRepoWidth(m.width) - 4
	if len(l.board) == 0 {
		return []string{footStyle.Render("nothing open")}
	}
	b, _ := m.selBoard()
	sel := m.selCardIdx()
	var lines []string
	for j := l.boardStart; j < len(l.board) && len(lines) < l.rows; j++ {
		r := l.board[j]
		if r.card < 0 {
			lines = append(lines, titleStyle.Render(r.heading))
			continue
		}
		c := b.Cards[r.card]
		cur := " "
		if r.card == sel {
			cur = m.workCursor(focusBoard)
		}
		live := cardMark(m.panes, m.boards, b.Repo, c.Slug)
		right := c.Detail
		switch {
		case c.Parked:
			right = parkedAge(c.ParkedOn, m.now())
		case c.Waiting:
			right = "⏳ " + work.ShortSlug(c.After)
		}
		slugW := inner - 3
		if right != "" {
			right = truncate(right, 16)
			slugW -= 1 + lipgloss.Width(right)
		}
		lines = append(lines, cur+live+priorityMark(c.Priority)+
			pad(truncate(work.Label(c), slugW), slugW)+" "+right)
	}
	return lines
}

// priorityMark is the one column between a row's live mark and its label.
func priorityMark(p string) string {
	switch p {
	case "high":
		return "↑"
	case "low":
		return "↓"
	}
	return " "
}

// nextPriority is the level p moves a card to: normal → high → low → normal.
func nextPriority(p string) string {
	switch p {
	case "":
		return "high"
	case "high":
		return "low"
	}
	return "normal"
}

// parkedAge is how long a card has been parked, in whole days ("41d"),
// counted in local calendar days; "" when the date is unknown.
func parkedAge(on string, now time.Time) string {
	d, err := time.ParseInLocation("2006-01-02", on, time.Local)
	if err != nil {
		return ""
	}
	y, mo, day := now.Date()
	today := time.Date(y, mo, day, 0, 0, 0, 0, time.Local)
	return fmt.Sprintf("%dd", max(0, int(today.Sub(d).Hours()/24)))
}

// workBoardTitle is the board box's title: the selected repo's name.
func (m Model) workBoardTitle() string {
	if b, ok := m.selBoard(); ok {
		return filepath.Base(b.Repo)
	}
	return "board"
}

// viewWork draws the board. Wide, it is two boxes side by side — repos,
// then the selected repo's board — closed by a joiner over one
// full-width footer box; narrow, it is one frame showing the focused
// column alone.
func (m Model) viewWork() string {
	l := m.workLayout()
	foot := m.viewFooter()
	if !l.twoCol {
		if m.workFocus == focusBoard {
			return frame(m.workBoardTitle(), strings.Join(m.workBoardLines(l), "\n"),
				foot, m.focused, m.width, m.height)
		}
		return frame("repos", strings.Join(m.workRepoLines(l), "\n"),
			foot, m.focused, m.width, m.height)
	}

	st := frameBlur
	if m.focused {
		st = frameFocus
	}
	lw := workRepoWidth(m.width)
	rw := workBoardCols
	if m.width > 0 {
		rw = max(m.width-lw, 8)
	}
	w := lw + rw
	cell := func(lines []string, i, width int) string {
		s := ""
		if i < len(lines) {
			s = lines[i]
		}
		return pad(ansitrunc.String(s, uint(width)), width)
	}
	left, right := m.workRepoLines(l), m.workBoardLines(l)
	side := st.Render("│")
	var b strings.Builder
	b.WriteString(st.Render("╭"+boxEdge("repos", lw)+"╮╭"+boxEdge(m.workBoardTitle(), rw)+"╮") + "\n")
	for i := 0; i < l.rows; i++ {
		b.WriteString(side + " " + cell(left, i, lw-4) + " " + side +
			side + " " + cell(right, i, rw-4) + " " + side + "\n")
	}
	b.WriteString(st.Render("├"+strings.Repeat("─", lw-2)+"┴┴"+strings.Repeat("─", rw-2)+"┤") + "\n")
	feet := strings.Split(strings.TrimRight(foot, "\n"), "\n")
	for _, f := range feet[:min(len(feet), max(m.height, 5)-3)] {
		b.WriteString(side + " " + pad(ansitrunc.String(f, uint(w-4)), w-4) + " " + side + "\n")
	}
	b.WriteString(st.Render("╰" + strings.Repeat("─", w-2) + "╯"))
	return b.String()
}

// workHints is the footer's key list in work mode: the focused column's
// keys, or the whole table under ?.
func (m Model) workHints() []string {
	switch {
	case m.showHelp:
		return []string{"↑/↓ move", "→/l/enter open board", "←/h/esc repos",
			"enter launch", "D done", "P park/unpark", "X drop", "p priority", "t title",
			"+ add", "click select", "w sessions", "esc sessions (repos)",
			"pgup/pgdn scroll msg", "q quit", "? close"}
	case m.workFocus == focusBoard:
		return []string{"↑↓ card", "enter launch", "D done", "P park", "X drop",
			"p priority", "t title", "+ add", "← repos", "w sessions", "? help"}
	}
	return []string{"↑↓ repo", "→ open board", "+ add", "w sessions", "? help"}
}

// workChangedMsg is an add, a dismissal, a removal, a (un)park, a priority
// or a title landing; the flags say which.
type workChangedMsg struct {
	err         error
	adding      bool
	dropping    bool
	parking     bool
	unparking   bool
	prioritized bool
	titling     bool
}

// workHeldMsg is an unforced removal refused because open ledger entries
// carry the card; it re-arms the confirm so that yes forces it.
type workHeldMsg struct {
	repo, slug string
	entries    int
}

// dropQuestion is the confirm a removal asks.
func (m Model) dropQuestion() string {
	slug := work.ShortSlug(m.confirmDrop)
	switch m.confirmDropHeld {
	case 0:
		return "drop " + slug + "?"
	case 1:
		return slug + " has 1 open ledger entry — drop anyway?"
	}
	return fmt.Sprintf("%s has %d open ledger entries — drop anyway?", slug, m.confirmDropHeld)
}

// workAddRepoName is the base name of the repo the add prompt targets.
func (m Model) workAddRepoName() string {
	return filepath.Base(m.workAddRepo)
}

func (m Model) workAddCmd(repo, text string) tea.Cmd {
	add := m.work.Add
	return func() tea.Msg {
		return workChangedMsg{err: add(repo, text), adding: true}
	}
}

func (m Model) workDoneCmd(repo, slug string) tea.Cmd {
	done := m.work.Done
	return func() tea.Msg {
		return workChangedMsg{err: done(repo, slug, "dismissed in coop")}
	}
}

func (m Model) workParkCmd(repo, slug string, park bool) tea.Cmd {
	if park {
		p := m.work.Park
		return func() tea.Msg { return workChangedMsg{err: p(repo, slug), parking: true} }
	}
	u := m.work.Unpark
	return func() tea.Msg { return workChangedMsg{err: u(repo, slug), unparking: true} }
}

func (m Model) workPriorityCmd(repo, slug, level string) tea.Cmd {
	set := m.work.Priority
	return func() tea.Msg {
		return workChangedMsg{err: set(repo, slug, level), prioritized: true}
	}
}

func (m Model) workTitleCmd(repo, slug, title string) tea.Cmd {
	set := m.work.Title
	return func() tea.Msg {
		return workChangedMsg{err: set(repo, slug, title), titling: true}
	}
}

func (m Model) workDropCmd(repo, slug string, force bool) tea.Cmd {
	remove := m.work.Remove
	return func() tea.Msg {
		err := remove(repo, slug, force)
		var held *work.HeldError
		if errors.As(err, &held) {
			return workHeldMsg{repo: repo, slug: slug, entries: held.Entries}
		}
		return workChangedMsg{err: err, dropping: true}
	}
}

// handleWorkAddKey drives the add-card prompt with handleAddKey's edit
// vocabulary (editText). A failed add leaves the prompt up with the text
// intact.
func (m Model) handleWorkAddKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.workAdding, m.workText, m.workAddRepo = false, "", ""
	case "enter":
		// The repo captured when the prompt opened: selBoard falls back
		// to another repo if that one leaves a scan mid-typing.
		if strings.TrimSpace(m.workText) == "" || m.workAddRepo == "" || m.work == nil {
			return m, nil
		}
		return m, m.workAddCmd(m.workAddRepo, m.workText)
	default:
		m.workText = editText(m.workText, msg)
	}
	return m, nil
}

// handleWorkTitleKey drives the title prompt the same way. The card is
// the one captured when the prompt opened, for the reason the add prompt
// captures its repo; a refused title leaves the prompt up to fix.
func (m Model) handleWorkTitleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.workTitling, m.workText, m.workTitleRepo, m.workTitleSlug = false, "", "", ""
	case "enter":
		if strings.TrimSpace(m.workText) == "" || m.workTitleSlug == "" || m.work == nil {
			return m, nil
		}
		return m, m.workTitleCmd(m.workTitleRepo, m.workTitleSlug, m.workText)
	default:
		m.workText = editText(m.workText, msg)
	}
	return m, nil
}

// editText is the work prompts' edit vocabulary: backspace, space and
// typed runes; every other key is dropped.
func editText(s string, msg tea.KeyMsg) string {
	switch msg.String() {
	case "backspace":
		if s != "" {
			r := []rune(s)
			s = string(r[:len(r)-1])
		}
	case " ":
		s += " "
	default:
		if msg.Type == tea.KeyRunes && !msg.Alt {
			s += string(msg.Runes)
		}
	}
	return s
}
