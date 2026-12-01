# Work board, session-start resurfacing, launch-from-card — Implementation Plan

> **For agentic workers:** execute this plan with `/coop:sdd 2026-12-01-work-board`. No git write commands — the human does all git. Every task declares `**Files:**` and `**Covering tests:**`; touch nothing else. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Resurface the work store three ways — a `SessionStart` work note, a two-column work board in the hub (`w`), and `enter` on a card launching (or jumping to) a session on its next step.

**Architecture:** `internal/work` gains a read model (`Boards`, `Card.Detail`, `Card.Preview`, `SessionNote`); `coop hook` composes the work note beside the toolbox note; `internal/hub` gains the `@coop_card` pane field and three command strings; the TUI gets work mode in a new `internal/tui/work.go`, with the scan riding the existing poll every 5th tick and the live pane retargeted by *command identity* instead of session name.

**Tech Stack:** Go, Bubble Tea, lipgloss, tmux.

**Spec:** `.coop/work/2026-12-01-work-board/spec.md`

## Global Constraints

- Ordering: session note (Tasks 1–3) → board (Tasks 4–10) → launch (Task 11) → wiring and docs (Task 12). Stopping after any task leaves the tree building and every test passing.
- No stored board state: everything shown is derived from the store and tmux on each refresh.
- Never scan repos on the 1-second path: the scan runs every **5th** tick, plus once on entering work mode and after an add or a done.
- The Model is never touched inside a `tea.Cmd`; `Update` returns at most one command per message.
- `coop hook` prints nothing, and never fails loudly, on any path that is not a successful `SessionStart` note.
- `--add-dir` stays last on every launched command: anything positional goes on the **base** command.
- Board stage order everywhere (board, note): review, implementing, planned, specced, inbox.
- A waiting card is listed at its stage but counted in no `Counts` field and no header total; it does count toward the repo sort's open total.
- Work-mode nav width **72** (repo box 28, board box 44); wide only when the window is ≥ 72 + 1 + 40 = **113** columns, else one 48-column box at a time.
- Note cap **15** cards then `…and N more`; titles flattened to one line and cut at **120** characters.
- `D` passes reason `dismissed in coop` to `work.Done`.
- Every tmux write added here is best-effort with a comment saying so.
- Test fixtures use generic paths and names only (`/home/user/sprocket-v2`, `alpha`, `beta`); anything written goes under `t.TempDir()`.

## Review Focus

1. **Double launch** — `enter` pressed again on the same card before the first launch's session shows up in a poll must not start a second session (Task 11: `TestLaunchRefusedWhilePending`).
2. **Selection under a rescan** — the selected card is dismissed, finishes, or its repo leaves the set between scans: selection falls back to the first card / first repo, no index panic, and the preview follows (Task 7: `TestWorkSelectionSurvivesRescan`).
3. **Empty everything** — no configured repos and no sessions: `w` opens an empty board, and `enter`, `D`, `+` and clicks do nothing harmful (Task 7: `TestWorkEmptyBoards`).
4. **Hostile titles** — a `task.md` title carrying escape or control characters reaches the live pane's border title and the session note flattened, never raw (Task 2: `TestOneLine`; Task 9: `TestWorkPreviewTitleIsFlattened`).
5. **Pager degradation** — a host without `less` still shows the file, and a file that vanishes while shown (the card just finished) does not spin the pane in a tight respawn loop (Task 5: `TestViewFileCmdWithoutLess`, `TestViewFileCmdLoopSleeps`).

---

### Task 1: Board read model in `internal/work`

**Files:**
- Create: `internal/work/board.go`
- Modify: `internal/work/work.go` (Card fields; `load` fills them)
- Test: `internal/work/board_test.go`

**Covering tests:** `go test ./internal/work ./cmd/coop`

