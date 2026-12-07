# Commander Status Verb and Slot-Driven Watch Implementation Plan

> **For agentic workers:** execute this plan with `/coop:sdd 2026-12-07-commander-status-verb`. No git write commands — the human does all git. Every task declares `**Files:**` and `**Covering tests:**`; touch nothing else. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Move the commander's per-card classification out of its skill prose into `internal/fleet`, print it with one `coop work status` call, and make `coop work watch` exit only when a slot frees or a card becomes launchable.

**Architecture:** `fleet` gains a `round.md` parser and a pure classification (`Classify`, `Build`) over a round, the store's cards and this repo's sessions. `coop work status` formats that; `coop work watch` builds it every tick and applies one wake rule (`Wake`). `@coop_step` moves into `hub`'s `paneFormat` so no per-pane tmux call is needed, and `fleet.Launch` stops refusing for an idle carrier marked finished.

**Tech Stack:** Go, the repo's existing `internal/hub`, `internal/work`, `internal/fleet`, `cmd/coop`; tests use `fakeTmux` and `t.TempDir()` only.

**Spec:** `.coop/work/2026-12-07-commander-status-verb/spec.md`

## Global Constraints

- No real tmux in unit tests. Fixture names and paths are generic (`alpha`, `beta`, `sprocket-v2`, `/home/user/...`); anything written goes under `t.TempDir()`.
- `status` and `watch` launch nothing, send no keystroke, write no done mark (status words come from `hub.StatusFor` via `StatusWord`, never `DoneTracker`) and store nothing between runs. `status` does not create `.coop/commander/`.
- No writer for `round.md`: Go only reads it.
- "This repo's session" is unchanged: a non-hub pane whose `work.RepoRoot(p.Path)` equals the repo string.
- A watch tick costs one `ListSessions`, one `work.List`, one read of `round.md`. No `PaneOption` call anywhere in `fleet`.
- Disposition keywords, exactly: `running`, `stopped`, `plan-review`, `review`, `done`, `finished`, `ready`, `blocked`, `parked`, `missing`. Only `running` and `stopped` hold a slot.
- Steps, exactly: `brainstorm`, `plan`, `sdd`. Default limit: 3.
- Match the style of the file being edited; comments say why, not what.
- The toolbox shims `go`/`gofmt`; call them by bare name.

## Review Focus

1. **`round.md` as a model actually writes it** — CRLF line endings, trailing spaces, `- <slug> sdd` or `1) <slug> sdd` bullets, a `# Round` heading: entries still parse; the heading is unreadable, not an error. (Task 2)
2. **A slug listed twice in the round** — one line, at its first position, counted once in flight. (Task 2)
3. **Two sessions on one card** (a finished idle plan session beside a busy sdd one, which Task 5 makes possible) — `running`, one slot. (Task 3)
4. **Limit lower than in flight** — free is 0, never negative, and the watch does not wake. (Tasks 3, 6)
5. **`round.md` deleted or emptied while a watch runs**, or an entry removed while it held a slot — no wake, no crash, polling continues. (Task 6)

---

### Task 1: `@coop_step` on `hub.Pane`

**Files:**
- Modify: `internal/hub/tmux.go`
- Test: `internal/hub/tmux_test.go`
- Modify: `internal/fleet/fleet.go`
- Modify: `internal/fleet/sessions.go`
- Modify: `internal/fleet/watch.go`
- Test: `internal/fleet/sessions_test.go`
- Test: `internal/fleet/watch_test.go`
- Test: `internal/fleet/launch_test.go`
- Test: `internal/fleet/fake_tmux_test.go`
- Test: `cmd/coop/workcli_test.go`

**Covering tests:** `go test ./internal/hub ./internal/fleet ./internal/tui ./cmd/coop`

**Interfaces:**
- Produces: `hub.StepMarker = "@coop_step"`; `hub.ValidStep(s string) bool` (true for `brainstorm`, `plan`, `sdd`); `hub.Pane.Step string` (empty unless `ValidStep`); `fleet.StepMarker = hub.StepMarker` (kept so existing callers compile); `fleet.Session.Step` filled from `Pane.Step`; `fleet.Session.Finished bool` filled from `Pane.Finished`; `fleet.Age(d time.Duration) string` (the `12m`/`3h` rendering `FormatSession` uses, extracted); `fleet.Tmux` no longer has `PaneOption`.

- [ ] **Step 1: Write the failing tests**

In `internal/hub/tmux_test.go`, beside the existing card/finished parse test, using that file's fixture helper:

