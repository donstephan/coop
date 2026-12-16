# `/coop:work` Implementation Plan

> **For agentic workers:** execute this plan with `/coop:sdd 2026-12-16-coop-work-skill`. No git write commands — the human does all git. Every task declares `**Files:**` and `**Covering tests:**`; touch nothing else. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace `/coop:commander` with `/coop:work`, a skill that lists the free cards ranked by a new per-card priority and takes one in the calling session, and give cards a short title.

**Architecture:** Priority and title are two new header lines in a card's `task.md`, read by `internal/work` and written by one header rewriter. `internal/fleet` keeps the board's start-and-tag and gains `ReadNext` (rank and filter) and `Take` (tag the caller's pane), built on the carrier and overlap rules `Launch` used; everything else in `fleet` and every commander verb is deleted. The skills are markdown: one new `work` skill, a `take` line in each step skill, a new `/coop:plan` handoff.

**Tech Stack:** Go (standard library, Bubble Tea for the TUI), tmux through the existing `fleet.Tmux` interface and fakes, markdown skills embedded with `go:embed`.

**Spec:** `.coop/work/2026-12-16-coop-work-skill/spec.md`

## Global Constraints

- No git write commands anywhere, in code, tests' instructions or skills.
- Unit tests never touch a real tmux: use `fakeTmux` (`internal/fleet/fake_tmux_test.go`) and `t.TempDir()`.
- No path, repo name or session name from a real machine in tests: `/home/user/…`, `sprocket-v2`, `alpha`, `beta`.
- Priority levels are exactly `high`, `normal`, `low`. `normal` is stored as no `priority:` line.
- A short title is one line, at most 50 runes, no control characters.
- Header line order in `task.md` is always `from:`, `after:`, `priority:`, `title:` — the two old keys first, so an older `coop` binary still reads them.
- `coop work priority` is never granted and gets no `--priority` on `add`. `next`, `take` and `title` are granted.
- `take` writes nothing inside the repo.
- Skills issue each `coop work` call as its own plain Bash command; no `$(…)`, no `&&`, no `>>`.
- Match the style of the file being edited; comments explain why, not what.
- Tasks run in order. Task 5 deletes code Tasks 3 and 4 stop using; do not delete early.

## Review Focus

1. A title that is empty after trimming, longer than 50 runes, or carries a newline or control character is refused by `SetTitle` and `Add`, and such a `title:` line already in a file reads as no title (Task 1).
2. A card whose task text looks like a header (`after: x` as its first line, stored behind a leading blank line) keeps that text as its description after `SetPriority` and `SetTitle`, and after the level is set back to `normal` (Task 1).
3. `take` run from a directory in one repo while the pane's session path is in another refuses and tags nothing (Task 3).
4. `next` with tmux unreachable still lists the cards and says sessions were not checked, instead of failing (Task 3).
5. `SetPriority`/`SetTitle` on a card directory with no `task.md` returns an error and creates no file (Task 1).

---

### Task 1: Priority and title in the card header

**Files:**
- Create: `internal/work/header.go`
- Create: `internal/work/header_test.go`
- Modify: `internal/work/work.go` (Card, `parseTask`, `load`)
- Modify: `internal/work/store.go` (`AddOptions`, `Add`)

**Covering tests:** `go test ./internal/work -run 'TestHeader|TestSetPriority|TestSetTitle|TestSetHeader|TestAddTitle|TestWaiting|TestAdd'`

**Interfaces:**
- Produces:
  - `Card.Priority string` (`json:"priority,omitempty"`): `"high"`, `"low"` or `""` for normal.
  - `Card.Name string` (`json:"name,omitempty"`): the short title, `""` when none. `Card.Title` keeps its meaning (first body line).
  - `func ValidName(s string) bool`
  - `func PriorityRank(p string) int` — `high` 0, `""` 1, `low` 2.
  - `func Label(c Card) string` — `c.Name` when set, else `ShortSlug(c.Slug)`.
  - `func SetPriority(repo, slug, level string) error` — level is `high`, `normal` or `low`.
  - `func SetTitle(repo, slug, title string) error`
  - `AddOptions.Title string`

- [ ] **Step 1: Write the failing tests** in `internal/work/header_test.go`. Each makes a repo with `t.TempDir()` and cards with `Add`.

```go
func TestHeaderReadsPriorityAndTitle(t *testing.T)
// task.md "from: a\nafter: b\npriority: high\ntitle: Toolbox image cleanup\n\nDelete old images\n"
// (cards a and b exist) → From "a", After "b", Priority "high",
// Name "Toolbox image cleanup", Title "Delete old images".
// "priority: urgent" → Priority "". "priority: normal" → Priority "".
// "title: " + 51 x's → Name "". A title line holding "\x1b[31m" → Name "".

func TestSetPriority(t *testing.T)
// normal card → SetPriority high → Get().Priority == "high", Title unchanged;
// → low → "low"; → normal → "" and the file has no "priority:" line.
// SetPriority(repo, slug, "urgent") → error, file unchanged.
// A done card → error. An unknown slug → error wrapping os.ErrNotExist.

func TestSetTitle(t *testing.T)
// SetTitle sets Name; a second SetTitle replaces it (one "title:" line in the file).
// "", "   ", 51 runes, "a\nb", "a\tb" → error, file unchanged.
// Leading/trailing spaces are trimmed. A done card is allowed.

func TestSetHeaderKeepsOtherFields(t *testing.T)
// Card added with From and After: SetPriority then SetTitle → From, After,
// Priority, Name and Title all read back; the file's header lines are in
// the order from, after, priority, title; the body bytes after the blank
// line are identical to before.

func TestSetHeaderKeepsHeaderLikeText(t *testing.T)
// Add(repo, "after: not a header", …) → SetTitle → Title is still
// "after: not a header" and After is "". SetPriority high then normal on a
// card with no other header → Title still "after: not a header".

func TestSetHeaderNeedsTaskFile(t *testing.T)
// A card directory made by hand with no task.md → SetPriority and SetTitle
// return an error and task.md still does not exist.

func TestAddTitle(t *testing.T)
// Add(repo, "Delete superseded toolbox images automatically", AddOptions{Title: "Toolbox image cleanup"}, now)
// → Name "Toolbox image cleanup", slug == now's date + "-toolbox-image-cleanup".
// With Slug also set, the slug comes from Slug. An invalid Title → error, no card directory created.
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/work -run 'TestHeader|TestSetPriority|TestSetTitle|TestSetHeader|TestAddTitle'`
Expected: FAIL to compile (`SetPriority` undefined).

- [ ] **Step 3: Extend the reader in `internal/work/work.go`.** Change `parseTask` to return a struct:

```go
type taskHeader struct{ From, After, Priority, Name, Title string }
func parseTask(path string) taskHeader
```

It recognises `priority:` (kept only when `high` or `low`) and `title:` (kept only when `ValidName`) as header lines exactly as it does `from:`/`after:`, in any order. `load` fills `c.Priority` and `c.Name`. Add the `Card` fields.

- [ ] **Step 4: Write `internal/work/header.go`.** `ValidName`, `PriorityRank`, `Label`, `SetPriority`, `SetTitle`, and one unexported rewriter both setters use:

```go
// setHeader rewrites task.md's header with key set to value ("" removes
// it), leaving the body bytes untouched.
func setHeader(repo, slug, key, value string) error
```

Rules: `Get` the card first (not found → its error). Read `task.md`; a read error is returned. Split into header and body with the same rule `parseTask` uses. Re-emit the header in the fixed order `from`, `after`, `priority`, `title`, each only when it has a valid value (so an invalid line already there is dropped). An empty resulting header is written as nothing when the body's first line is not `headerLike`, and as the single leading blank line when it is. Write to a temp file in the card directory and rename. `SetPriority` refuses a done card; `SetTitle` does not.

- [ ] **Step 5: `Add` in `internal/work/store.go`.** `AddOptions` gains `Title`. A non-empty `Title` that fails `ValidName` is an error before anything is created. With `Title` set and `Slug` empty, `base = NewSlug(opts.Title, now)`. The header written at creation includes `title: <Title>` after `from:`/`after:`.

- [ ] **Step 6: Run the covering tests**

Run: `go test ./internal/work -run 'TestHeader|TestSetPriority|TestSetTitle|TestSetHeader|TestAddTitle|TestWaiting|TestAdd'`
Expected: PASS

---

### Task 2: Order and show cards by priority and title

**Files:**
- Modify: `internal/work/board.go` (`Boards` sort)
- Modify: `internal/work/note.go` (`SessionNote`)
- Modify: `cmd/coop/workcli.go` (`workLs` only)
- Test: `internal/work/board_test.go`
- Test: `internal/work/note_test.go`
- Test: `cmd/coop/workcli_test.go`

**Covering tests:** `go test ./internal/work ./cmd/coop -run 'TestBoards|TestSessionNote|TestWorkLs'`

**Interfaces:**
- Consumes: `Card.Priority`, `Card.Name`, `PriorityRank`, `SetPriority`, `SetTitle` (Task 1).
- Produces: nothing new for later tasks.

- [ ] **Step 1: Write the failing tests.**

```go
// internal/work/board_test.go
func TestBoardsOrderByPriorityWithinStage(t *testing.T)
// Three inbox cards a, b, c (slug order); b high, a low → order b, c, a.
// A planned normal card still sorts before the high inbox card.
// A parked high card still sorts after every unparked card. Counts unchanged.

// internal/work/note_test.go
func TestSessionNoteShowsTitleAndPriority(t *testing.T)
// The capture line is exactly:
//   Follow-ups for this repo are captured with: coop work add "<what and why>" --title "<short title>" [--after <slug>]
// A card with Name "Toolbox image cleanup" and Priority high renders
//   "inbox        Toolbox image cleanup (<slug>) — <title> [high]"
// A card with neither renders exactly as today.

// cmd/coop/workcli_test.go
func TestWorkLsShowsTitleAndPriority(t *testing.T)
// ls orders a high inbox card before a normal one. Its line reads
//   "inbox         <slug>  Toolbox image cleanup — <title>  [high]"
// A low card ends "[low]"; a normal untitled card's line is unchanged.
// With --json the objects carry "priority" and "name".
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/work ./cmd/coop -run 'TestBoardsOrderByPriority|TestSessionNoteShowsTitle|TestWorkLsShowsTitle'`
Expected: FAIL

- [ ] **Step 3: Implement.** In `Boards`' card sort, after the parked and stage-rank comparisons, compare `PriorityRank`. In `workLs`' sort, compare `PriorityRank` after the stage rank and before `Waiting`. In `workLs`' text output print `Name — Title` in place of `Title` when `Name` is set, and `  [high]` / `  [low]` before the existing bracket suffix. In `SessionNote`, change the capture line as pinned above and render each card line as pinned above (`[high]`/`[low]` goes before `[waits on …]`).

- [ ] **Step 4: Update existing expectations** in the three test files that pin the old capture line or old `ls` lines, then run the covering tests.

Run: `go test ./internal/work ./cmd/coop -run 'TestBoards|TestSessionNote|TestWorkLs'`
Expected: PASS

---

### Task 3: `fleet.ReadNext` and `fleet.Take`

**Files:**
- Create: `internal/fleet/next.go`
- Create: `internal/fleet/next_test.go`
- Create: `internal/fleet/take.go`
- Create: `internal/fleet/take_test.go`
- Create: `internal/fleet/held.go` (carrier and overlap rules, moved out of `launch.go`)
- Modify: `internal/fleet/launch.go` (drop the moved `carries`, `overlap`, `BusyError`, `OverlapError`; `Launch` calls the moved ones)

**Covering tests:** `go test ./internal/fleet -run 'TestNext|TestTake|TestLaunch'`

**Interfaces:**
- Consumes: `work.Card.Priority/Name`, `work.PriorityRank` (Task 1); existing `work.List`, `work.Get`, `work.Claims`, `work.PlanFiles`, `work.RepoRoot`, `hub.StatusFor`, `fleet.StepOf`, `fleet.StatusWord`, `fakeTmux`.
- Produces:

```go
// held.go
type BusyError struct{ Session string }
type OverlapError struct{ Run, Path string }
var ErrNoPane = errors.New("this session was not started by coop")

// next.go
type Offer struct {
	Card work.Card
	Step string // brainstorm, plan or sdd
}
type Skip struct{ Slug, Reason string }
type Next struct {
	Offers         []Offer // ranked
	Skips          []Skip  // in slug order
	Review, Parked int
	NoTmux         bool // sessions could not be read
}
func ReadNext(tm Tmux, repo, self string) (Next, error) // self: the caller's pane id, "" for none
func FormatNext(n Next) []string

// take.go
func Take(tm Tmux, repo, slug, pane string) (step string, err error)
```

- [ ] **Step 1: Write the failing tests.** Build stores with `work.Add` plus hand-written `spec.md`, `plan.md`, `run/run.md` (with a `## Manifest` section), `done.md`, `parked.md`, and panes as `hub.Pane` values in `fakeTmux`, the way `launch_test.go` does.

```go
// next_test.go
func TestNextOffersByStageAndStep(t *testing.T)
// inbox → brainstorm, specced → plan, planned → sdd, implementing with no
// session → sdd. Review, done and parked cards are not offers; Review and
// Parked count them.

func TestNextRank(t *testing.T)
// level beats everything: a high inbox card ranks above a normal planned one,
// a low planned one below a normal inbox one.
// Same level: an inbox card another open card names in after: ranks above a
// planned card nothing waits on. A parked or done dependant does not count.
// Same level, neither unblocks: implementing, planned, specced, inbox.
// Same stage: slug order.

func TestNextSkipsCarriedCard(t *testing.T)
// A busy pane in this repo tagged with the card → Skip{slug, "session <name>"}.
// The same tag on a pane whose path is another checkout → still offered.
// An idle pane marked Finished → still offered. A hub pane → ignored.
// A pane whose ID equals self → still offered.

func TestNextSkipsWaiting(t *testing.T)
// Skip{slug, "after <other>"}.

func TestNextSkipsOverlap(t *testing.T)
// Planned card A's plan declares x.go; card B has a live manifest holding
// x.go → Skip{A, "overlaps <B>: x.go"}. A's own run.md is no overlap.
// Planned cards A and C both declare y.go, no sessions → both offered.
// Then a pane (not self) tagged C with Step "sdd" and C without run.md →
// Skip{A, "overlaps <C>: y.go"}. The same pane marked Finished and idle → A offered.

func TestNextWithoutTmux(t *testing.T)
// fakeTmux whose ListSessions errors → no error, NoTmux true, offers as
// with no sessions.

func TestFormatNext(t *testing.T)
// Tab-separated lines, in this order:
//   "card\t<slug>\t<stage>[ <detail>]\t<level>\t<step>\t<name or ->\t<title>"
//     level is high, normal or low; title is work.OneLine(c.Title, 200)
//   "skip\t<slug>\t<reason>"
//   "review\t<n>"   only when n > 0
//   "parked\t<n>"   only when n > 0
//   "note\tsessions not checked: tmux unreachable"   only when NoTmux
// e.g. "card\t2026-01-02-alpha\tplanned 7 tasks\thigh\tsdd\tToolbox image cleanup\tDelete old images"

// take_test.go
func TestTakeTagsPane(t *testing.T)
// Pane %1 in the repo, untagged. Take(tm, repo, slug, "%1") on a planned card
// → "sdd"; fake recorded SetPaneOption(%1, hub.CardMarker, slug),
// SetPaneOption(%1, hub.StepMarker, "sdd"), UnsetPaneOption(%1, hub.FinishedMarker).

func TestTakeRefuses(t *testing.T)
// Table: unknown slug (errors.Is os.ErrNotExist), done, review, parked,
// waiting → error, no option written.
// Another non-finished pane in this repo carries the card → *BusyError with its session.
// A finished idle carrier → succeeds.
// Overlap with another card's manifest, and with another pane's taken-for-sdd
// card → *OverlapError.

func TestTakeSameCardIsNoOp(t *testing.T)
// Pane %1 already tagged with slug → returns the card's current step, nil; no option written.

func TestTakeRetags(t *testing.T)
// Pane %1 tagged with another card → retagged with slug.

func TestTakeNeedsOwnPane(t *testing.T)
// pane "" → ErrNoPane. pane "%9" not in ListSessions → ErrNoPane.
// Pane %1's Path is in another repo than `repo` → error naming both, no option written.
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/fleet -run 'TestNext|TestTake'`
Expected: FAIL to compile.

- [ ] **Step 3: Write `internal/fleet/held.go`.** Move `BusyError`, `OverlapError` and `carries` from `launch.go` unchanged. Add `ErrNoPane`. Replace `overlap` with:

```go
// holder is a card and the files it holds.
type holder struct {
	Slug  string
	Paths []string
}

// holders is every card in repo holding files: each live run manifest
// (work.Claims), and each card a pane other than self carries with step
// "sdd" that has no manifest yet, holding its plan's declared files.
// A finished idle pane holds nothing.
func holders(repo string, panes []hub.Pane, self string) ([]holder, error)

// overlapWith is the first file slug's plan declares that another card in
// hs holds, as an *OverlapError; nil when none or the plan declares none.
func overlapWith(repo, slug string, hs []holder) error

// carrier is the session of a pane, other than self, that carries slug in
// repo and is not both finished and idle; "" when none.
func carrier(panes []hub.Pane, repo, slug, self string) string
```

Point `Launch` at `carrier(panes, repo, slug, "")` and `holders`/`overlapWith` so `TestLaunch*` still pass.

- [ ] **Step 4: Write `ReadNext` and `FormatNext` in `internal/fleet/next.go`.** `ReadNext`: `work.List`; `tm.ListSessions()` — on error set `NoTmux` and use no panes; `holders`. For each card in slug order: done → ignore; review → `Review++`; parked → `Parked++`; `carrier` non-empty → skip `session <name>`; waiting → skip `after <c.After>`; step `sdd` and `overlapWith` non-nil → skip `overlaps <Run>: <Path>`; otherwise an offer. Rank offers with a stable sort by the four keys in the spec's order; "unblocks" is: some card that is not done and not parked has `After == slug`.

- [ ] **Step 5: Write `Take` in `internal/fleet/take.go`**, in this order: `pane == ""` → `ErrNoPane`; `work.Get`; the parked, waiting, review, done refusals with the same messages `Launch` uses; `tm.ListSessions()` (error returned); find the pane whose `ID == pane`, absent → `ErrNoPane`; its `work.RepoRoot(Path)` differs from `repo` → error `this session is in <root>, not <repo>`; its `Card == slug` → return the step, nil; `carrier` non-empty → `*BusyError`; step `sdd` → `overlapWith`; then `SetPaneOption(pane, hub.CardMarker, slug)` (its error is returned), `SetPaneOption(pane, hub.StepMarker, step)` and `UnsetPaneOption(pane, hub.FinishedMarker)` (both best-effort).

- [ ] **Step 6: Run the covering tests**

Run: `go test ./internal/fleet -run 'TestNext|TestTake|TestLaunch'`
Expected: PASS

---

### Task 4: The `next`, `take`, `priority` and `title` verbs, their grants, and Codex

**Files:**
- Modify: `cmd/coop/workcli.go` (`workUsage`, `workFlags`, `runWorkCLI`)
- Modify: `cmd/coop/workfleet.go` (add `lockTake`)
- Modify: `cmd/coop/hookcli.go` (`codexWorkVerbs`, `codexApproves`, `codexNote`)
- Modify: `internal/work/store.go` (`Grants`, `BareGrants`)
- Test: `cmd/coop/workcli_test.go`
- Test: `cmd/coop/hookcli_test.go`
- Test: `cmd/coop/workgrants_test.go`
- Test: `internal/work/store_test.go`

**Covering tests:** `go test ./cmd/coop ./internal/work -run 'TestWorkNext|TestWorkTake|TestWorkPriority|TestWorkTitle|TestWorkAddTitle|TestCodex|TestGrants|TestSessionSettings|TestSessionGrants'`

**Interfaces:**
- Consumes: `fleet.ReadNext`, `fleet.FormatNext`, `fleet.Take`, `fleet.BusyError`, `fleet.OverlapError`, `fleet.ErrNoPane` (Task 3); `work.SetPriority`, `work.SetTitle`, `AddOptions.Title` (Task 1); the existing seams `fleetTmux`, `fleetHome`, `codexSandboxed`.
- Produces: the CLI surface the skills call —
  - `coop work next` → `FormatNext` lines on stdout, exit 0.
  - `coop work take <slug>` → prints the step, exit 0; refusals on stderr, exit 1:
    `coop work: <slug> is running in <session>`, `coop work: <slug> overlaps <other>: <path>`, `coop work: this session was not started by coop`.
  - `coop work priority <slug> high|normal|low`
  - `coop work title <slug> <title>`
  - `coop work add … --title <title>`

- [ ] **Step 1: Write the failing tests.**

```go
// cmd/coop/workcli_test.go — drive runWorkCLI with fleetTmux swapped for a fake, as the launch tests do
func TestWorkNext(t *testing.T)        // prints FormatNext's lines for a store with one planned card; exit 0
func TestWorkTake(t *testing.T)        // TMUX_PANE=%1 (t.Setenv), pane %1 in the repo → prints "sdd", tags recorded
func TestWorkTakeRefusals(t *testing.T) // the three stderr lines above, exit 1; TMUX_PANE unset → the "not started by coop" line
func TestWorkPriority(t *testing.T)    // sets high; "normal" clears; "urgent" → exit 1; one positional or three → usage, exit 2
func TestWorkPrioritySandboxed(t *testing.T) // codexSandboxed stubbed true → exit 1, the "asks your partner first" line, file unchanged
func TestWorkTitle(t *testing.T)       // sets the title; an invalid one → exit 1
func TestWorkAddTitle(t *testing.T)    // add "text" --title "Toolbox image cleanup" prints a slug ending "-toolbox-image-cleanup"

// cmd/coop/hookcli_test.go
func TestCodexApprovesWorkVerbs(t *testing.T)
// Approved (with codexCoopIsSelf stubbed true): "coop work finished", "coop work next",
// "coop work take 2026-01-02-alpha".
// Not approved: "coop work take", "coop work take a b", "coop work take ../x",
// "coop work sessions", "coop work status", "coop work priority a high", "coop work title a b".

// internal/work/store_test.go
func TestGrants(t *testing.T)
// Grants() is exactly, in order: add, ls, path, run, claims, ledger, unpark,
// finished, note, next, take, title — each prefixed "coop work ".
// BareGrants() is exactly: ls, claims, ledger, finished, next.
// Neither holds done, rm, park or priority.
```

`Grants()` still lists the six commander verbs after this task's edit removes them — update `workgrants_test.go` expectations to the new list in this task; the verbs' code goes in Task 5.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./cmd/coop ./internal/work -run 'TestWorkNext|TestWorkTake|TestWorkPriority|TestWorkTitle|TestWorkAddTitle|TestCodexApprovesWorkVerbs|TestGrants'`
Expected: FAIL

- [ ] **Step 3: `lockTake` in `cmd/coop/workfleet.go`.**

```go
// lockTake serialises takes across sessions: a blocking flock on
// take.lock under home's coop state directory (~/.local/state/coop),
// which is outside every repo so an approved Codex take writes nothing a
// session could have symlinked.
func lockTake(home string) (release func(), err error)
```

- [ ] **Step 4: Wire the verbs in `cmd/coop/workcli.go`.** `workFlags`: `"next": {}`, `"take": {}`, `"priority": {}`, `"title": {}`, and `"title": true` added to `add`'s flags. Arity: `take` one positional; `priority` and `title` two; `next` none. `priority` joins the `codexSandboxed` refusal with `done`, `rm`, `park`. `take` reads `TMUX_PANE`, takes `lockTake(fleetHome())` (a lock error is a failure), calls `fleet.Take`, and maps `*BusyError`, `*OverlapError` and `ErrNoPane` to the three lines above. `next` passes `os.Getenv("TMUX_PANE")` as `self`. Update `workUsage`.

- [ ] **Step 5: Grants and Codex.** Rewrite `Grants`/`BareGrants` to the lists pinned in `TestGrants`. In `hookcli.go`, `codexWorkVerbs` becomes `{"coop work finished", "coop work next"}` and `codexApproves` also accepts exactly four words `coop work take <s>` where `work.ValidSlug(s)`; both still require `codexCoopIsSelf`. Update the comment above `codexWorkVerbs` to say why these three. `codexNote`: the verb list becomes `finished, next, take, done, rm, park or priority`, and the skill list gains `$coop-work`.

- [ ] **Step 6: Run the covering tests**

Run: `go test ./cmd/coop ./internal/work -run 'TestWorkNext|TestWorkTake|TestWorkPriority|TestWorkTitle|TestWorkAddTitle|TestCodex|TestGrants|TestSessionSettings|TestSessionGrants'`
Expected: PASS

---

### Task 5: Remove the commander's Go

**Files:**
- Delete: `internal/fleet/launch.go`, `internal/fleet/launch_test.go`
- Delete: `internal/fleet/round.go`, `internal/fleet/round_test.go`
- Delete: `internal/fleet/status.go`, `internal/fleet/status_test.go`
- Delete: `internal/fleet/watch.go`, `internal/fleet/watch_test.go`
- Delete: `internal/fleet/sessions.go`, `internal/fleet/sessions_test.go`
- Delete: `internal/work/approve.go`, `internal/work/approve_test.go`
- Delete: `cmd/coop/detach.go`, `cmd/coop/detach_test.go`
- Create: `internal/work/planfiles.go`, `internal/work/planfiles_test.go` (`PlanFiles` and its tests, moved unchanged from `approve.go`/`approve_test.go`)
- Create: `internal/fleet/status_word.go` (`StatusWord`, moved unchanged from `sessions.go`, with its test cases in `internal/fleet/fleet_test.go`)
- Modify: `internal/fleet/fleet.go` (package comment)
- Modify: `internal/fleet/fleet_test.go`
- Modify: `internal/work/work.go` (drop `Card.Approved` and its line in `load`)
- Modify: `internal/work/store.go` (drop `RoundDir`, `roundDirPath`, `RoundFile`, and `"commander/"` from `dockerignoreLines`)
- Modify: `internal/work/store_test.go`
- Modify: `cmd/coop/workcli.go` (drop `launch`, `sessions`, `status`, `watch`, `round`, `approve`, `launchAgent`, the watch timeout block)
- Modify: `cmd/coop/workcli_test.go`
- Modify: `cmd/coop/workfleet.go` (keep `fleetTmux`, `fleetHome`, `passwdHome`, `lockTake`; drop the rest)
- Modify: `cmd/coop/workfleet_test.go`
- Modify: `cmd/coop/toolscli.go` (drop `prepare`, `toolsPrepare`, `toolsPrepareRun`, `prepareSpawn`, and `newToolboxCmd`'s `detach` parameter)
- Modify: `cmd/coop/toolscli_test.go`
- Modify: `cmd/coop/main.go` (the `newToolboxCmd` call)

**Covering tests:** `go build ./... && go vet ./... && go test ./internal/fleet ./internal/work ./cmd/coop`

**Interfaces:**
- Consumes: Tasks 3 and 4 already moved every rule `next`/`take` need out of `launch.go`.
- Produces: `newToolboxCmd(home, configPath string)` (two parameters). `internal/fleet` exports only `Tmux`, `StepMarker`, `StepOf`, `Prompt`, `SessionName`, `Start`, `StatusWord`, and Task 3's names.

- [ ] **Step 1: Write the failing test** in `cmd/coop/workcli_test.go`:

```go
func TestWorkRemovedVerbs(t *testing.T)
// For each of launch, sessions, status, watch, round, approve:
// runWorkCLI([]string{"work", verb, …}) exits 2 and prints usage, and the
// usage text names none of them.
```

and in `internal/work/store_test.go`:

```go
func TestStoreWritesNoCommanderDir(t *testing.T)
// After Add, .coop/commander does not exist and .coop/.dockerignore holds
// "work/" and "ledger/" and no "commander/" line.
// A .dockerignore that already has a "commander/" line keeps it (lines are only appended).
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./cmd/coop ./internal/work -run 'TestWorkRemovedVerbs|TestStoreWritesNoCommanderDir'`
Expected: FAIL

- [ ] **Step 3: Delete and trim** as the Files list says. Before deleting `launch.go`, confirm nothing but its own tests calls `Launch` or `LaunchOptions` (`internal/tui/work.go` uses only `StepOf`, `Prompt`, `SessionName`, `Start`). Delete every test of removed code (`TestLaunch*`, `TestParseRound*`, `TestClassify*`, `TestBuild*`, `TestWake*`, `TestWatch*`, `TestSessions*`, `TestFormatSession`, `TestCLILauncher*`, `TestFleetLaunchOptionsIgnoreEnv`, `TestCLIConfigPath`, `TestDetached*`, `TestToolsPrepare*`, the approve tests, and any `launch`/`sessions`/`status`/`watch`/`round`/`approve` case in `workcli_test.go`). An existing `.coop/commander/` on disk is never touched by code.

- [ ] **Step 4: Fix what the compiler names.** Update the `fleet` package comment to describe what is left: the board's start-and-tag, and `next`/`take`. Update the comment on `fleetTmux` in `workfleet.go`.

- [ ] **Step 5: Run the covering tests**

Run: `go build ./... && go vet ./... && go test ./internal/fleet ./internal/work ./cmd/coop`
Expected: PASS, and `grep -rn "RoundDir\|Approved\|startDetached\|fleet.Launch" --include=*.go .` prints nothing.

---

### Task 6: Priority and title on the board

**Files:**
- Modify: `internal/tui/work.go`
- Modify: `internal/tui/model.go` (prompt state, key guard, footer)
- Modify: `cmd/coop/main.go` (the `tui.WorkStore` literal)
- Test: `internal/tui/work_test.go`

**Covering tests:** `go test ./internal/tui -run 'TestWork'`

**Interfaces:**
- Consumes: `work.Label`, `work.SetPriority`, `work.SetTitle`, `Card.Priority`, `Card.Name` (Task 1).
- Produces: `tui.WorkStore.Priority func(repo, slug, level string) error` and `tui.WorkStore.Title func(repo, slug, title string) error`.

- [ ] **Step 1: Write the failing tests** in `internal/tui/work_test.go`, in the style of the existing park tests (fake `WorkStore` recording calls, messages fed through `Update`).

```go
func TestWorkPriorityKeyCycles(t *testing.T)
// Board focus, selected card normal: "p" → Priority(repo, slug, "high").
// Selected card high → "low". Selected card low → "normal".
// The returned command's message triggers a rescan like a park does.
// With no card selected "p" does nothing.

func TestWorkTitlePrompt(t *testing.T)
// "t" on a card opens the prompt prefilled with the card's Name.
// Typing edits it; enter → Title(repo, slug, text) and the prompt closes on success;
// a store error leaves the prompt up with the text and shows the error;
// esc closes it without a call; enter on blank text does nothing.
// While the prompt is up, "q", "w" and "p" are text, not commands.

func TestWorkBoardRowShowsTitleAndPriority(t *testing.T)
// A card with Name "Toolbox image cleanup" draws that text, not its slug.
// A card with no Name draws work.ShortSlug as today.
// A high card's row has "↑" in the column between the live mark and the
// label, a low card "↓", a normal card a space; row width is unchanged.

func TestWorkHintsNamePriorityAndTitle(t *testing.T)
// Board-focus hints contain "p priority" and "t title"; the help list too.
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/tui -run 'TestWorkPriorityKeyCycles|TestWorkTitlePrompt|TestWorkBoardRowShows|TestWorkHintsName'`
Expected: FAIL to compile (`WorkStore.Priority` undefined).

- [ ] **Step 3: Implement in `internal/tui/work.go`.** Add the two `WorkStore` fields. `handleWorkKey`, board focus: `p` runs `workPriorityCmd(repo, slug, next)` with no confirm; `t` opens the title prompt. `workChangedMsg` handling stays the single place a rescan is requested. In `workBoardLines` the label is `work.Label(c)` and the separator space after the live mark becomes the priority marker. Add both hints to `workHints`. Confirm prompts (`launchQuestion`, `dropQuestion`) keep the short slug.

- [ ] **Step 4: The title prompt in `internal/tui/model.go`.** New fields `workTitling bool`, `workTitleRepo`, `workTitleSlug string`, reusing `workText`. Mirror every place `workAdding` is consulted (the reset near line 740, the modal guard near 880, the key dispatch near 1029, the footer near 2012) so the prompt owns the keyboard and the footer the same way; the footer reads `title <short slug>: <text>`. `handleWorkTitleKey` uses `handleWorkAddKey`'s edit vocabulary.

- [ ] **Step 5: Wire `cmd/coop/main.go`:** `Priority: work.SetPriority`, `Title: work.SetTitle`.

- [ ] **Step 6: Run the covering tests**

Run: `go test ./internal/tui -run 'TestWork'`
Expected: PASS

---

### Task 7: The skills

**Files:**
- Create: `internal/skills/plugin/skills/work/SKILL.md`
- Create: `internal/skills/work_test.go`
- Delete: `internal/skills/plugin/skills/commander/SKILL.md` (and its directory)
- Delete: `internal/skills/commander_test.go`
- Modify: `internal/skills/plugin/skills/brainstorm/SKILL.md`
- Modify: `internal/skills/plugin/skills/plan/SKILL.md`
- Modify: `internal/skills/plugin/skills/sdd/SKILL.md`
- Modify: `internal/skills/plugin/skills/tdd/SKILL.md`
- Modify: `internal/skills/plugin/skills/debug/SKILL.md`
- Modify: `internal/skills/plugin/.claude-plugin/plugin.json` (description, if it names the commander)
- Modify: `internal/skills/skills.go` (package comment)
- Modify: `internal/skills/codex.go` (`codexSkipped`)
- Modify: `internal/skills/codex_test.go`, `internal/skills/derived_test.go`, `internal/skills/personal_test.go`, `internal/skills/followups_test.go`, `internal/skills/skills_test.go` (only where they name the commander or the old handoff)

**Covering tests:** `go test ./internal/skills`

**Interfaces:**
- Consumes: the CLI surface from Task 4, exactly as its Produces block states it, and `next`'s line format from Task 3's `TestFormatNext`.
- Produces: the `work` skill (`/coop:work`, `$coop-work` on Codex).

- [ ] **Step 1: Write the failing tests** in `internal/skills/work_test.go`, reading the embedded files the way `personal_test.go` does.

```go
func TestWorkSkill(t *testing.T)
// work/SKILL.md: frontmatter name "work"; contains "coop work next",
// "coop work take", "/coop:brainstorm", "/coop:plan", "/coop:sdd",
// "coop work finished"; contains none of "coop work launch", "round.md",
// "/loop", "$(", "&&", ">>", "git add", "git commit".

func TestNoCommanderLeft(t *testing.T)
// The embedded tree has no skills/commander directory, and no file under
// plugin/ contains "commander", "coop work launch", "coop work approve",
// "coop work sessions", "coop work status" or "coop work watch".

func TestStepSkillsTakeTheirCard(t *testing.T)
// brainstorm, plan, sdd and tdd SKILL.md each contain "coop work take".

func TestPlanSkillAsksToRunNow(t *testing.T)
// plan/SKILL.md contains "/coop:sdd <slug>", "in this session" and
// "coop work finished"; does not contain "in a session of its own".

func TestSkillsFileTitledCards(t *testing.T)
// brainstorm, sdd and debug SKILL.md: every line containing `coop work add "`
// also contains `--title`.

func TestWorkSkillOnCodex(t *testing.T)
// WriteCodexSkills into t.TempDir() produces coop-work/SKILL.md, and it
// names "$coop-sdd", not "/coop:sdd".
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/skills -run 'TestWorkSkill|TestNoCommanderLeft|TestStepSkillsTake|TestPlanSkillAsks|TestSkillsFileTitled'`
Expected: FAIL

- [ ] **Step 3: Write `work/SKILL.md`.** Frontmatter:

```
---
name: work
description: Use when your partner runs /coop:work, or asks "what should I work on", "what's next", or to pick up the next card. Lists the work store's free cards, most important first, with a line on what each is, and on a yes takes one in this session and runs its next step. Takes an optional card slug. Never starts another session and never runs git.
---
```

Body, in the plain second-person voice of the other skills, following the spec's "The skill" section step for step: the argument rule; the Commands section describing `coop work next`'s five line kinds field by field and `coop work take`'s three refusals; the five steps; the list layout from the spec's sketch (title or short slug, stage with detail, level only when not normal, the step, the slug in brackets when a title leads, then one plain line on what the card is, written from the line's title field and from the card's `task.md` — found with `coop work path <slug>` — when that is not enough); at most five offers shown, with a line saying how many more there are; the left-out line and the review and parked counts under them; always ask before taking; on a `take` refusal go back to `next` once; on "not started by coop" say the card will not show as taken and carry on; then invoke the step skill with the slug and stop. A closing "Never" list: git, `coop work done`/`rm`/`park`/`priority`, starting or typing into another session. Phrase the Never list without the literal strings `TestWorkSkill` forbids.

- [ ] **Step 4: Edit the step skills.**
  - `brainstorm`: right after "create it" under The Card, and for an adopted slug, add: run `coop work take <slug>` as its own command; if it refuses because another session holds the card or its files, stop and tell your partner; if it says the session was not started by coop, say so in a line and carry on. Both `coop work add` examples gain `--title "<short title>"` (a few words a person would recognise the card by, at most 50 characters), and the `--slug "<topic>"` on the card-creating one is dropped since the slug now comes from the title.
  - `plan`, `sdd`: the same `take` paragraph at the point each resolves its slug.
  - `tdd`: the same, only when it has a card slug.
  - `sdd`, `debug`: the follow-up `coop work add` examples gain `--title "<short title>"`.
  - `plan` Execution Handoff: keep the review ask. Replace the last paragraph (the `coop work approve` one) with: once your partner says the plan captures what they want, ask whether to run it now in this session; on a yes invoke `/coop:sdd <slug>` and do not mark the session finished, since `/coop:sdd` does that when it ends; on a no run `coop work finished` as its own command, and say the card will come up in the next `/coop:work`.

- [ ] **Step 5: Remove the commander skill and its mentions.** Delete its directory and test file. Empty `codexSkipped` (keep the map and its comment's purpose: skills with no Codex equivalent, currently none). Update `skills.go`'s package comment and the plugin description to name `work` in place of `commander`. Fix the other test files' expectations (skill lists, `TestPluginDescriptionNamesTheWorkflow`, `TestFinishedMark` if it pins the plan handoff, the Codex skill list).

- [ ] **Step 6: Run the covering tests**

Run: `go test ./internal/skills`
Expected: PASS

---

### Task 8: Docs

**Files:**
- Modify: `docs/work.md`
- Modify: `docs/toolbox.md`
- Modify: `CLAUDE.md`

**Covering tests:** `go build ./... && go vet ./... && go test ./...`

**Interfaces:**
- Consumes: everything above, as built.

- [ ] **Step 1: `docs/work.md`.** Remove the commander procedure and the `launch`, `sessions`, `status`, `watch`, `round`, `approve` verbs. Add: priority (the three levels, `coop work priority`, that it prompts, the board's `p`, where it changes order); short titles (`--title`, `coop work title`, the board's `t`, old cards keep their slug); `/coop:work` (what it lists, what it leaves out and why, that it works the card in the session it is run in, that several cards means several sessions); `coop work next` and `take` with their output and refusals; that the step skills tag their own session; `/coop:plan`'s ask at approval. State the two accepted gaps: the board's `enter` racing a `take`, and a card reached by two spellings of one repo path.

- [ ] **Step 2: `CLAUDE.md`.** Replace "The commander" section with a short "Picking up work" section covering: `next`/`take` and what `fleet` now holds; the carrier rule and the finished-idle exception; the holds-files rule including taken-for-sdd-without-manifest and why; why `take` locks outside the repo; that there is no CLI launch, no `round.md`, no `run/approved`. Bring these passages in line: the package list (`internal/fleet`, `internal/skills` skill names), the pane-option paragraph (`@coop_step` set by `fleet.Start` and `take`; `@coop_finished` cleared by `take`), the work-store section (priority and title in the header and the old-binary ordering reason; stage text mentioning the commander), the grant split (new lists; `priority` prompts and why; `title` granted and why; drop the commander verbs and `approve`), the work note's capture line, the board section (`p`, `t`, `work.Label`), the toolbox section's detached `Prepare` paragraph, and the Codex section (`codexWorkVerbs`, the `take <slug>` match, `commander` no longer skipped, `round.md`'s `codex` word and `--agent` gone, `priority` in the sandbox refusal).

- [ ] **Step 3: `docs/toolbox.md`.** Remove or correct any mention of `coop tools prepare`, `coop work launch` or the commander.

- [ ] **Step 4: Run the whole suite**

Run: `go build ./... && go vet ./... && go test ./...`
Expected: PASS, and `grep -rn "commander" --include=*.go --include=*.md --include=*.json . | grep -v "^./.coop/\|^./docs/superpowers/"` prints nothing.

- [ ] **Step 5: By hand, reported to the human rather than automated:** in a coop-launched session on a repo with one planned card, run `/coop:work`, take the card, and confirm the board shows its `●` and the session lands in `/coop:sdd`.