**Interfaces:**
- Produces:
  - `Card.Detail string` (`json:"detail,omitempty"`) — `"4/9"` when implementing (from `run/progress.md`), `"7 tasks"` / `"1 task"` when planned (from `plan.md`), else `""`.
  - `Card.Preview string` (`json:"-"`) — absolute path of the first existing of `run/review.md` (review stage only), `plan.md`, `spec.md`, `task.md`; `""` if none.
  - `type Counts struct{ Review, Implementing, Planned, Inbox int }` — Planned includes specced; waiting cards counted nowhere.
  - `type RepoBoard struct { Repo string; Cards []Card; Counts Counts }` — open cards only, board order.
  - `func Boards(repos []string) []RepoBoard`
  - `func ShortSlug(slug string) string` — strips a leading `YYYY-MM-DD-` (the `dated` regexp's shape); otherwise returns `slug` unchanged.

- [ ] **Step 1: Write the failing tests** in `internal/work/board_test.go`, building cards with the existing `Add` plus `os.WriteFile` for stage files (`spec.md`, `plan.md`, `run/run.md`, `run/review.md`, `done.md`) in repos under `t.TempDir()` (each with a `.git` dir):
  - `TestBoardsOrdersCardsByStage`: one card per stage incl. done → `Cards` slugs in order review, implementing, planned, specced, inbox; the done card absent.
  - `TestBoardsCountsSkipWaiting`: inbox `a`; planned `b` with `--after a`; specced `c` → `Cards` has all three; `Counts == Counts{Planned: 1, Inbox: 1}` (specced `c` counts as planned, waiting `b` counts nowhere).
  - `TestBoardsSortsRepos`: repos `zeta` (one review card), `alpha` (3 inbox), `beta` (1 inbox + 1 waiting), `mid` (2 inbox), `empty` (none) → `Repo` basenames `[zeta alpha beta mid empty]`.
  - `TestBoardsUnreadableRepoIsEmpty`: a repo whose `.coop/work` is a regular file, and a path that does not exist, beside a good repo → three boards; the bad two have `Repo` set and no cards; the good one is intact.
  - `TestBoardsDedupes`: `Boards([]string{r, r + "/", r})` → one board.
  - `TestCardDetail`: implementing card with `run/progress.md` = `"- [x] 1. a\n- [X] 2. b\n- [ ] 3. c\n- [~] 4. d\n"` → `"2/4"`; implementing with no `progress.md` → `""`; planned with three `### Task` headings → `"3 tasks"`; with one → `"1 task"`; inbox → `""`.
  - `TestCardPreview`: review card with `run/review.md` → that path; review card (ledger-tagged, no `run/`) with `plan.md` → `plan.md`; planned → `plan.md`; specced → `spec.md`; inbox → `task.md`.
  - `TestShortSlug`: `"2026-12-01-work-board"` → `"work-board"`; `"hand-made"` → `"hand-made"`.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./internal/work -run 'TestBoards|TestCardDetail|TestCardPreview|TestShortSlug'`
Expected: FAIL (undefined: `Boards`, `ShortSlug`, `Detail`, `Preview`)

- [ ] **Step 3: Implement.** In `work.go`, add the two `Card` fields and fill them at the end of `load` via `detailOf(dir string, s Stage) string` and `previewOf(dir string, s Stage) string` in `board.go`. A progress checkbox is a trimmed line matching `^- \[.\] `, done when the box holds `x` or `X`. A task heading is a line with prefix `### Task`. `Boards` cleans and de-duplicates `repos` (first occurrence wins), calls `List` per repo (an error yields `RepoBoard{Repo: r}`), keeps cards whose stage is not done, sorts them stably by stage rank, and fills `Counts` from the non-waiting ones. Repo order: `Counts.Review > 0` first, then `len(Cards)` descending, then `filepath.Base` ascending, then full path. Reading concurrently is not needed.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./internal/work ./cmd/coop`
Expected: PASS (the existing `coop work ls --json` tests unmarshal, so the new `detail` key does not break them)

---

### Task 2: `work.SessionNote`

**Files:**
- Create: `internal/work/note.go`
- Test: `internal/work/note_test.go`

**Covering tests:** `go test ./internal/work -run 'TestSessionNote|TestOneLine'`

**Interfaces:**
- Consumes: `Boards`, `Card` (Task 1).
- Produces:
  - `func SessionNote(repo string) string` — `""` when `repo == ""`.
  - `func OneLine(s string, max int) string` — every run of whitespace or control runes (`unicode.IsControl`, incl. ESC) becomes one space, trimmed; longer than `max` runes → the first `max-1` runes plus `…`. Task 9 reuses it.

Exact text (the tests pin it). With no open cards, exactly these two lines:

```
Follow-ups for this repo are captured with: coop work add "<what and why>" [--after <slug>]
Open work in this repo is listed with: coop work ls
```

With open cards, those two lines, a blank line, `Open work in this repo:`, then one line per card in board order — `fmt.Sprintf("%-12s %s — %s", stage, slug, OneLine(title, 120))`, plus ` [waits on <after>]` when waiting — at most 15, then `…and N more` when there are more.

- [ ] **Step 1: Write the failing tests** (repos under `t.TempDir()` with a `.git` dir):
  - `TestSessionNoteNoCards`: empty store → exactly the two lines above, joined by `\n`.
  - `TestSessionNoteListsInBoardOrder`: a review and an inbox card → the review line precedes the inbox line; a line equals `"review       <slug> — <title>"`.
  - `TestSessionNoteMarksWaiting`: planned card `b` after inbox `a` → `b`'s line ends `[waits on <a's slug>]`.
  - `TestSessionNoteCaps`: 17 inbox cards → 15 card lines, then the last line is `…and 2 more`.
  - `TestSessionNoteEmptyRepo`: `SessionNote("") == ""`.
  - `TestOneLine`: `OneLine("a\tb\x1b]2;x\x07c", 120)` contains no rune for which `unicode.IsControl` is true and equals `"a b ]2;x c"`; a 200-rune string → 120 runes ending `…`.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./internal/work -run 'TestSessionNote|TestOneLine'`
Expected: FAIL (undefined: `SessionNote`, `OneLine`)

- [ ] **Step 3: Implement** `SessionNote` and `OneLine` in `internal/work/note.go`, the card list coming from `Boards([]string{repo})[0].Cards`.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./internal/work -run 'TestSessionNote|TestOneLine'`
Expected: PASS

---

### Task 3: `coop hook` composes the work note

**Files:**
- Modify: `cmd/coop/hookcli.go` (`emitSessionNote`, new `workNote` var, comments on `runHookCLI`/`emitSessionNote` saying stdout now carries up to two paragraphs)
- Test: `cmd/coop/hookcli_test.go`

**Covering tests:** `go test ./cmd/coop -run 'TestRunHookCLI|TestWorkNote'`

**Interfaces:**
- Consumes: `work.RepoRoot`, `work.SessionNote`.
- Produces: `var workNote = func(cwd string) string` — `""` when `cwd == ""` or `work.RepoRoot(cwd)` errors, else `work.SessionNote(root)`. `emitSessionNote` joins the non-empty of `sessionNote(getenv)` then `workNote(p.CWD)` with `"\n\n"`; nothing printed when both are empty.

- [ ] **Step 1: Write the failing tests**
  - In `TestRunHookCLINoOps`, add case `"session start, cwd in no repo"`: stdin `{"hook_event_name":"SessionStart","cwd":"<dir>"}` with `<dir>` a `t.TempDir()` (build the stdin inside the subtest), `PATH=/usr/bin:/bin` → stdout empty. Keep the existing no-cwd case (still empty).
  - `TestRunHookCLIComposesNotes`: override both `sessionNote` and `workNote` (restore in `t.Cleanup`); for (toolbox, work) = ("T","W"), ("T",""), ("","W"), ("","") the `additionalContext` is `"T\n\nW"`, `"T"`, `"W"`, and stdout is empty for the last. Also assert `workNote` received the payload's `cwd` (`/home/user/sprocket-v2`).
  - `TestWorkNoteFromPayloadCWD`: real `workNote` on a temp repo (`.git` dir, one card added with `work.Add`) called with a subdirectory → result contains the card's slug.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./cmd/coop -run 'TestRunHookCLI|TestWorkNote'`