```go
func TestParsePanesStep(t *testing.T) {
	// fields as the existing fixture builds them, with @coop_step last
	for in, want := range map[string]string{"plan": "plan", "sdd": "sdd", "brainstorm": "brainstorm", "": "", "deploy": "", "plan;x": ""} {
		panes := parsePanes(fixtureWithStep(in)) // one pane, step field = in
		if len(panes) != 1 || panes[0].Step != want {
			t.Errorf("step %q: got %+v, want Step %q", in, panes, want)
		}
	}
}
```

In `internal/fleet/sessions_test.go`, replace `TestSessionsStep` so the step and the finished mark come from the pane, not from options:

```go
func TestSessionsStepAndFinished(t *testing.T) {
	repo := newRepo(t) // the file's existing temp-repo helper
	tm := &fakeTmux{panes: []hub.Pane{
		{Session: "alpha", ID: "%1", Path: repo, Card: "c1", Step: "plan", Finished: true},
		{Session: "beta", ID: "%2", Path: repo},
	}}
	got, err := Sessions(tm, repo)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Step != "plan" || !got[0].Finished || got[1].Step != "" || got[1].Finished {
		t.Fatalf("got %+v", got)
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/hub ./internal/fleet`
Expected: FAIL to compile (`Pane.Step`, `Session.Finished` undefined).

- [ ] **Step 3: Implement**

- `internal/hub/tmux.go`: add `StepMarker` beside `CardMarker` with a comment that it is read through `paneFormat` and is not a boundary; add `ValidStep`; append `\x1f#{@coop_step}` to `paneFormat` as the last field, bump `paneFields`, set `p.Step` in `parsePanes` only when `ValidStep`.
- `internal/fleet/fleet.go`: `const StepMarker = hub.StepMarker`; drop `PaneOption` from `Tmux`.
- `internal/fleet/sessions.go`: `sessions(tm, repo)` loses `withStep` and the `PaneOption` call; fill `Step` and `Finished` from the pane; extract `Age`.
- `internal/fleet/watch.go`: call `sessions(tm, repo)`; fix the `Snap` comment that explains skipping steps.
- Delete `TestSnapReadsNoSteps`; drop `optReads`/`optErr`/`PaneOption` from fleet's `fakeTmux` if nothing else uses them; in `launch_test.go`'s `idleCarrier` set `p.Step = step` instead of the option; in `cmd/coop/workcli_test.go`'s `TestWorkCLISessions` put `Step: "plan"` on the pane instead of `opts`.
- Fix the `paneFields` fixture in `internal/hub/tmux_test.go` and any other test fake that fails to compile.

- [ ] **Step 4: Run the covering tests**

Run: `go test ./internal/hub ./internal/fleet ./internal/tui ./cmd/coop`
Expected: PASS

---

### Task 2: The round parser

**Files:**
- Create: `internal/fleet/round.go`
- Test: `internal/fleet/round_test.go`
- Modify: `internal/work/store.go`
- Test: `internal/work/store_test.go`

**Covering tests:** `go test ./internal/fleet -run 'Round' && go test ./internal/work -run 'Round'`

**Interfaces:**
- Produces:
  - `work.RoundFile(repo string) string` — `<repo>/.coop/commander/round.md`; pure, creates nothing. `RoundDir` builds its directory from the same place.
  - `type fleet.Entry struct{ Slug, Step string }`
  - `type fleet.Round struct{ Limit int; Entries []Entry; Unreadable []string }`
  - `fleet.ParseRound(text string) Round`
  - `fleet.ReadRound(repo string) (Round, bool)` — false when `round.md` is absent or cannot be read; never creates the directory.

- [ ] **Step 1: Write the failing tests**

```go
func TestParseRound(t *testing.T) {
	r := ParseRound("limit: 2\n1. alpha sdd\n2. beta plan\n3. gamma brainstorm\n")
	want := Round{Limit: 2, Entries: []Entry{{"alpha", "sdd"}, {"beta", "plan"}, {"gamma", "brainstorm"}}}
	if !reflect.DeepEqual(r, want) {
		t.Fatalf("got %+v", r)
	}
}

func TestParseRoundLenient(t *testing.T) {
	r := ParseRound("# Round\r\n\r\n- alpha sdd  \r\n2) beta plan\r\n* gamma brainstorm\r\ndelta sdd\r\n")
	if r.Limit != 3 {
		t.Errorf("limit %d, want default 3", r.Limit)
	}
	if got := []Entry{{"alpha", "sdd"}, {"beta", "plan"}, {"gamma", "brainstorm"}, {"delta", "sdd"}}; !reflect.DeepEqual(r.Entries, got) {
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
	if want := []Entry{{"alpha", "plan"}, {"beta", "sdd"}}; !reflect.DeepEqual(r.Entries, want) {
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
	writeRound(t, repo, "") // mkdir -p .coop/commander, write round.md; define here, later tasks reuse it
	if r, ok := ReadRound(repo); !ok || r.Limit != 3 || len(r.Entries) != 0 {
		t.Fatalf("got %+v %v", r, ok)
	}
}
```

