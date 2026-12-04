# /coop:commander Implementation Plan

> **For agentic workers:** execute this plan with `/coop:sdd 2026-12-04-coop-commander-skill`. No git write commands — the human does all git. Every task declares `**Files:**` and `**Covering tests:**`; touch nothing else. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let a `/coop:commander` session keep several coop sessions fed with work-store cards. It starts each card's next step itself and wakes on events, through four new `coop work` verbs (`launch`, `sessions`, `watch`, `round`).

**Architecture:** A new package `internal/fleet` holds everything that needs both tmux and the work store: the stage → skill mapping and the start-and-tag code (moved out of the TUI and shared with the board's `enter`), the CLI launch policy, the session listing and the watch's snapshot diff. `cmd/coop` wires these up as `coop work` verbs, with a launcher whose every path comes from the password database. The skill is markdown in the embedded plugin.

**Tech Stack:** Go (stdlib only), tmux via `hub.Tmux`, Claude Code plugin markdown.

**Spec:** `/home/don/Documents/coop/git/coop/.coop/work/2026-12-04-coop-commander-skill/spec.md`

## Global Constraints

- No git write commands and no worktrees, anywhere: in code, in skill text, in docs.
- Fixtures use invented paths and names only (`/home/user/sprocket-v2`, `alpha`, `beta`). Anything a test writes goes under `t.TempDir()`.
- Unit tests never touch a real tmux or docker. `internal/fleet` tests use a fake of its own narrow `Tmux` interface.
- Nothing a session controls may choose what `coop work launch` runs: no `COOP_CLAUDE_CMD`, `COOP_HOOKS`, `COOP_PLUGIN`, `COOP_CONFIG`, `COOP_SOCKET`, `HOME` or `XDG_STATE_HOME`, and no tmux option. The claude command is `claude`.
- The socket comes from `$TMUX` via `hookSocket`, the way `coop hook` finds it.
- `coop work done`, `rm` and `park` stay ungranted.
- Every `coop work` call in skill text is a plain command: never inside `$(…)`, never chained with `&&`.
- Match each file's existing style; comments explain why, never restate the code.

## Review Focus

1. **A finished step's idle session still carries the card.** `launch` must start the next step and move the tag, not refuse. Covered by `TestLaunchMovesTagFromIdleCarrier` (Task 2).
2. **The same slug in two repos.** A carrier is a carrier only if its pane's repo root is this repo. Covered by `TestLaunchIgnoresCarrierInOtherRepo` (Task 2).
3. **Busy⇄waiting flapping must not wake the commander.** Covered by `TestChangesIgnoresBusyWaitingFlip` (Task 3).
4. **A tagged session ending must wake it.** Covered by `TestChangesReportsEndedSession` (Task 3).
5. **A repo's committed `env` block pointing state at its own plugin.** The CLI launcher's paths must come from the given home, whatever `XDG_STATE_HOME` says. Covered by `TestCLILauncherIgnoresXDG` (Task 5).

---

### Task 1: `internal/fleet` — shared prompt, name and start; TUI uses them

**Files:**
- Create: `internal/fleet/fleet.go`
- Test: `internal/fleet/fleet_test.go`
- Create: `internal/fleet/fake_tmux_test.go`
- Modify: `internal/tui/work.go` (`cardPrompt`, `launchCard`)
- Modify: `internal/tui/model.go` (`newSessionCmd`)
- Test: `internal/tui/work_test.go`

**Covering tests:** `go test ./internal/fleet ./internal/tui`

**Interfaces:**
- Produces:
  - `type fleet.Tmux interface { ListSessions() ([]hub.Pane, error); NewSession(name, dir, cmd string, width, height int) error; ActivePane(session string) (string, error); SetPaneOption(pane, name, value string) error; UnsetPaneOption(pane, name string) error }`. `hub.Tmux` satisfies it.
  - `func fleet.Prompt(stage work.Stage, slug string) string`: `/coop:brainstorm <slug>` for inbox, `/coop:plan <slug>` for specced, `/coop:sdd <slug>` for planned and implementing, `""` otherwise.
  - `func fleet.SessionName(existing []string, repo, slug string) string` = `hub.UniqueSessionName(existing, filepath.Base(repo)+"-"+work.ShortSlug(slug))`.
  - `func fleet.Start(tm fleet.Tmux, name, dir, cmd, card string, width, height int) error`: runs `NewSession`. When `card != ""` it also sets `hub.CardMarker` on `ActivePane(name)`, best-effort. Returns only `NewSession`'s error.
  - `fakeTmux` (test-only, in `fake_tmux_test.go`): records `NewSession` calls and pane options, serves `ListSessions` from a `[]hub.Pane` field, and creates a pane `%N` for each new session. Tasks 2 and 3 reuse it.

- [ ] **Step 1: Write the failing tests** in `internal/fleet/fleet_test.go`
  - `TestPrompt`: table over all six stages. inbox → `"/coop:brainstorm alpha"`, specced → `"/coop:plan alpha"`, planned and implementing → `"/coop:sdd alpha"`, review and done → `""`.
  - `TestSessionName`: `SessionName(nil, "/home/user/sprocket-v2", "2026-01-02-fix-tabs") == "sprocket-v2-fix-tabs"`. With `existing` holding that name, the result is `"sprocket-v2-fix-tabs-2"` (whatever `UniqueSessionName` yields; assert equality with it).
  - `TestStartTagsCard`: after `Start(fake, "sprocket-v2-fix", "/home/user/sprocket-v2", "claude", "2026-01-02-fix", 0, 0)`, the fake has a session `sprocket-v2-fix` whose active pane carries `@coop_card` = `2026-01-02-fix`.
  - `TestStartNoCardNoTag`: `card == ""` sets no option.
  - `TestStartTagFailureIsNotAnError`: when the fake's `SetPaneOption` errors, `Start` returns nil.
- [ ] **Step 2: Run them and confirm they fail.** `go test ./internal/fleet` should fail to compile with undefined `Prompt`, `SessionName` and `Start`.
- [ ] **Step 3: Implement `fleet.go`** with the interface and three functions above. Write the fake in `fake_tmux_test.go`.
- [ ] **Step 4: Switch the TUI over.**
  - Delete `cardPrompt` from `internal/tui/work.go`. `launchCard` calls `fleet.Prompt` and `fleet.SessionName(m.sessionNames(), repo, c.Slug)`.
  - `newSessionCmd`'s closure calls `fleet.Start(tm, name, dir, wrap(dir, cmd), card, w, h)` in place of its inline `NewSession` and tag.
  - In `work_test.go`, the `cardPrompt(work.StageReview, …)` assertion becomes `fleet.Prompt`.
- [ ] **Step 5: Run the tests and confirm they pass.** `go test ./internal/fleet ./internal/tui` should PASS.

### Task 2: `fleet.Sessions` and `fleet.Launch`

**Files:**
- Create: `internal/fleet/sessions.go`
- Create: `internal/fleet/launch.go`
- Test: `internal/fleet/sessions_test.go`
- Test: `internal/fleet/launch_test.go`

**Covering tests:** `go test ./internal/fleet`

**Interfaces:**
- Consumes: `fleet.Tmux`, `fleet.Prompt`, `fleet.SessionName`, `fleet.Start` and `fakeTmux` (Task 1).
- Produces:
  - `type fleet.Session struct { Name, Pane, Path, Card, Status string; Since time.Time }`. `Status` is `"busy"`, `"waiting"` or `"idle"`.
  - `func fleet.StatusWord(s hub.Status) string`: `StatusWorking` → `"busy"`, `StatusNeedsInput` → `"waiting"`, everything else → `"idle"`.
  - `func fleet.Sessions(tm fleet.Tmux) ([]fleet.Session, error)`: every non-`Hub` pane from `ListSessions`, in tmux order. Status comes from `hub.StatusFor`, never from `DoneTracker` (a CLI must not write done marks). `Since` is `p.Since()`.
  - `func fleet.FormatSession(s fleet.Session, now time.Time) string`: `name<TAB>card-or-"-"<TAB>status<TAB>age`. Age is whole minutes below an hour (`"0m"`, `"12m"`) and whole hours from there (`"3h"`).
  - `type fleet.LaunchOptions struct { ClaudeCmd string; Wrap func(dir, cmd string) string }`. A nil `Wrap` means identity.
  - `type fleet.BusyError struct { Session string }`, whose `Error()` is `"card is running in session <Session>"`.
  - `func fleet.Launch(tm fleet.Tmux, repo, slug string, opt fleet.LaunchOptions) (string, error)`: returns the new session's name.

- [ ] **Step 1: Write the failing tests**
  - `sessions_test.go`:
    - `TestSessionsSkipsHub`: a `Hub: true` pane is absent from the result.
    - `TestSessionsStatus`: panes whose `Claude` state is busy, waiting and idle map to `"busy"`, `"waiting"` and `"idle"`.
    - `TestFormatSession`: `{Name:"sprocket-v2-fix", Card:"2026-01-02-fix", Status:"busy"}` started 12m before `now` gives `"sprocket-v2-fix\t2026-01-02-fix\tbusy\t12m"`. With an empty card the second field is `-`. At 3h05m the age is `3h`.
  - `launch_test.go`:
    - Each test makes a repo under `t.TempDir()` with a `.git` directory and creates cards with `work.Add`, moving stages by writing `spec.md`/`plan.md`/`run/review.md`.
    - `TestLaunchPlannedStartsSDD`: the fake receives `NewSession(name, repo, "claude '/coop:sdd <slug>'", 0, 0)` and the new pane is tagged with the slug.
    - `TestLaunchWraps`: `Wrap` is applied around the prompt command.
    - `TestLaunchRefusesBusyCarrier`: a pane at `repo` with `Card: slug` and busy status gives a `*BusyError` naming that pane's session, and no `NewSession` call. The same holds for waiting.
    - `TestLaunchMovesTagFromIdleCarrier`: an idle carrier pane `%1` means the launch succeeds, the new pane carries the slug, and `%1`'s `@coop_card` is unset.
    - `TestLaunchIgnoresCarrierInOtherRepo`: a busy pane with the same slug but `Path` in a different temp repo does not block.
    - `TestLaunchRefuses`: table of waiting (`--after` an open card), parked (`work.Park`), review, done (`work.Done`) and an unknown slug. Each returns an error and makes no `NewSession` call.
- [ ] **Step 2: Run them and confirm they fail.** `go test ./internal/fleet` should fail with undefined `Sessions`, `Launch` and the rest.
- [ ] **Step 3: Implement `sessions.go`** as specified above.
- [ ] **Step 4: Implement `launch.go`.** `Launch` does, in order:
  1. Get the card with `work.Get`, returning its error.
  2. Refuse `Waiting`, `Parked`, review, done, and an empty `Prompt`, each with an error naming the reason.
  3. Read `ListSessions`. A carrier is a non-hub pane where `p.Card == slug` and `work.RepoRoot(p.Path)` equals `repo`. Any busy or waiting carrier returns `&BusyError{p.Session}`.
  4. Pick the name with `SessionName` over the distinct session names of every pane.
  5. Call `Start(tm, name, repo, wrap(repo, hub.PromptCommand(opt.ClaudeCmd, prompt)), slug, 0, 0)`.
  6. Unset `hub.CardMarker` on each idle carrier, best-effort.
- [ ] **Step 5: Run the tests and confirm they pass.** `go test ./internal/fleet` should PASS.

### Task 3: the watch — `Snap`, `Changes`, `Watch`

**Files:**
- Create: `internal/fleet/watch.go`
- Test: `internal/fleet/watch_test.go`

**Covering tests:** `go test ./internal/fleet -run 'Snap|Changes|Watch'`

**Interfaces:**
- Consumes: `fleet.Sessions`, `fleet.Session` (Task 2), `work.List`, `work.RepoRoot`.
- Produces:
  - `type fleet.Snapshot struct { Stages map[string]work.Stage; Tagged map[string]fleet.Session }`. `Tagged` is keyed by pane id and holds only panes whose `Card` names a card in `Stages` and whose `Path`'s repo root is the repo.
  - `func fleet.Snap(tm fleet.Tmux, repo string) (fleet.Snapshot, error)`
  - `func fleet.Changes(old, cur fleet.Snapshot) []string`: sorted lines, one each for:
    - `stage <slug> <old> <new>`: a slug in both with a different stage;
    - `idle <session> <slug>`: a pane in both whose status went from not idle to idle;
    - `ended <session> <slug>`: a pane in `old` and absent from `cur`.
    Nothing else counts. New cards, new sessions and busy⇄waiting changes all produce no line.
  - `func fleet.Watch(snap func() (fleet.Snapshot, error), sleep func(time.Duration), now func() time.Time, timeout time.Duration) ([]string, error)`: takes a first snapshot, then polls once a second (`sleep(time.Second)`) until `Changes` is non-empty and returns it. Once `now()` reaches start plus `timeout`, it returns `[]string{"timeout"}`. A `snap` error is returned as is.

- [ ] **Step 1: Write the failing tests**
  - `TestChangesStage`: alpha planned → implementing gives `["stage alpha planned implementing"]`.
  - `TestChangesIgnoresBusyWaitingFlip`: the same pane goes busy → waiting and back. Both diffs are empty.
  - `TestChangesReportsIdle`: busy → idle gives `["idle sprocket-v2-alpha alpha"]`.
  - `TestChangesReportsEndedSession`: a pane present then absent gives `["ended sprocket-v2-alpha alpha"]`.
  - `TestChangesIgnoresNewCardsAndSessions`: additions alone give nothing.
  - `TestSnapFiltersRepo`: using a temp repo with one card plus `fakeTmux` panes, a tagged pane in another repo and an untagged pane are both absent from `Tagged`.
  - `TestWatchReturnsFirstChange`: a scripted `snap` returns the same snapshot twice, then a changed one. The result is that change, after exactly 2 `sleep` calls.
  - `TestWatchTimeout`: `snap` never changes and a fake clock advances 1s per `sleep`. With a 5s timeout the result is `["timeout"]`.
- [ ] **Step 2: Run them and confirm they fail** (undefined identifiers).
- [ ] **Step 3: Implement `watch.go`** as specified.
- [ ] **Step 4: Run the tests and confirm they pass.** `go test ./internal/fleet -run 'Snap|Changes|Watch'` should PASS.

### Task 4: work store — `RoundDir`, grants

**Files:**
- Modify: `internal/work/store.go` (`dockerignoreLines`, `Grants`, `BareGrants`, new `RoundDir`)
- Test: `internal/work/store_test.go`
- Test: `cmd/coop/workgrants_test.go`

**Covering tests:** `go test ./internal/work ./cmd/coop -run 'Grants|RoundDir|Dockerignore|SessionGrants'`

**Interfaces:**
- Produces:
  - `func work.RoundDir(repo string) (string, error)`: `<repo>/.coop/commander`, created and self-ignoring after `ensureStore`, exactly as `LedgerDir`.
  - `work.Grants()` gains, appended in this order: `"coop work launch"`, `"coop work sessions"`, `"coop work watch"`, `"coop work round"`.
  - `work.BareGrants()` gains, appended: `"coop work sessions"`, `"coop work watch"`, `"coop work round"`.
  - `dockerignoreLines` becomes `{"work/", "ledger/", "commander/"}`.

- [ ] **Step 1: Update the failing tests.**
  - `TestGrants`: the `want` list gains the four verbs; the done/rm/park check stays.
  - `TestBareGrants`: `want` gains the three verbs.
  - `TestRoundDir`: it returns `<repo>/.coop/commander`, which exists, holds a `.gitignore` of `*`, and `.coop/.dockerignore` contains `commander/`.
  - Update whatever `store_test.go` asserts about `.dockerignore`'s exact lines. Update `workgrants_test.go` if it pins the counts.
- [ ] **Step 2: Run them and confirm they fail.**
- [ ] **Step 3: Implement** the changes above.
- [ ] **Step 4: Run them and confirm they pass.**

### Task 5: the CLI launcher — password-database paths, detached toolbox prepare

**Files:**
- Create: `cmd/coop/workfleet.go`
- Test: `cmd/coop/workfleet_test.go`
- Modify: `cmd/coop/toolscli.go` (`newToolboxCmd` gains a detach mode; new `prepare` verb; extract `prepareRepo`)
- Test: `cmd/coop/toolscli_test.go`
- Modify: `cmd/coop/main.go` (call site of `newToolboxCmd`)

Existing `TestNewToolboxCmd*` tests call the old one-argument signature and must pass `false`.

**Covering tests:** `go test ./cmd/coop -run 'CLILauncher|CLIConfigPath|ToolsPrepare|NewToolboxCmd'`

**Interfaces:**
- Consumes: `launcher` (`cmd/coop/launch.go`), `skills.WritePlugin`, `hub.WriteSessionSettings`, `sessionSettingsPath`, `startJudge`, `hub.JudgeEnv`, `work.Grants`, `work.BareGrants`.
- Produces:
  - `func cliLauncher(home, exe string, toolboxCmd func(dir, cmd string) string) launcher`. Plugin dir is `home/.local/state/coop/plugin`, written with `skills.WritePlugin`, `""` on failure. Global settings are `home/.local/state/coop/hooks-settings.json`, written like `main` writes them, `""` on failure. `hooks` is true when `exe != ""`. `settingsFor` is `sessionSettingsPath(repo, exe, pluginDir)`. Nothing reads the environment.
  - `func cliConfigPath(home string) string` = `home/.config/coop/config.json`.
  - `func newToolboxCmd(cfgPath string, detach bool) (func(dir, cmd string) string, error)`. With `detach == false`, behaviour is unchanged: a goroutine runs `prepareRepo`. With `detach == true`, it instead calls `prepareSpawn([]string{exe, "tools", "prepare", dir}, hub.JudgeEnv(os.Environ()))` and ignores the error (best-effort; the shim directory stays empty, as with a failed goroutine).
  - `var prepareSpawn = startJudge` (indirected for tests).
  - `func prepareRepo(e toolbox.Engine, dir, exe string)`: the goroutine's current body, extracted.
  - `coop tools prepare <repo>`: resolves the repo through `toolsRepo`, runs `prepareRepo`, prints nothing, exits 0.

- [ ] **Step 1: Write the failing tests**
  - `TestCLILauncherPaths`: with `home := t.TempDir()`, `cliLauncher(home, "/usr/local/bin/coop", nil)` has `pluginDir == home+"/.local/state/coop/plugin"`, which now exists, and `globalSettings == home+"/.local/state/coop/hooks-settings.json"`, which exists.
  - `TestCLILauncherIgnoresXDG`: with `t.Setenv("XDG_STATE_HOME", t.TempDir())` and `t.Setenv("HOME", t.TempDir())`, the paths are still under the given `home`, and nothing was written under either env dir.
  - `TestCLILauncherNoExe`: with `exe == ""`, `hooks` is false, and `command(dir, "claude")` carries no `--settings`.
  - `TestCLIConfigPath`: `cliConfigPath("/home/user") == "/home/user/.config/coop/config.json"`.
  - `TestNewToolboxCmdDetach`: with a config enabling the toolbox, an engine the test can make `Binary()` resolve (follow how existing `newToolboxCmd` tests do it; if none exist, stub `prepareSpawn` and test only the spawn), and `prepareSpawn` stubbed to record argv, calling the returned func records `[exe, "tools", "prepare", dir]`.
  - `TestToolsPrepareResolvesRepo`: `runToolsCLI([]string{"tools", "prepare"}, …)` with no repo argument exits 2 or prints usage, matching how the other repo verbs handle arity.
- [ ] **Step 2: Run them and confirm they fail.**
- [ ] **Step 3: Implement.** In `main.go`, change the call to `newToolboxCmd(*configPath, false)`. The hub's behaviour does not change.
- [ ] **Step 4: Run them and confirm they pass.** Also run `go test ./cmd/coop` to confirm nothing else broke.

### Task 6: the `coop work` verbs — `launch`, `sessions`, `watch`, `round`

**Files:**
- Modify: `cmd/coop/workcli.go` (`workFlags`, arity switch, verb switch, `workUsage`)
- Modify: `cmd/coop/workfleet.go` (real dependency wiring)
- Test: `cmd/coop/workcli_test.go`

**Covering tests:** `go test ./cmd/coop -run 'WorkCLI'`

**Interfaces:**
- Consumes: `fleet.Launch`, `fleet.Sessions`, `fleet.FormatSession`, `fleet.Snap`, `fleet.Watch`, `fleet.BusyError` (Tasks 2–3), `work.RoundDir` (Task 4), and `cliLauncher`, `cliConfigPath`, `newToolboxCmd(…, true)` (Task 5).
- Produces, in `workfleet.go`, the package vars tests override:
  - `var fleetTmux = func() fleet.Tmux { return &hub.ExecTmux{Socket: hookSocket(os.Getenv("TMUX"))} }`
  - `var fleetLaunchOptions = realFleetLaunchOptions`, a `func() fleet.LaunchOptions` that resolves home from the password database (`user.Current().HomeDir`, falling back to `os.UserHomeDir`, as `passwdHome` does) and exe from `os.Executable()` (`""` on error). It builds the toolbox wrap with `newToolboxCmd(cliConfigPath(home), true)` (nil on error or off) and returns `{ClaudeCmd: "claude", Wrap: cliLauncher(home, exe, tb).command}`. It is only called by `launch`, so `sessions` and `watch` write nothing.
  - `var fleetSleep = time.Sleep`
- Verb behaviour:
  - `launch <slug>`, no flags: prints the session name. A `*fleet.BusyError` prints `coop work: <slug> is running in <session>` on stderr and exits 1. Any other error goes through the usual `fail`.
  - `sessions`, no flags: one `FormatSession` line per session, using `now()`.
  - `watch [--timeout D]`: `D` is parsed with `time.ParseDuration` and defaults to `30m`; a bad value prints usage and exits 2. It prints each line `Watch` returns and exits 0. A snap error goes through `fail`.
  - `round`, no flags: prints `work.RoundDir(repo)`.
  - `workUsage`'s verb list gains `launch|sessions|watch|round`.

- [ ] **Step 1: Write the failing tests** in `workcli_test.go`. Each test overrides `fleetTmux` and `fleetLaunchOptions` with a fake backed by a temp repo and restores them with `t.Cleanup`. `cmd/coop` cannot see `internal/fleet`'s test fake, so add a minimal `fleetFake` in the test file implementing `fleet.Tmux`.
  - `TestWorkCLILaunch`: a planned card. The exit is 0, stdout is the new session name plus newline, and the fake got one `NewSession`.
  - `TestWorkCLILaunchBusy`: a busy carrier gives exit 1 and stderr containing `is running in`.
  - `TestWorkCLILaunchArity`: no slug gives exit 2.
  - `TestWorkCLISessions`: two panes give two tab-separated lines; the hub pane is absent.
  - `TestWorkCLIWatch`: `fleetSleep` is stubbed to move a card's stage on the first call (by writing `plan.md`). Stdout is `stage <slug> specced planned\n`, exit 0.
  - `TestWorkCLIWatchBadTimeout`: `--timeout nope` gives exit 2.
  - `TestWorkCLIRound`: stdout is `<repo>/.coop/commander\n`.
- [ ] **Step 2: Run them and confirm they fail.**
- [ ] **Step 3: Implement** the verbs and wiring.
- [ ] **Step 4: Run them and confirm they pass.** Then run `go test ./...` and `go vet ./...`.

### Task 7: the `/coop:commander` skill and the docs

**Files:**
- Create: `internal/skills/plugin/skills/commander/SKILL.md`
- Modify: `internal/skills/plugin/.claude-plugin/plugin.json` (description lists `commander`)
- Test: `internal/skills/commander_test.go`
- Modify: `docs/work.md`
- Modify: `CLAUDE.md`

**Covering tests:** `go test ./internal/skills -run Commander`

**Interfaces:**
- Consumes: the verbs and outputs from Task 6 (`launch`, `sessions`' four tab-separated fields, `watch`'s `stage`/`idle`/`ended`/`timeout` lines, and `round`), plus `ls` and `claims`.

- [ ] **Step 1: Write the failing test.** `TestCommanderSkill` (style of `TestMovedSkills`) materializes the plugin, reads `skills/commander/SKILL.md`, and checks two lists.
  - It contains each of: `name: commander`, `coop work launch`, `coop work sessions`, `coop work watch`, `coop work claims`, `coop work ls`, `coop work round`, `round.md`, `/loop 30m`, `your turn`, `in the background`, `review plan`.
  - It contains none of: `$(coop`, `&& coop`, `>>`, `git add`, `git commit`, `worktree`, `send-keys`, `superpowers`.
- [ ] **Step 2: Run it and confirm it fails** (no such file).
- [ ] **Step 3: Write `SKILL.md`.** Frontmatter `name: commander` with a description that triggers on `/coop:commander` and on "keep my sessions busy", "dispatch cards". The body is the procedure from the spec's "The skill" and "Waking" sections:
  - **Start:** read `ls`, `sessions` and `claims`. Propose a round (ordered cards, the step each gets, the in-flight limit, default 3). Wait for approval, then write `round.md` into the directory `coop work round` prints. Re-write it only when the human edits the round.
  - **Eligibility:** specced and planned cards are eligible by default. An inbox card only if the human put it in. Never waiting or parked cards. A card already planned when put in the round counts as reviewed.
  - **Each wake:** re-read `round.md`, `ls`, `sessions` and `claims`. Work out the in-flight cards from card stage plus their tagged session's status. Then:
    - A plan run whose card reached `planned` with its session idle goes to "your turn: review plan in `<session>`" and holds no slot.
    - An sdd run reaching `review` frees its slot and goes to "your turn" for review and ledger close.
    - A brainstorm holds a slot until its session ends or idles at `specced` or beyond, or, for a small change running `/coop:tdd`, until `review`. Flag it as touching unknown files.
    - A worker idle or waiting before its step's stage goes in "your turn".
    - Fill free slots in round order with `coop work launch`, skipping a card whose likely files overlap a `claims` manifest (say so). On a `BusyError` refusal, report it and move on.
  - **Report:** the shape sketched in the spec. One line, or nothing, when nothing changed.
  - **Waking:** run `coop work watch` in the background (the harness wakes the session when it exits). Handle its lines, then re-arm it. Start `/loop 30m` once as a heartbeat that re-runs a wake and re-arms the watch if none is running.
  - **Round end:** propose the next round and wait.
  - **Never:** git, `coop work done`/`rm`/`park`, or typing into another session. Every `coop work` call is a plain Bash command.
- [ ] **Step 4: Update `plugin.json`'s description** to list commander.
- [ ] **Step 5: Update `docs/work.md`.** Add the four verbs under `## coop work`. Add a `### The commander` subsection under `## The skills`. Add the `launch`/`sessions`/`watch`/`round` grants and why `launch` is granted to `## Permissions`. Note there that a hub started with a non-default `-claude-cmd` or `XDG_STATE_HOME` is not mirrored by CLI launches, and that the board's `enter` and a CLI launch on the same card can race in the window before the tag is set.
- [ ] **Step 6: Update `CLAUDE.md`.**
  - Add `internal/fleet` to the package list in Architecture. The intro says "Six packages", so make it seven.
  - Add a short "The commander (`internal/fleet`, `cmd/coop/workfleet.go`)" subsection after the work store section. It covers: start-and-tag shared with the board; launch refuses only busy or waiting carriers and moves the tag off idle ones; paths come from the password database with the env-block reason; `newToolboxCmd`'s detach mode and `coop tools prepare`; watch's change set and why busy⇄waiting is excluded; no keystroke path.
  - Extend the grant split paragraph to cover the new grants.
- [ ] **Step 7: Run the tests and confirm they pass.** `go test ./internal/skills` should PASS, including the existing `TestMovedSkills` and `TestDerivedSkills`.