Expected: FAIL (undefined: `workNote`)

- [ ] **Step 3: Implement** `workNote` and the composition in `emitSessionNote`; the `SessionStart` gate and every silent failure path stay as they are.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./cmd/coop -run 'TestRunHookCLI|TestWorkNote'`
Expected: PASS

---

### Task 4: `@coop_card` as the 19th pane field

**Files:**
- Modify: `internal/hub/tmux.go` (marker const, `paneFormat`, `paneFields = 19`, `Pane.Card`, `parsePanes`)
- Test: `internal/hub/tmux_test.go` (new tests; extend any canned 18-field fixture to 19)

**Covering tests:** `go test ./internal/hub`

**Interfaces:**
- Consumes: `work.ValidSlug` (`internal/hub` may import `internal/work`; `work` imports nothing from coop).
- Produces: `const CardMarker = "@coop_card"`; `Pane.Card string` — the slug of the card this session was launched on, `""` when unset or not a valid slug. Comment: like every option on the socket, writable by any monitored session and not a boundary — the worst a forged value does is a wrong `●`.

- [ ] **Step 1: Write the failing tests**
  - `TestParsePanesCard`: a raw-`\x1f` line with field 19 = `2026-12-01-work-board` → `Card == "2026-12-01-work-board"`.
  - `TestParsePanesCardEscaped`: the same line with `\037` separators (tmux 3.4) → same result.
  - `TestParsePanesCardInvalid`: field 19 = `../x` → `Card == ""`; the pane is still returned.
  - `TestParsePanesDropsEighteenFields`: a line with 18 fields → no pane.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./internal/hub -run TestParsePanes`
Expected: FAIL

- [ ] **Step 3: Implement** — append `\x1f#{@coop_card}` to `paneFormat`, bump `paneFields`, parse `f[18]` through `work.ValidSlug`. Update any fixture literal that hard-codes 18 fields.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./internal/hub`
Expected: PASS

---

### Task 5: Launch and preview command strings

**Files:**
- Modify: `internal/hub/naming.go` (`PromptCommand`, `UniqueSessionName`; `NextSessionName` delegates)
- Modify: `internal/hub/livepane.go` (`ViewFileCmd`)
- Test: `internal/hub/naming_test.go`, `internal/hub/livepane_test.go`, `cmd/coop/launch_test.go`

**Covering tests:** `go test ./internal/hub ./cmd/coop -run 'TestPromptCommand|TestUniqueSessionName|TestNextSessionName|TestViewFileCmd|TestLauncher'`

**Interfaces:**
- Produces:
  - `func PromptCommand(claudeCmd, prompt string) string` — `claudeCmd + " " + shellQuote(prompt)`.
  - `func UniqueSessionName(existing []string, base string) string` — maps `.` and `:` to `-`, then first of `base`, `base-2`, … not in `existing`. `NextSessionName(existing, dir)` becomes `UniqueSessionName(existing, filepath.Base(dir))`.
  - `func ViewFileCmd(path string) string` — the live pane's pager on one file. Shape (path through `shq`): `if command -v less >/dev/null 2>&1; then while :; do LESS= LESSSECURE=1 less -- '<path>'; sleep 1; done; else cat -- '<path>'; exec sleep infinity; fi`. `LESS=` keeps an inherited `-F` from quitting at once; `LESSSECURE=1` turns off shell escapes and the editor; the loop reopens after `q`, and the unconditional `sleep 1` keeps a vanished file from spinning.

- [ ] **Step 1: Write the failing tests**
  - `TestPromptCommand`: `PromptCommand("claude", "/coop:sdd it's")` == `` `claude '/coop:sdd it'\''s'` ``.
  - `TestUniqueSessionName`: `("sprocket-v2-work-board", existing ["sprocket-v2-work-board"])` → `"sprocket-v2-work-board-2"`; base `"a.b:c"` → `"a-b-c"`. Existing `TestNextSessionName` still passes unchanged.
  - `TestViewFileCmdQuotesPath`: path `/home/user/it's/plan.md` appears only in its `shq` form.
  - `TestViewFileCmdLoopSleeps`: the `while` body contains `sleep 1` and `LESSSECURE=1`.
  - `TestViewFileCmdWithoutLess`: write a file under `t.TempDir()`; make a bin dir holding symlinks to the host's `cat` and `sleep` only (resolve with `exec.LookPath`; `t.Skip` if either is missing); run `/bin/sh -c ViewFileCmd(file)` with `PATH=<bindir>` under a 2-second `exec.CommandContext` → stdout contains the file's text (the context kill ends `sleep infinity`).
  - `TestLauncherKeepsAddDirLastForPrompt` in `cmd/coop/launch_test.go`, beside the fork one: `l.command("/home/user/sprocket-v2", hub.PromptCommand("claude", "/coop:sdd 2026-12-01-x"))` → the quoted prompt precedes `--add-dir` and no ` --` follows `--add-dir`.

- [ ] **Step 2: Run to verify they fail**

Run: the covering command.
Expected: FAIL (undefined: `PromptCommand`, `UniqueSessionName`, `ViewFileCmd`)

- [ ] **Step 3: Implement** the three functions and the `NextSessionName` delegation.

- [ ] **Step 4: Run to verify they pass**

Run: the covering command.
Expected: PASS

---

### Task 6: TUI work store, scan on the poll, header totals

**Files:**
- Create: `internal/tui/work.go`
- Modify: `internal/tui/model.go` (Model fields, `pollMsg`, `poll`, `tickMsg`/`pollMsg` handling, `viewNav` header)
- Test: `internal/tui/work_test.go`