In `internal/work/store_test.go`: `TestRoundFile` asserts `RoundFile(repo) == filepath.Join(repo, ".coop", "commander", "round.md")` and that calling it creates nothing.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/fleet -run 'Round'`
Expected: FAIL to compile (`ParseRound` undefined).

- [ ] **Step 3: Implement `round.go` and `work.RoundFile`**

Per line: trim space and `\r`; skip blank; a line matching `limit:` sets `Limit` when its value is a positive integer and is otherwise ignored (neither entry nor unreadable); strip one leading bullet (`-`, `*`) or number followed by `.` or `)`; what remains must be exactly two fields, a `work.ValidSlug` slug and a `hub.ValidStep` step, else the original trimmed line goes to `Unreadable`. A slug already seen is dropped silently.

- [ ] **Step 4: Run the covering tests**

Run: `go test ./internal/fleet -run 'Round' && go test ./internal/work -run 'Round'`
Expected: PASS

---

### Task 3: Classification and the status model

**Files:**
- Create: `internal/fleet/status.go`
- Test: `internal/fleet/status_test.go`

**Covering tests:** `go test ./internal/fleet -run 'Classify|Build|ReadStatus|FormatStatus'`

**Interfaces:**
- Consumes: `Entry`, `Round`, `ReadRound` (Task 2); `Session` with `Step`, `Finished`, `Status`; `Sessions`; `Age` (Task 1); `work.Card`, `work.List`.
- Produces:
  - `type Disposition string` with constants `Running`, `Stopped`, `PlanReview`, `Review`, `Done`, `Finished`, `Ready`, `Blocked`, `Parked`, `Missing` whose values are the keywords in Global Constraints; `func (d Disposition) HoldsSlot() bool`.
  - `type Line struct{ Pos int; Entry Entry; Disposition Disposition; Card work.Card; Session *Session }` — `Card` is the zero value for `Missing`; `Session` is the carrier the disposition was decided on, nil when none.
  - `type Status struct{ Limit, InFlight, Free int; Lines []Line; Unreadable []string; Other []Session; Offer []work.Card }`
  - `Classify(e Entry, card *work.Card, carriers []Session) (Disposition, *Session)` — `card` nil means no such card.
  - `Build(r Round, cards []work.Card, sessions []Session) Status`
  - `ReadStatus(tm Tmux, repo string) (Status, bool, error)` — false when there is no round; errors are tmux's or the store's.
  - `FormatStatus(s Status, now time.Time) []string`

- [ ] **Step 1: Write the failing tests**

`TestClassify`, one table, every row of the spec's rules. `sess(step, status, finished)` builds a one-element carrier slice named `sprocket-v2-alpha`; `card(stage)` builds `&work.Card{Slug: "alpha", Stage: stage}`.

```go
cases := []struct {
	name     string
	step     string      // the round entry's step
	card     *work.Card
	carriers []Session
	want     Disposition
}{
	{"no card", "sdd", nil, nil, Missing},
	{"done wins over a session", "sdd", card(work.StageDone), sess("sdd", "busy", false), Done},
	{"review wins over a session", "sdd", card(work.StageReview), sess("sdd", "idle", true), Review},
	{"parked", "plan", parked(card(work.StageSpecced)), nil, Parked},
	{"busy session", "sdd", card(work.StageImplementing), sess("sdd", "busy", false), Running},
	{"waiting session runs", "plan", card(work.StageSpecced), sess("plan", "waiting", false), Running},
	{"busy session ignores a stale finished mark", "plan", card(work.StagePlanned), sess("plan", "busy", true), Running},
	{"plan written, not approved", "plan", card(work.StagePlanned), sess("plan", "idle", false), PlanReview},
	{"brainstorm session wrote the plan", "brainstorm", card(work.StagePlanned), sess("brainstorm", "idle", false), PlanReview},
	{"plan approved", "plan", card(work.StagePlanned), sess("plan", "idle", true), Ready},
	{"plan approved in a brainstorm session", "brainstorm", card(work.StagePlanned), sess("brainstorm", "idle", true), Ready},
	{"brainstorm left for later", "brainstorm", card(work.StageInbox), sess("brainstorm", "idle", true), Finished},
	{"brainstorm left at specced", "brainstorm", card(work.StageSpecced), sess("brainstorm", "idle", true), Finished},
	{"brainstorm waiting on the human", "brainstorm", card(work.StageSpecced), sess("brainstorm", "idle", false), Stopped},
	{"plan session stopped at specced", "plan", card(work.StageSpecced), sess("plan", "idle", false), Stopped},
	{"sdd asked in chat", "sdd", card(work.StageImplementing), sess("sdd", "idle", false), Stopped},
	{"sdd idle before the run began", "sdd", card(work.StagePlanned), sess("sdd", "idle", false), Stopped},
	{"waiting card with a session is by its session", "plan", waiting(card(work.StageSpecced), "beta"), sess("plan", "busy", false), Running},
	{"waiting card", "sdd", waiting(card(work.StagePlanned), "beta"), nil, Blocked},
	{"plan session ended unapproved", "plan", card(work.StagePlanned), nil, PlanReview},
	{"brainstorm-launched plan, session ended", "brainstorm", card(work.StagePlanned), nil, PlanReview},
	{"planned, approved into the round", "sdd", card(work.StagePlanned), nil, Ready},
	{"inbox", "brainstorm", card(work.StageInbox), nil, Ready},
	{"specced", "plan", card(work.StageSpecced), nil, Ready},
	{"specced after its brainstorm ended", "brainstorm", card(work.StageSpecced), nil, Ready},
	{"interrupted run", "sdd", card(work.StageImplementing), nil, Ready},
}
```

Also:

```go
// A finished idle plan session beside a busy sdd one: the busy one decides.
func TestClassifyPrefersActiveCarrier(t *testing.T) {
	carriers := []Session{
		{Name: "old", Step: "plan", Status: "idle", Finished: true},
		{Name: "new", Step: "sdd", Status: "busy"},
	}
	d, s := Classify(Entry{"alpha", "plan"}, card(work.StagePlanned), carriers)
	if d != Running || s == nil || s.Name != "new" {
		t.Fatalf("got %s %+v", d, s)
	}
}