**Covering tests:** `go test ./internal/tui`

**Interfaces:**
- Consumes: `work.RepoBoard`, `work.RepoRoot`.
- Produces:
  - ```go
    // WorkStore is the work store as the TUI sees it; nil disables work mode.
    type WorkStore struct {
        Boards func(repos []string) []work.RepoBoard
        Add    func(repo, text string) error
        Done   func(repo, slug, reason string) error
    }
    func (m Model) WithWork(w *WorkStore) Model
    ```
    (A setter rather than another `New` parameter, so the ~30 existing `New(...)` call sites stay as they are.)
  - Model fields: `work *WorkStore`, `boards []work.RepoBoard`, `ticks int`, `scanDue bool`.
  - `pollMsg` gains `boards []work.RepoBoard` and `scanned bool`.
  - `const scanEvery = 5`
  - `func workRepos(config []string, panes []hub.Pane) []string` — config entries cleaned, then `work.RepoRoot(p.Path)` for each pane with a path (unresolvable ones skipped), de-duplicated in first-seen order.
  - `func (m Model) workTotals() (review, inbox int)` — sums of `Counts.Review` and `Counts.Inbox`.
  - Test helper in `work_test.go`: `type fakeWork struct { boards []work.RepoBoard; calls int; adds, dones [][2]string; reasons []string; err error }` with `func (f *fakeWork) store() *WorkStore`.

- [ ] **Step 1: Write the failing tests** in `internal/tui/work_test.go`:
  - `TestPollScansEveryFifthTick`: with a `fakeWork`, `m.ticks` = 0 → the poll message has `scanned == true` and `calls == 1`; `ticks` 1–4 → `scanned == false`, `calls` unchanged; 5 → scanned.
  - `TestPollScanDueForcesScan`: `ticks = 3`, `scanDue = true` → scanned; after `Update` with that message, `scanDue == false` and `m.boards` equals the fake's boards.
  - `TestPollWithoutStoreNeverScans`: nil store, `ticks = 0` → `scanned == false`.
  - `TestUnscannedPollKeepsBoards`: a model holding boards receives a `pollMsg` with `scanned == false` → `m.boards` unchanged.
  - `TestTickCountsUp`: `Update(tickMsg{})` increments `ticks`.
  - `TestWorkReposDedupesConfigAndPanes`: temp repos `r1`, `r2` (each with `.git`), `r1/sub`; `config = [r1, r2 + "/"]`; panes at `r1/sub`, a third temp repo `r3`, and a path in no repo → `[r1, r2, r3]`.
  - `TestHeaderShowsWorkTotals`: boards with `Counts{Review: 1, Inbox: 2}` and `Counts{Review: 1, Inbox: 1}` → `View()` contains `2 sessions · 2 review · 3 inbox` (two sessions from `testPanes`); with all-zero counts the header has neither `review` nor `inbox`. The session count stays even at zero (the empty-state line depends on it).

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./internal/tui -run 'TestPollScan|TestPollWithoutStore|TestUnscannedPoll|TestTickCounts|TestWorkRepos|TestHeaderShowsWorkTotals'`
Expected: FAIL (undefined: `WorkStore`, …)

- [ ] **Step 3: Implement.** `poll` captures `scan := m.work != nil && (m.scanDue || m.ticks%scanEvery == 0)`, `loadRepos` and the `Boards` func by value; inside the closure, after the panes are filtered, a scan calls `loadRepos` (nil or an error reads as no config repos — the picker is where config errors surface), `workRepos`, then `Boards`. `tickMsg` increments `ticks` before polling. The `pollMsg` handler stores `boards` and clears `scanDue` only when `scanned`.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./internal/tui`
Expected: PASS

---

### Task 7: Work mode — toggle, width, focus and selection

**Files:**
- Modify: `internal/tui/work.go`, `internal/tui/model.go` (`navCols`, `handleKey` routing, `pollMsg` re-pin, new messages)
- Test: `internal/tui/work_test.go`

**Covering tests:** `go test ./internal/tui`

**Interfaces:**
- Consumes: Task 6's fields and `fakeWork`.
- Produces:
  - Constants: `workNavWidth = 72`, `workRepoCols = 28`, `workBoardCols = 44`, `minPreview = 40`.
  - `type workFocus int` with `focusRepos`, `focusBoard`.
  - Model fields: `workMode`, `workNarrow bool`; `workFocus workFocus`; `workRepo string` (selected repo path); `workCard string` (selected slug); `repin bool` (the next `pollMsg` re-pins the nav before retargeting — set when work mode changes while another command owns the message).
  - `type workOpenMsg struct{ cols int }` — the window's width: `m.width + 1 + liveW` from `PaneSize(livePane)`, or `m.width` when there is no live pane; a `PaneSize` error yields `cols = 0` (narrow).
  - `func (m Model) workOpenCmd() tea.Cmd`
  - `func (m Model) leaveWork() (Model, tea.Cmd)` — `workMode = false`, then `resizeSelf()` if non-nil, else `retarget()`.
  - `func (m Model) selBoard() (work.RepoBoard, bool)` — the board whose `Repo == workRepo`, else the first board; false when there are none.
  - `func (m Model) selCard() (work.Card, bool)` — focus on repos: the selected board's first card; focus on the board: the card with `workCard`'s slug, else the first card.
  - `func (m Model) handleWorkKey(msg tea.KeyMsg) (Model, tea.Cmd, bool)` — false means "not mine, fall through to the main switch", used only for `q`, `ctrl+c`, `?`, `pgup`, `pgdown`; every other key is consumed, so digits and `/` never reach a session from the board.
  - `func repoOf(path string, boards []work.RepoBoard) string` — the longest `Repo` equal to `path` or a path-prefix of it at a `/` boundary; `""` if none. Pure: every live pane's repo root is in the scanned set (Task 6), so this is its repo root without I/O.
  - `func cardSession(panes []hub.Pane, boards []work.RepoBoard, repo, slug string) string` — the ID of a pane with `Card == slug` and `repoOf(p.Path, boards) == repo`, else `""`.