// Idle-unfinished beats idle-finished: someone is still waiting there.
func TestClassifyPrefersUnfinishedIdleCarrier(t *testing.T) // carriers: finished idle plan, unfinished idle plan at planned -> PlanReview on the unfinished one

func TestBuild(t *testing.T) {
	r := Round{Limit: 3, Unreadable: []string{"# Round"}, Entries: []Entry{
		{"alpha", "sdd"}, {"beta", "plan"}, {"gamma", "plan"}, {"gone", "sdd"}}}
	cards := []work.Card{
		{Slug: "alpha", Stage: work.StageImplementing, Detail: "4/9"},
		{Slug: "beta", Stage: work.StageSpecced},
		{Slug: "gamma", Stage: work.StageSpecced},
		{Slug: "delta", Stage: work.StagePlanned},                       // offer
		{Slug: "eps", Stage: work.StageSpecced, Waiting: true, After: "alpha"}, // not offered
		{Slug: "zeta", Stage: work.StagePlanned, Parked: true},          // not offered
		{Slug: "eta", Stage: work.StageInbox},                           // not offered: inbox
	}
	sessions := []Session{
		{Name: "s-alpha", Card: "alpha", Step: "sdd", Status: "busy"},
		{Name: "s-beta", Card: "beta", Step: "plan", Status: "idle"},
		{Name: "scratch", Status: "idle"},
		{Name: "s-delta", Card: "delta", Step: "plan", Status: "busy"}, // outside the round: listed, not counted
	}
	s := Build(r, cards, sessions)
	// Limit 3, InFlight 2 (alpha running, beta stopped), Free 1
	// Lines: 1 running alpha, 2 stopped beta, 3 ready gamma, 4 missing gone
	// Other: scratch, s-delta   Offer: delta   Unreadable carried through
}

func TestBuildFreeNeverNegative(t *testing.T) // limit 1, two running entries -> InFlight 2, Free 0

func TestReadStatusNoRound(t *testing.T)      // temp repo, no round.md -> ok false, nil error
func TestReadStatusOtherCheckout(t *testing.T) // a busy pane tagged alpha whose Path is a second temp repo does not make this repo's alpha running

func TestFormatStatus(t *testing.T) {
	// the TestBuild status, with s-alpha since now-12m and s-beta since now-3m
	want := []string{
		"round\tlimit 3\tin flight 2\tfree 1",
		"1\trunning\talpha\tsdd\timplementing 4/9\ts-alpha busy 12m",
		"2\tstopped\tbeta\tplan\tspecced\ts-beta idle 3m",
		"3\tready\tgamma\tplan\tspecced",
		"4\tmissing\tgone\tsdd\t-",
		"unreadable\t# Round",
		"session\tscratch\t-\tidle",
		"session\ts-delta\tdelta\tbusy",
		"offer\tdelta\tplanned",
	}
}

func TestFormatStatusBlocked(t *testing.T) // a blocked line ends "\tafter beta"
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/fleet -run 'Classify|Build|ReadStatus|FormatStatus'`
Expected: FAIL to compile.

- [ ] **Step 3: Implement `status.go`**

`Classify`, first match wins:

1. `card == nil` → `Missing`.
2. Stage done → `Done`; stage review → `Review`.
3. `card.Parked` → `Parked`.
4. With carriers, pick one: any with status `busy` or `waiting`, else any idle one not `Finished`, else the first. Then: active → `Running`; idle and `Finished` → `Ready` when the card is planned and the carrier's step is `plan` or `brainstorm`, else `Finished`; idle, card planned, carrier step `plan` or `brainstorm` → `PlanReview`; otherwise → `Stopped`.
5. No carriers: `card.Waiting` → `Blocked`; planned with entry step `plan` or `brainstorm` → `PlanReview`; otherwise → `Ready`.

`Build`: lines in round order with `Pos` from 1; a session is a card's carrier when `Session.Card` equals the slug; `InFlight` counts `HoldsSlot`; `Free = max(0, Limit-InFlight)`; `Other` is every session whose card is not a round entry, in input order; `Offer` is every card not in the round whose stage is specced or planned and that is neither waiting nor parked, in input order.

`ReadStatus`: `ReadRound`, then `work.List` and `Sessions`.

`FormatStatus`: tab-separated, as the test pins. The stage column is the stage, plus a space and `Card.Detail` when set, and `-` for `Missing`.

- [ ] **Step 4: Run the covering tests**

Run: `go test ./internal/fleet -run 'Classify|Build|ReadStatus|FormatStatus'`
Expected: PASS

---

### Task 4: `coop work status`

**Files:**
- Modify: `cmd/coop/workcli.go`
- Test: `cmd/coop/workcli_test.go`
- Modify: `internal/work/store.go`
- Test: `internal/work/store_test.go`

**Covering tests:** `go test ./cmd/coop -run 'TestWorkCLI' && go test ./internal/work -run 'Grants'`

**Interfaces:**
- Consumes: `fleet.ReadStatus(tm, repo) (Status, bool, error)`, `fleet.FormatStatus(s, now) []string` (Task 3); `work.RoundFile` (Task 2).
- Produces: the verb `coop work status`, no operands, no flags; `"coop work status"` in `work.Grants()` and `work.BareGrants()`.

- [ ] **Step 1: Write the failing tests**

```go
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

func TestWorkCLIStatusArity(t *testing.T) // `status x` exits 2, like TestWorkCLILaunchArity
```

In `internal/work/store_test.go`, add `"coop work status"` to the end of both `want` lists in `TestGrants` and `TestBareGrants`.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./cmd/coop -run 'TestWorkCLIStatus'`
Expected: FAIL (usage, exit 2).

- [ ] **Step 3: Implement**

`workcli.go`: `"status": {}` in `workFlags`, `status` in the usage line, arity zero wherever the other no-operand verbs are checked, and a `case "status"` that prints `no round` or each `FormatStatus` line. `store.go`: append `"coop work status"` to `Grants()` and `BareGrants()`, and say in `Grants`' comment that it is a read.

- [ ] **Step 4: Run the covering tests**

Run: `go test ./cmd/coop -run 'TestWorkCLI' && go test ./internal/work -run 'Grants'`
Expected: PASS

---

### Task 5: Launch past a finished idle session

**Files:**
- Modify: `internal/fleet/launch.go`
- Test: `internal/fleet/launch_test.go`

**Covering tests:** `go test ./internal/fleet -run 'Launch'`

**Interfaces:**
- Consumes: `hub.Pane.Finished`, `StatusWord(hub.StatusFor(p))`.
- Produces: `Launch` returns a `BusyError` for every carrier except one that is idle and marked finished.

- [ ] **Step 1: Write the failing tests**

```go
// An approved plan's session is idle and marked finished: the run starts
// beside it, in a session of its own.
func TestLaunchPastFinishedIdleCarrier(t *testing.T) {
	repo := newRepo(t)
	slug := plannedCard(t, repo)
	tm := idleCarrier(repo, slug, "plan")
	tm.panes[0].Finished = true
	name, err := Launch(tm, repo, slug, opts) // the file's existing options func
	if err != nil {
		t.Fatal(err)
	}
	if name == "carrier" || len(tm.created) != 1 || !strings.Contains(tm.created[0][2], "/coop:sdd "+slug) {
		t.Fatalf("name %q, created %v", name, tm.created)
	}
}

// The mark is only proof while the session is idle.
func TestLaunchRefusesFinishedBusyCarrier(t *testing.T) // same, pane built with claudePane(..., "busy") and Finished: true -> *BusyError, nothing created
```