Behaviour:
- `w` in sessions mode: nil store → `actionErr = "work board unavailable"`; else return `workOpenCmd()`. `workOpenMsg`: `workMode = true`, `workNarrow = msg.cols < workNavWidth+1+minPreview`, `workFocus = focusRepos`, `scanDue = true`, `repin = true`, return `m.poll()`.
- `pollMsg` handler: just before its final `return m, m.retarget()`, if `repin` → clear it and return `resizeSelf()` when non-nil (`resizedMsg` already chains into `retarget`).
- `navCols()`: `workNavWidth` when `workMode && !workNarrow`; otherwise unchanged.
- Repos focus: `up`/`k`, `down`/`j` move `workRepo` through `m.boards` (clearing `workCard`); `right`/`l`/`enter` → `focusBoard`; `esc` or `w` → `leaveWork`.
- Board focus: `up`/`k`, `down`/`j` move `workCard` through the selected board's cards (headings are not stops); `left`/`h`/`esc` → `focusRepos`; `w` → `leaveWork`. (`enter`, `D` and `+` arrive in Tasks 10–11; until then they are consumed and do nothing.)
- Every selection or focus change returns `m.retarget()`.
- A terminal resize while in work mode re-pins to `navCols()` as before; narrowness is re-measured only on the next `w`.

- [ ] **Step 1: Write the failing tests:**
  - `TestWorkKeyPinsWideNav`: `selfPane = "%0"`, booted live pane (`bootLive`), `m.width = 48`, `f.paneW = 80` → `w` → run cmd → `workOpenMsg{cols: 129}` → `Update` returns a poll → drive it → the returned command produces `ResizePane` `"%0 72"`; `navCols() == 72`. Then `w` → `"%0 48"`.
  - `TestWorkNarrowFallback`: `f.paneW = 50` (cols 99) → `workNarrow`, `navCols() == 48`, no `ResizePane` call.
  - `TestWorkKeyWithoutStore`: nil store → `actionErr == "work board unavailable"`, `workMode == false`, nil command.
  - `TestWorkFocusMoves`: two boards (`/home/user/alpha` with cards in review and inbox, `/home/user/beta`); `j` → `workRepo == /home/user/beta`; `k`, `l` → `focusBoard`, `selCard` is the review card; `j` → the inbox card; `h` → `focusRepos`; `esc` → `workMode == false`.
  - `TestWorkKeysSwallowed`: in work mode, `1` and `/` → `f.sent` empty.
  - `TestWorkSelectionSurvivesRescan`: select beta's second card, then a scanned `pollMsg` whose boards drop that card and reorder repos → `selCard` returns beta's first card; then boards without beta → `selBoard` is the first board; no panic.
  - `TestWorkEmptyBoards`: store with no boards → `w` opens; `j`, `l`, `enter`, `D`, `+` produce no command and no panic; `selBoard` false.
  - `TestRepoOfLongestPrefix`: boards `/r/a`, `/r/a/sub` → `/r/a/sub/x` → `/r/a/sub`; `/r/a` → `/r/a`; `/r/ab` → `""`.
  - `TestCardSessionMatchesRepo`: a pane with `Card: "x"` in `/r/a` → found for repo `/r/a`, not for `/r/b`.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./internal/tui -run 'TestWork|TestRepoOf|TestCardSession'`
Expected: FAIL

- [ ] **Step 3: Implement** per the Interfaces and Behaviour above. In `handleKey`, route to `handleWorkKey` after the existing confirm prompts and before the main `switch`; `w` joins the main switch to enter.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./internal/tui`
Expected: PASS

---

### Task 8: Work mode view and clicks

**Files:**
- Modify: `internal/tui/work.go` (view, layout, click mapping, hints), `internal/tui/model.go` (`View`, `handleMouse`, `viewFooter` hints and help)
- Test: `internal/tui/work_test.go`

**Covering tests:** `go test ./internal/tui`

**Interfaces:**
- Consumes: Task 7's state, `work.ShortSlug`.
- Produces:
  - ```go
    type workLayout struct {
        twoCol           bool // wide: both boxes; narrow: one box, the focused column
        rows             int  // visible body rows per column
        repoStart        int  // first visible repo index
        boardStart       int  // first visible board-row index
        board            []boardRow
    }
    type boardRow struct {
        heading string // non-empty for a heading row
        card    int    // index into the selected board's Cards; -1 for a heading
    }
    func (m Model) workLayout() workLayout
    func (m Model) workRowAt(x, y int) (focus workFocus, idx int, ok bool)
    func (m Model) viewWork() string
    ```
    `workLayout` is the single source of geometry for `viewWork` and `workRowAt`, the way `pickerLayout` is for the picker. Scrolling keeps the selection visible: `start = max(0, sel-rows+1)`.