`TestLaunchRefusesOpenCarrier` stays as it is and must still pass.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/fleet -run 'Launch'`
Expected: `TestLaunchPastFinishedIdleCarrier` FAILS with a `BusyError`.

- [ ] **Step 3: Implement**

In `Launch`'s pane loop, a carrier refuses unless `p.Finished` and its status word is `idle`. Rewrite the doc comments on `Launch` and `BusyError`: the finished mark is the proof a step ended that plain idle never was, it is set by the session's own skill after the human's yes, and typing into the session clears it.

- [ ] **Step 4: Run the covering tests**

Run: `go test ./internal/fleet -run 'Launch'`
Expected: PASS

---

### Task 6: The slot-driven watch

**Files:**
- Modify: `internal/fleet/watch.go`
- Test: `internal/fleet/watch_test.go`
- Modify: `cmd/coop/workcli.go`
- Test: `cmd/coop/workcli_test.go`

**Covering tests:** `go test ./internal/fleet -run 'Wake|Watch' && go test ./cmd/coop -run 'TestWorkCLIWatch'`

**Interfaces:**
- Consumes: `Status`, `Line`, `Disposition`, `ReadStatus` (Task 3).
- Produces:
  - `Wake(base, prev, cur Status, seenPlanReview map[string]bool) []string`
  - `Watch(read func() (Status, bool, error), sleep func(time.Duration), now func() time.Time, timeout time.Duration) ([]string, error)`
  - `Snapshot`, `Snap` and `Changes` are deleted, with their tests.

- [ ] **Step 1: Write the failing tests**

Replace `watch_test.go`'s `Changes`/`Snap` tests. `st(limit, lines...)` builds a `Status` through `Build`-equivalent arithmetic from `(slug, disposition, hasSession)` triples so `InFlight` and `Free` are consistent; `wake(prev, cur)` is `Wake(prev, prev, cur, nil)`.

```go
cases := []struct {
	name      string
	prev, cur Status
	seen      map[string]bool
	want      []string
}{
	{"running reaches review", st(1, l("alpha", Running)), st(1, l("alpha", Review)), nil, []string{"review alpha"}},
	{"running reaches done", st(1, l("alpha", Running)), st(1, l("alpha", Done)), nil, []string{"done alpha"}},
	{"plan finishes", st(1, l("alpha", Running)), st(1, ls("alpha", PlanReview)), nil, []string{"plan-review alpha"}},
	{"plan chat goes idle again", st(1, l("alpha", Running)), st(1, ls("alpha", PlanReview)), map[string]bool{"alpha": true}, nil},
	{"plan session ends after a chat", st(1, l("alpha", Running)), st(1, l("alpha", PlanReview)), map[string]bool{"alpha": true}, []string{"plan-review alpha"}},
	{"plan approved", st(1, l("alpha", Running)), st(1, ls("alpha", Ready)), nil, []string{"ready alpha"}},
	{"brainstorm left for later", st(1, l("alpha", Running)), st(1, ls("alpha", Finished)), nil, []string{"finished alpha"}},
	{"session dies on a launched card", st(1, l("alpha", Running), l("beta", Ready)), st(1, l("alpha", Ready), l("beta", Ready)), nil, []string{"ready alpha"}},
	{"stopped card is parked", st(1, l("alpha", Stopped)), st(1, l("alpha", Parked)), nil, []string{"parked alpha"}},
	{"goes idle on the human", st(1, l("alpha", Running)), st(1, l("alpha", Stopped)), nil, nil},
	{"resumes", st(1, l("alpha", Stopped)), st(1, l("alpha", Running)), nil, nil},
	{"human answers in a plan session", st(2, ls("alpha", PlanReview)), st(2, l("alpha", Running)), nil, nil},
	{"blocked becomes ready, slot free", st(1, l("alpha", Blocked)), st(1, l("alpha", Ready)), nil, []string{"ready alpha"}},
	{"blocked becomes ready, no slot", st(1, l("alpha", Blocked), l("beta", Running)), st(1, l("alpha", Ready), l("beta", Running)), nil, nil},
	{"ready stays ready", st(1, l("alpha", Ready)), st(1, l("alpha", Ready)), nil, nil},
	{"over the limit drops to it", st(1, l("alpha", Running), l("beta", Running)), st(1, l("alpha", Review), l("beta", Running)), nil, nil},
	{"limit lowered under in flight", st(2, l("alpha", Running), l("beta", Running)), st(1, l("alpha", Running), l("beta", Running)), nil, nil},
	{"entry added", st(2, l("alpha", Running)), st(2, l("alpha", Running), l("beta", Ready)), nil, nil},
	{"entry removed while running", st(1, l("alpha", Running)), st(1), nil, nil},
	{"two at once, round order", st(2, l("alpha", Running), l("beta", Running)), st(2, l("alpha", Review), l("beta", Done)), nil, []string{"review alpha", "done beta"}},
}