Geometry (pinned so draw and click agree):
- Wide: two boxes side by side across `navCols()` — left `workRepoCols` titled `repos`, right `workBoardCols` titled with the selected repo's basename — then a joiner row (`├…┴┴…┤`), the footer rows inside one full-width box, and a bottom border; `m.focused` colours the whole frame as `frame()` does. Narrow: a single `frame()` titled `repos` or the repo's basename, showing only the focused column.
- Body row `y = 1` is the first row under the top border. The repo column's first body row is the column header (`repo  rv im pl in`, `footStyle`), so repo `i` is at `y = 2 + i - repoStart`; board row `j` is at `y = 1 + j - boardStart`. In wide mode, `x < workRepoCols` is the repo column.
- Repo row (inner 24 cells): cursor cell, basename truncated/padded to 10, `●` if any pane has `repoOf(p.Path) == Repo` else space, then the four counts rv im pl in, each right-aligned in 3 cells, `·` for zero.
- Board rows (inner 40 cells): headings `REVIEW`, `IMPLEMENTING`, `PLANNED`, `SPECCED`, `INBOX` (`titleStyle`), omitted when empty. A card row is cursor cell, `●` if `cardSession` finds a pane else space, a space, `ShortSlug` padded to 20, a space, then right text truncated to 16: `⏳ <ShortSlug(After)>` when waiting, else `Detail`, else `from <ShortSlug(From)>` when `From` is set. An empty board shows `nothing open`.
- The selection in the focused column renders `cursorStyle("▸")`; in the other column `footStyle("▸")`.
- Footer hints: repos focus `↑↓ repo`, `→ open board`, `+ add`, `w sessions`, `? help`; board focus `↑↓ card`, `enter launch`, `D done`, `+ add`, `← repos`, `w sessions`, `? help`. `?` in work mode lists the spec's key table.

- [ ] **Step 1: Write the failing tests:**
  - `TestWorkViewRows`: one board with a review card (`Detail ""`), an implementing card with `Detail "4/9"` and a tagged live pane, a planned card with `Detail "7 tasks"`, an inbox card `From` set, an inbox card waiting (and with a `Detail`) → `viewWork()` contains `REVIEW`, `IMPLEMENTING`, `PLANNED`, `INBOX`, not `SPECCED`; the implementing row contains `●` and `4/9`; the waiting row contains `⏳` and not its `Detail`; the `from` row contains `from `; no row contains a `YYYY-MM-DD-` prefix.
  - `TestWorkViewRepoCounts`: `Counts{Review: 2, Implementing: 1}` → its row contains `2  1  ·  ·`; a repo with a live pane shows `●`.
  - `TestWorkViewNarrowShowsOneColumn`: narrow, repos focus → contains `rv im pl in`, not `REVIEW`; after `l` → contains `REVIEW`, not `rv im pl in`.
  - `TestWorkClickSelects`: wide, `m.width = 72`, `m.height = 30`; click `(2, 3)` → `workRepo` is the second board, focus repos; click `(30, 2)` → `focusBoard` and `workCard` is the card on board row 1 (row 0 is a heading); click on a heading row changes nothing.
  - `TestWorkLayoutScrolls`: 40 inbox cards, `m.height = 20`, select the last → `boardStart > 0` and the last card's row is drawn.
  - `TestWorkHelpListsKeys`: `?` in work mode → footer contains `D done` and `enter launch`.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./internal/tui -run 'TestWorkView|TestWorkClick|TestWorkLayout|TestWorkHelp'`
Expected: FAIL

- [ ] **Step 3: Implement.** `View()` renders `viewWork()` when `workMode` (picker first, as now). `handleMouse` maps through `workRowAt` in work mode, sets focus to the clicked column, and returns `retarget()` batched with the existing border command.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./internal/tui`
Expected: PASS

---

### Task 9: The right pane — command identity and the card preview

**Files:**
- Modify: `internal/tui/model.go` (`retarget`, `retargetMsg`, `livePaneMsg`/`liveGone` resets, `poll` retitle), `internal/tui/work.go`
- Test: `internal/tui/work_test.go`

**Covering tests:** `go test ./internal/tui`

**Interfaces:**
- Consumes: `hub.ViewFileCmd`, `hub.AttachCmd`, `hub.PlaceholderCmd`, `selCard`, `cardSession`, `work.OneLine`.
- Produces:
  - ```go
    type liveView struct {
        target string // session the pane attaches to; "" for a file or the placeholder
        paneID string // that session's pane, for retitling; "" when no session
        cmd    string // what the live pane runs — retarget's identity
        title  string
    }
    func (m Model) liveView() liveView
    ```
  - Model field `liveCmd string`; `retargetMsg` gains `cmd string`.