func TestWakeLimitRaised(t *testing.T) {
	base := st(1, l("alpha", Running), l("beta", Ready))
	cur := st(2, l("alpha", Running), l("beta", Ready))
	if got := Wake(base, base, cur, nil); !reflect.DeepEqual(got, []string{"limit 1 2"}) {
		t.Fatalf("got %v", got)
	}
}

// The limit is compared with the baseline, a card with the previous tick.
func TestWakeLimitAgainstBase(t *testing.T) {
	// A skipped tick must not lose the raise: prev already has the new limit.
	base := st(1, l("alpha", Running), l("beta", Ready))
	prev := st(2, l("alpha", Running), l("beta", Ready))
	if got := Wake(base, prev, prev, nil); !reflect.DeepEqual(got, []string{"limit 1 2"}) {
		t.Fatalf("got %v", got)
	}
}

// Raised, but every slot is still taken: nothing to launch into.
func TestWakeLimitRaisedNoFreeSlot(t *testing.T) // base st(1, alpha Running, beta Running, gamma Running), cur the same at limit 2 -> nil
```

`Watch`, driven by a scripted `read`:

```go
func TestWatchNoRoundExitsAtOnce(t *testing.T)  // first read ok=false -> ["no round"], sleep never called
func TestWatchReturnsFirstWake(t *testing.T)    // running, running, review -> ["review alpha"] after two sleeps
func TestWatchPlanChatStaysQuiet(t *testing.T)  // plan-review(session), running, plan-review(session), running, plan-review(session), then timeout -> ["timeout"]
func TestWatchPlanFinishWakesOnce(t *testing.T) // running, plan-review(session) -> ["plan-review alpha"]
func TestWatchRoundVanishesMidWatch(t *testing.T) // running, ok=false, ok=false, running, review -> ["review alpha"]: the missing ticks are skipped and compare nothing
func TestWatchTimeout(t *testing.T)             // kept, on the new signature
func TestWatchReadError(t *testing.T)           // an error on any tick is returned
```

In `cmd/coop/workcli_test.go`, rewrite `TestWorkCLIWatch`: a specced card with a busy pane tagged with it (`Step: "plan"`, `Claude: &hub.ClaudeState{Status: "busy"}` as the file's other tests build one), `round.md` `1. <slug> plan`; `fleetSleep` writes `plan.md` and flips the pane to idle; want `"plan-review " + slug + "\n"`. Add `TestWorkCLIWatchNoRound`: no `round.md` → stdout `no round\n`, exit 0, `fleetSleep` never called. `TestWorkCLIWatchRunning` and `TestWorkCLIWatchBadTimeout` stay.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/fleet -run 'Wake|Watch'`
Expected: FAIL to compile (`Wake` undefined).

- [ ] **Step 3: Implement**

`Wake` returns nil unless `cur.Free > 0`. Then, for each line of `cur` in round order whose slug has a line in `prev`:

- prev held a slot and cur does not → `"<disposition> <slug>"`, unless cur is `PlanReview` with a non-nil `Session` and `seenPlanReview[slug]`;
- otherwise cur is `Ready` and prev was not → `"ready <slug>"`.

Then `"limit <base> <cur>"` when `cur.Limit > base.Limit`.

`Watch`: first `read`; not ok → `["no round"]`. Keep `base`, `prev` and a `seen` set seeded with every slug that is `PlanReview` in the baseline. Each tick: sleep, read; an error returns; not ok skips the tick, leaving `prev` alone, but still checks the deadline; otherwise `Wake(base, prev, cur, seen)` and return it if non-empty, else add this tick's `PlanReview` slugs to `seen`, check the deadline (`["timeout"]`), and set `prev = cur`.

`workcli.go`'s `watch` case passes `func() (fleet.Status, bool, error) { return fleet.ReadStatus(tm, repo) }`.

- [ ] **Step 4: Run the covering tests**

Run: `go test ./internal/fleet -run 'Wake|Watch' && go test ./cmd/coop -run 'TestWorkCLIWatch'`
Expected: PASS

- [ ] **Step 5: Run the packages whole**

Run: `go build ./... && go test ./internal/fleet ./cmd/coop`
Expected: PASS, with no reference left to `Snapshot`, `Snap` or `Changes`.

---

### Task 7: The skill and the docs

**Files:**
- Modify: `internal/skills/plugin/skills/commander/SKILL.md`
- Test: `internal/skills/commander_test.go`
- Modify: `docs/work.md`
- Modify: `CLAUDE.md`

**Covering tests:** `go test ./internal/skills ./docs/...`

**Interfaces:**
- Consumes: the verbs, output lines and disposition keywords of Tasks 3–6, exactly as their tests pin them.

- [ ] **Step 1: Update the skill test first**

In `TestCommanderSkill`, the required strings become: `name: commander`, `coop work launch`, `coop work status`, `coop work sessions`, `coop work watch`, `coop work claims`, `coop work ls`, `coop work round`, `round.md`, `/loop 30m`, `your turn`, `in the background`, `review plan`, `running`, `plan-review`, `stopped`, `no round`. Add to the forbidden list: `stage <slug>`, `idle <session>`, `ended <session>`, `tells it to go`, `tell it to go`. `TestCommanderRefillsFreeSlots` is unchanged and must still pass.

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/skills -run Commander`
Expected: FAIL on the missing `coop work status`.

- [ ] **Step 3: Rewrite `SKILL.md`**

Follow the spec's "The skill" section. Concretely:

- Frontmatter description: "wakes on stage changes and stopped sessions" → "wakes when a slot frees or a card becomes launchable".
- **Commands**: add `coop work status` with the line shapes (`round`, numbered entries, `unreadable`, `session`, `offer`) and a legend of the ten dispositions, one line each, saying which hold a slot. The `launch` entry says it refuses while a session is open on the card unless that session is idle and marked finished. The `watch` entry lists `<disposition> <slug>`, `limit <old> <new>`, `timeout`, `running`, `no round`.
- **Waking**: any line but `running` means run a Wake; drop the paragraph about busy⇄waiting and say instead that a worker stopping on your partner, resuming, or talking in its plan session does not wake you.
- **Wake** becomes five steps: arm the watch; run `coop work status` (`no round` → say so and stop); launch the `ready` entries in round order, one at a time, until `free` is used up, with the `plan.md`/`claims` overlap check before an sdd launch and the refused-launch rule both unchanged; work out a Refill from the `offer` lines when slots remain and nothing is `ready`; report.
- Step 4's per-step prose is deleted. In its place, what each disposition means for the report: `stopped` → "your turn" with the session name; `plan-review` with a session → "your turn: review plan in `<session>`", and say that approving it there is what starts the run, in a fresh session; `plan-review` with no session → "plan ready, its session has ended — say so and I'll change its step to sdd"; `review` → "your turn: review, then `/coop:ledger close`"; `finished` → "session finished without taking the card further: close `<session>`, or drop the card"; `missing` and unreadable lines are reported as they are. Keep two sentences of prose: a brainstorm session may be implementing a small change through `/coop:tdd` with no claim, so its files are unknown; and a session not in the round is your partner's, listed and not counted.
- **Start** step 1 uses `coop work status` for an existing round; step 2 is unchanged.
- **The round**: "which step a card is on now is worked out each wake" → it comes from `coop work status`.
- **Refill**: candidates are the `offer` lines; its rules are unchanged, and every string `TestCommanderRefillsFreeSlots` requires stays verbatim.
- **Never**: unchanged.

- [ ] **Step 4: Update `docs/work.md`**

- Verb table: add a `coop work status` row (what it prints, `no round`, writes nothing); rewrite the `coop work watch` row to the new rule and output lines; in the `coop work launch` row, add the finished-idle exception after "whatever its status or step".
- "The commander" section: wakes read `coop work status`; "Plans are reviewed where they were written" becomes approve it there, and the commander starts the run in a session of its own; add the two notes from the spec's "The finished mark" (closing an approved plan's session before the run starts loses the approval and the report asks for the step change; typing into a finished session as the commander launches gives the card two sessions).
- The grants paragraph that lists the bare verbs gains `status`.
- The `@coop_step` sentence near the end says it is read with the session list.

- [ ] **Step 5: Update `CLAUDE.md`**

In "The commander": the launch-refusal paragraph gains the exception and why the mark is proof where idle was not; the `sessions`/`watch` paragraph is rewritten — `Snap`/`Changes`/`TestChangesIgnoresBusyWaitingFlip` are gone, replaced by `fleet.ReadStatus`, `Classify` and `Wake`, the wake rule in one paragraph, and what stays true (one watch per repo, the timeout, arm-first ordering, no `DoneTracker`); the last sentence's "re-derived each wake from stages and `sessions`' step column" names `coop work status`. In the user-options paragraph, `@coop_step` is "read back through `paneFormat`" rather than "through `PaneOption`". In the grant-split paragraph, add `status` to the bare verbs and to the commander's reads.

- [ ] **Step 6: Run the covering tests**

Run: `go test ./internal/skills ./docs/...`
Expected: PASS