Behaviour:
- Sessions mode: exactly today's target, command and title.
- Work mode: `selCard()`; a live tagged session (`cardSession`) → attach to it with `liveTitleFor` its pane; else `Preview != ""` → `ViewFileCmd(Preview)`, title `work.OneLine(card.Title, 120)`, `target == ""`; else the placeholder with title `no card`.
- `retarget` returns nil when `liveView().cmd == m.liveCmd`; otherwise it respawns that command and returns `retargetMsg{target, cmd, title}`; the handler stores both `liveTarget` and `liveCmd`. `livePaneMsg` sets `liveTarget = ""`, `liveCmd = hub.PlaceholderCmd()` (the split runs the placeholder — this keeps today's "no respawn with nothing selected"); `liveGone` clears both.
- With no session target, `resizeLive` (already nil on `liveTarget == ""`) and `visitedFunc` (never matches `""`) treat the pane as nothing selected. The poll's retitle in work mode uses `liveView().paneID` and is skipped when it is `""`, so a file view's title is never overwritten with `no session`.
- Leaving work mode retargets to the selected session through `leaveWork`.

- [ ] **Step 1: Write the failing tests:**
  - `TestWorkPreviewShowsCardFile`: booted live pane, work mode, a card with `Preview "/home/user/sprocket-v2/.coop/work/2026-11-30-fix-login/plan.md"` and no session → `retarget()`'s message respawns `hub.ViewFileCmd(that path)`; after `Update`, `liveTarget == ""` and `resizeLive() == nil`.
  - `TestWorkPreviewAttachesTaggedSession`: a pane `%3` in session `beta` with `Card` set to the selected slug and `Path` in the repo → `hub.AttachCmd("cc", "beta")`.
  - `TestWorkRepoFocusPreviewsFirstCard`: repo focus on a board → the first card's file; on an empty board → `hub.PlaceholderCmd()`.
  - `TestWorkFileViewNeverMarksVisited`: while a file is shown and `f.activePane` is the live pane, a done-tracked session stays `done` across a poll, and the poll writes no title to the live pane.
  - `TestRetargetComparesCommand`: moving between two cards with no sessions respawns twice (both `liveTarget == ""`; the old name comparison would have returned nil).
  - `TestLeavingWorkRetargetsSession`: from a file view, `w` → the next respawn is `hub.AttachCmd("cc", <selected session>)`.
  - `TestWorkPreviewTitleIsFlattened`: a card title `"fix\x1b]2;pwn\x07 login"` → the title in the `retargetMsg` contains no control rune.
  - Existing retarget/live-pane tests pass unchanged.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./internal/tui -run 'TestWorkPreview|TestWorkRepoFocusPreviews|TestWorkFileView|TestRetargetCompares|TestLeavingWork'`
Expected: FAIL

- [ ] **Step 3: Implement** `liveView` and rewire `retarget` and the poll's retitle onto it.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./internal/tui`
Expected: PASS

---

### Task 10: Add and dismiss from the board

**Files:**
- Modify: `internal/tui/work.go`, `internal/tui/model.go` (`handleKey` confirm routing, `handleMouse` guard, `viewFooter`)
- Test: `internal/tui/work_test.go`

**Covering tests:** `go test ./internal/tui`

**Interfaces:**
- Consumes: `WorkStore.Add`, `WorkStore.Done`, `selBoard`, `selCard`.
- Produces:
  - Model fields: `workAdding bool`, `workText string`, `confirmDone string` (slug; `""` = disarmed), `confirmDoneRepo string`.
  - `type workChangedMsg struct{ err error; adding bool }`
  - `func (m Model) workAddCmd(repo, text string) tea.Cmd`, `func (m Model) workDoneCmd(repo, slug string) tea.Cmd` — the latter passes reason `"dismissed in coop"`.
  - `func (m Model) handleWorkAddKey(msg tea.KeyMsg) (tea.Model, tea.Cmd)` — the same edit vocabulary as `handleAddKey` (esc, enter, backspace, space, runes).

Behaviour:
- `+` (either focus): no selected repo → `actionErr = "no repo selected"`; else `workAdding = true`, `workText = ""`. While adding, the footer shows `add to <repo basename>: <text>▌` with hints `enter add`, `esc cancel`. `enter` on blank text does nothing; otherwise → `workAddCmd`.
- `D` (board focus, a card selected) → arm `confirmDone`; the footer is `viewConfirm(inner, "done <short slug>?", "y confirm", "esc cancel")`. `y` → `workDoneCmd`; any other key disarms and is swallowed.
- `workChangedMsg`: an error → `actionErr = "add: …"` or `"done: …"` (the add prompt stays up, text intact); success → `workAdding = false`, `scanDue = true`, return `m.poll()`.
- Clicks are inert while adding or while `confirmDone` is armed.

- [ ] **Step 1: Write the failing tests:**
  - `TestWorkAddRoundTrip`: `+`, type `fix the thing`, `enter` → run cmd → `fakeWork.adds == [[<repo> "fix the thing"]]`; `Update` returns a poll whose message has `scanned == true`; `workAdding == false`.
  - `TestWorkAddErrorKeepsPrompt`: fake `err` set → `actionErr` starts with `add: `, `workAdding` true, `workText` intact.
  - `TestWorkDoneConfirm`: board focus on a card, `D` → footer contains `done <short>?`; `y` → `dones == [[<repo> <slug>]]`, `reasons == ["dismissed in coop"]`; the follow-up poll scans.
  - `TestWorkDoneCancelled`: `D`, then `n` → no `Done` call, disarmed.
  - `TestWorkClickInertWhileConfirming`: `D` armed, click a repo row → selection unchanged, still armed.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./internal/tui -run 'TestWorkAdd|TestWorkDone|TestWorkClickInert'`
Expected: FAIL

- [ ] **Step 3: Implement** per the Behaviour above; the confirm and the add prompt are handled in `handleKey` before `handleWorkKey`, beside the existing confirms.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./internal/tui`
Expected: PASS

---

### Task 11: Launch from a card

**Files:**
- Modify: `internal/tui/work.go`, `internal/tui/model.go` (`newSessionCmd` gains a card parameter; its two callers pass `""`)
- Test: `internal/tui/work_test.go`

**Covering tests:** `go test ./internal/tui`

**Interfaces:**
- Consumes: `hub.PromptCommand`, `hub.UniqueSessionName`, `hub.CardMarker`, `work.ShortSlug`, `cardSession`, `leaveWork`.
- Produces:
  - `func cardPrompt(stage work.Stage, slug string) string` — inbox `/coop:brainstorm <slug>`, specced `/coop:plan <slug>`, planned and implementing `/coop:sdd <slug>`, anything else `""`. The one place to change if a positional slash command turns out not to run (see Task 12).
  - `func (m Model) newSessionCmd(name, dir, cmd, card string) tea.Cmd` — after `NewSession` succeeds and `card != ""`, `ActivePane(name)` then `SetPaneOption(id, hub.CardMarker, card)`, both best-effort with a comment (a miss costs the card's `●`, never the session). `createdMsg` carries only `NewSession`'s error.
  - Model field `confirmLaunch string` (slug; `""` = disarmed).
  - `func (m Model) launchCard(c work.Card, repo string, confirmed bool) (Model, tea.Cmd)`

`enter` on a card, first match:
1. `m.pendingSession != ""` → `actionErr = "a session is still starting"`.
2. `cardSession` finds a pane → `selectedID` = it; `leaveWork()`.
3. `Waiting && !confirmed` → arm `confirmLaunch`; the footer is `viewConfirm(inner, "<short> waits on <short after> — launch anyway?", "y launch", "esc cancel")`; `y` re-enters with `confirmed = true`, anything else disarms and is swallowed.
4. Review → `actionErr = "<short> is in review — waiting on your commit and /coop:ledger close"`.
5. Otherwise: `name := hub.UniqueSessionName(m.sessionNames(), filepath.Base(repo)+"-"+work.ShortSlug(slug))`; `pendingSession = name`; `workMode = false`; `repin = true`; return `newSessionCmd(name, repo, hub.PromptCommand(m.claudeCmd, cardPrompt(stage, slug)), slug)`. The existing `createdMsg → poll → pendingSession` path selects the new session; the `pollMsg` re-pin restores the 48-column nav.

- [ ] **Step 1: Write the failing tests** (repo `/home/user/sprocket-v2`, slug `2026-11-30-fix-login`, `toolboxCmd` nil so the command is unwrapped, `f.activePane = "%7"`):
  - `TestLaunchInboxCard`: `enter` → run the cmd → `f.created[0] == {"sprocket-v2-fix-login", "/home/user/sprocket-v2", "claude '/coop:brainstorm 2026-11-30-fix-login'"}`; `f.paneOpts["%7/@coop_card"] == "2026-11-30-fix-login"`; `workMode == false`; `pendingSession == "sprocket-v2-fix-login"`.
  - `TestLaunchPromptByStage`: specced → `/coop:plan …`; planned → `/coop:sdd …`; implementing with no session → `/coop:sdd …`.
  - `TestLaunchReviewCardRefuses`: no `created`; `actionErr` contains `/coop:ledger close`.
  - `TestLaunchJumpsToTaggedSession`: pane `%3` with `Card` = slug, `Path` = repo → no `created`; `selectedID == "%3"`; `workMode == false`.
  - `TestLaunchTagInOtherRepoIsNotAJump`: the same slug on a pane in `/home/user/alpha` → launches.
  - `TestLaunchWaitingConfirms`: waiting card → `enter` → footer contains `waits on` and `launch anyway?`; `n` → nothing created; `enter`, `y` → created.
  - `TestLaunchNameUnique`: a session already named `sprocket-v2-fix-login` → `sprocket-v2-fix-login-2`.
  - `TestLaunchRefusedWhilePending`: launch once (do not deliver `createdMsg`), press `w`, deliver the `workOpenMsg`, `l`, `enter` on the same card → no second `NewSession` call; `actionErr == "a session is still starting"`.
  - `TestLaunchTagFailureStillCreates`: `f.unknownOpts = ["@coop_card"]` → `createdMsg.err == nil`, one session created.
  - `TestLaunchRepinsNav`: `selfPane` set, wide work mode, launch → `createdMsg` → poll → the `pollMsg` returns the `ResizePane` `"%0 48"` command.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./internal/tui -run TestLaunch`
Expected: FAIL

- [ ] **Step 3: Implement** `cardPrompt`, the `newSessionCmd` card parameter, `launchCard` and the `confirmLaunch` routing (beside the other confirms in `handleKey`; clicks inert while armed).

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./internal/tui`
Expected: PASS

---

### Task 12: Wiring, docs, e2e

**Files:**
- Modify: `cmd/coop/main.go` (pass the store via `WithWork`)
- Modify: `docs/work.md`, `CLAUDE.md`, `README.md`
- Modify: `scripts/e2e-smoke.sh`

**Covering tests:** `go build ./... && go test ./... && scripts/e2e-smoke.sh`

**Interfaces:**
- Consumes: `tui.WorkStore`, `Model.WithWork`, `work.Boards`, `work.Add`, `work.Done`.

- [ ] **Step 1: Wire the store in `main.go`:** `m = m.WithWork(&tui.WorkStore{…})` with `Boards: work.Boards`, `Add` calling `work.Add(repo, text, work.AddOptions{}, time.Now())` and discarding the card, `Done` calling `work.Done(repo, []string{slug}, reason, time.Now())`.

- [ ] **Step 2: e2e.** Before the `zstub` session is created, make `$TMPD/zstub` a repo holding one card: `mkdir -p "$TMPD/zstub/.git" "$TMPD/zstub/.coop/work/2026-01-01-smoke-card"` and a `task.md` reading `smoke card`. After the retarget check: send `w`, `wait_for "rv im pl in"`; send `Right`, `wait_for "smoke-card"`; send `w`, then poll until the nav no longer shows `rv im pl in` (fail with a capture otherwise); `echo "ok: work board opens and closes"`. No config change, so the picker's `Down Down` later in the script still lands on the add row. Launch is not exercised (the fake claude takes no arguments), the same accepted gap as duplicate.

- [ ] **Step 3: Docs.**
  - `docs/work.md`: a section on resurfacing — the `SessionStart` work note (what it lists, the cap, every source including `compact`); the board (`w`, the two columns and what `●`, `·`, `⏳`, `from` mean, why waiting cards are uncounted); the key table from the spec; launch-from-card (the stage → skill table, the waiting confirm, jump-not-relaunch, the `<repo>-<card>` session name, `@coop_card`).
  - `CLAUDE.md`: the work store section gains the note and the board in a paragraph each; `internal/tui` is now `model.go` plus `work.go`; a TUI conventions bullet on work mode (scan every 5th tick on `pollMsg`, `navCols` 72 / narrow fallback, `liveView` command identity, a file view having no session target); `@coop_card` joins the list of other user options with its not-a-boundary note; the `coop hook` paragraph says stdout carries the toolbox and work notes.
  - `README.md`: `w` in the key table; one line on the work note.

- [ ] **Step 4: Run the gate**

Run: `go build ./... && go test ./... && scripts/e2e-smoke.sh`
Expected: build clean, all tests PASS, e2e ends with every `ok:` line including `ok: work board opens and closes`.

- [ ] **Step 5: Manual check for the human (not the implementer):** in a real hub, `enter` on an inbox card and confirm that the positional `'/coop:brainstorm <slug>'` runs the plugin skill as the session's first prompt. If it does not, change `cardPrompt` to plain language (`Use the coop:brainstorm skill on card <slug>.`, likewise for plan and sdd) — nothing else changes.
