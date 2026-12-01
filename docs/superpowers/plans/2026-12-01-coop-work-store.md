# coop work store + owned workflow skills — Implementation Plan

> **For agentic workers:** execute this plan with the `sdd` skill. No git
> write commands, no worktrees, no commit steps — the human does all git.
> Every task declares `Files:` and `Covering tests:`; touch nothing else.

**Goal:** One per-repo work store under `.coop/work/`, a `coop work` CLI that
owns its layout, and five workflow skills shipped in coop's plugin.

**Architecture:** A new `internal/work` package derives a card's stage from
which files exist in `.coop/work/<slug>/` — nothing stores a status. A thin
`cmd/coop/workcli.go` exposes it, dispatched before flags like `coop tools`.
The skills are markdown embedded under `internal/skills/plugin/skills/` and
call the CLI by bare name instead of building store paths.

**Tech Stack:** Go (module `coop`), standard library only. Markdown skills.

**Spec:** `docs/superpowers/specs/2026-12-01-coop-work-store-design.md`

## Global Constraints

- No git write command anywhere: not in Go code, not in any skill's text
  except `/coop:ledger` *printing* `git add`/`git commit -F` for the human.
- `internal/work` never shells out. The repo root is found by walking up for
  a `.git` entry (directory or file).
- Tests write only under `t.TempDir()`. Fixture names are invented
  (`sprocket-v2`, `alpha`, `beta`); no path from a real machine.
- Committed store files: `task.md`, `spec.md`, `plan.md`, `done.md`.
  Self-ignoring (a `.gitignore` containing exactly `*\n`): `<card>/run/` and
  `.coop/ledger/`.
- `.coop/.dockerignore` must contain the lines `work/` and `ledger/`.
- Skills invoke `coop` by bare name, one `coop work …` call per Bash command,
  never inside `$(…)` or a `&&` chain — the injected grants match the plain
  command string only.
- Skills never reference `superpowers:`, `docs/superpowers`, `.sdd/` or
  `.ledger/`.
- Match the existing style: comments explain why, not what; table tests.

## Review Focus

1. A slug is a path component. `--slug ../x`, `a/b`, `.`, `` (empty) and a
   `--from`/`--after` value of that shape are rejected and nothing is
   written. → Task 1 (`TestValidSlug`), Task 2 (`TestAddRejectsBadSlug`).
2. `after:` naming a card that no longer exists must not hide the card
   forever: it reads as not waiting. → Task 1 (`TestWaiting`).
3. An existing `.coop/.dockerignore` with the operator's own lines and no
   trailing newline keeps them, gains each coop line exactly once, and is
   untouched on a second call. → Task 2 (`TestEnsureDockerignore`).
4. `coop work` from a subdirectory resolves the repo root; outside any repo
   it exits 1 with a message and creates nothing. → Task 3
   (`TestWorkCLIRepoResolution`).
5. A `run.md` with no `## Manifest` heading claims nothing, and manifest
   lines written as `- path` or `` - `path` `` yield the bare path. → Task 2
   (`TestClaims`).

---

### Task 1: `internal/work` — slugs, cards, derived stage

**Files:**
- Create: `internal/work/work.go`
- Test: `internal/work/work_test.go`

**Covering tests:** `go test ./internal/work`

**Interfaces:**
- Produces:

```go
package work

type Stage string

const (
	StageInbox        Stage = "inbox"
	StageSpecced      Stage = "specced"
	StagePlanned      Stage = "planned"
	StageImplementing Stage = "implementing"
	StageReview       Stage = "review"
	StageDone         Stage = "done"
)

type Card struct {
	Slug    string `json:"slug"`
	Dir     string `json:"dir"`
	Stage   Stage  `json:"stage"`
	Title   string `json:"title"`             // first non-empty body line of task.md
	From    string `json:"from,omitempty"`
	After   string `json:"after,omitempty"`
	Waiting bool   `json:"waiting,omitempty"` // After set, that card exists and is not done
}

func Root(repo string) string                 // <repo>/.coop/work
func RepoRoot(dir string) (string, error)     // nearest ancestor holding a .git entry
func ValidSlug(s string) bool
func NewSlug(topic string, now time.Time) string
func List(repo string) ([]Card, error)        // every card, done included
func Get(repo, slug string) (Card, error)     // os.ErrNotExist-wrapping error when absent
```

- [ ] **Step 1: Write the failing tests** in `work_test.go`. A helper
  `mkCard(t, repo, slug string, files ...string)` creates
  `.coop/work/<slug>/` and each named file (paths like `run/run.md` create
  parents); `task.md` content is passed separately where a test needs it.

```go
func TestValidSlug(t *testing.T) {
	for s, want := range map[string]bool{
		"2026-12-01-work-store": true, "a": true, "v2.1_x": true,
		"": false, ".": false, "..": false, "a/b": false, "../x": false,
		"a b": false, ".hidden": false, strings.Repeat("a", 81): false,
	} {
		if got := ValidSlug(s); got != want {
			t.Errorf("ValidSlug(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestNewSlug(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for topic, want := range map[string]string{
		"Footer goes stale-old after the last answer!": "2026-12-01-footer-goes-stale-old-after",
		"  revisit   GH shim ":                         "2026-12-01-revisit-gh-shim",
		"???":                                          "2026-12-01-task",
	} { /* NewSlug(topic, now) == want */ }
}

func TestStage(t *testing.T) {
	cases := []struct {
		files []string
		want  Stage
	}{
		{[]string{"task.md"}, StageInbox},
		{[]string{"task.md", "spec.md"}, StageSpecced},
		{[]string{"task.md", "spec.md", "plan.md"}, StagePlanned},
		{[]string{"plan.md"}, StagePlanned}, // small change: no spec
		{[]string{"plan.md", "run/run.md", "run/progress.md"}, StageImplementing},
		{[]string{"plan.md", "run/run.md", "run/review.md"}, StageImplementing},
		{[]string{"plan.md", "run/review.md"}, StageReview},
		{[]string{"plan.md", "run/review.md", "done.md"}, StageDone},
		{[]string{"task.md", "done.md"}, StageDone},
	}
	// each: mkCard, Get, compare Stage
}

func TestTaskHeader(t *testing.T) {
	// task.md "from: alpha\nafter: beta\n\nFooter goes stale.\nMore.\n"
	//   → From "alpha", After "beta", Title "Footer goes stale."
	// task.md "Just text\n" → From "", After "", Title "Just text"
	// task.md "after: ../x\n\nT\n" → After "" (invalid slug ignored), Title "T"
	// no task.md at all → Title == Slug
}

func TestWaiting(t *testing.T) {
	// beta has "after: alpha"; alpha is inbox      → beta.Waiting true
	// alpha gains done.md                           → beta.Waiting false
	// gamma has "after: missing" (no such card)     → gamma.Waiting false
}

func TestListOrderAndIgnores(t *testing.T) {
	// List returns cards sorted by Slug; a stray file in .coop/work and a
	// directory whose name fails ValidSlug are skipped; a repo with no
	// .coop/work returns (nil, nil).
}

func TestRepoRoot(t *testing.T) {
	// repo/.git/ exists; RepoRoot(repo/a/b) == repo
	// repo2/.git is a FILE (a linked checkout); RepoRoot(repo2) == repo2
	// a temp dir with no .git anywhere above it inside the temp tree → error
}
```

- [ ] **Step 2: Run** `go test ./internal/work` — expect a build failure
  (package does not exist).

- [ ] **Step 3: Implement `work.go`.**
  - `ValidSlug`: 1–80 runes of `[A-Za-z0-9._-]`, first rune alphanumeric.
  - `NewSlug`: `now.Format("2006-01-02") + "-" + topic`, where topic is
    lowercased, every run of non-`[a-z0-9]` collapsed to one `-`, trimmed of
    `-`, cut to the first 5 `-`-separated words; empty → `task`.
  - Stage: first match of `done.md` → done; `run/review.md` without
    `run/run.md` → review; `run/run.md` → implementing; `plan.md` → planned;
    `spec.md` → specced; else inbox.
  - `task.md` header: leading lines matching `from: <slug>` / `after: <slug>`
    up to the first line that is neither; a value failing `ValidSlug` is
    dropped. Title is the first non-empty line after the header.
  - `RepoRoot` in the test for "no .git above" must not climb out of the temp
    tree in a way that finds the developer's real repo: `RepoRoot` takes the
    start dir only, so the test asserts the error **or** a result outside the
    temp dir is not equal to any temp path — write it as
    `if err == nil && strings.HasPrefix(got, tmp) { t.Fatal }`.

- [ ] **Step 4: Run** `go test ./internal/work` — expect PASS.

---

### Task 2: `internal/work` — writers, claims, grants

**Files:**
- Create: `internal/work/store.go`
- Test: `internal/work/store_test.go`

**Covering tests:** `go test ./internal/work`

**Interfaces:**
- Consumes: everything Task 1 produces.
- Produces:

```go
type AddOptions struct{ Slug, From, After string }

// Add creates the card and its task.md. Opts.Slug, when set, is a topic:
// the card is NewSlug(Slug, now). Unset, the topic is text.
func Add(repo, text string, opts AddOptions, now time.Time) (Card, error)

// Done writes done.md ("<YYYY-MM-DD>\n<reason>\n") for every slug.
func Done(repo string, slugs []string, reason string, now time.Time) error

func RunDir(repo, slug string) (string, error)  // <card>/run, .gitignore ensured
func LedgerDir(repo string) (string, error)     // <repo>/.coop/ledger, .gitignore ensured

type Claim struct {
	Slug  string   `json:"slug"`
	Date  string   `json:"date"`  // run.md mtime, YYYY-MM-DD
	Paths []string `json:"paths"`
}

func Claims(repo string) ([]Claim, error)

// Grants are the rule bodies hub.BashRule renders into the injected
// settings. `done` is deliberately absent.
func Grants() []string
```

- [ ] **Step 1: Write the failing tests** in `store_test.go`.

```go
func TestAdd(t *testing.T) {
	// now = 2026-12-01. Add(repo, "Footer goes stale-old", {}, now):
	//   Slug "2026-12-01-footer-goes-stale-old", Stage inbox,
	//   task.md == "Footer goes stale-old\n"
	// Same call again → Slug "...-stale-old-2" (capture never fails on a
	//   collision); a third → "-3".
	// Add(repo, "x", {From: "<first slug>", After: "<first slug>"}, now):
	//   task.md == "from: <slug>\nafter: <slug>\n\nx\n", Card.Waiting true
	// Add(repo, "long text here", {Slug: "gh shim"}, now) → "2026-12-01-gh-shim"
	// Multi-line text is kept verbatim after the header.
}

func TestAddRejectsBadSlug(t *testing.T) {
	// Each of: text "" / "  \n"; From "../x"; After "a/b";
	// From "nope" (valid shape, no such card); After "nope"
	//   → error, and .coop does not exist afterwards.
}

func TestDone(t *testing.T) {
	// Done(repo, {alpha, beta}, "added work store", now) writes both
	//   done.md == "2026-12-01\nadded work store\n"; both Stage done.
	// Done(repo, {alpha, "missing"}, ...) → error and alpha2 (a fresh
	//   not-done card in that call) has NO done.md: validate all, then write.
	// Done on an already-done card succeeds and leaves done.md unchanged.
}

func TestRunDirAndLedgerDir(t *testing.T) {
	// RunDir(repo, alpha) == <card>/run; run/.gitignore == "*\n"
	// RunDir(repo, "missing") → error, nothing created
	// LedgerDir(repo) == <repo>/.coop/ledger; .gitignore == "*\n"
	// A .gitignore the operator edited is not overwritten on a second call.
}

func TestEnsureDockerignore(t *testing.T) {
	// No file: after Add, .coop/.dockerignore == "work/\nledger/\n"
	// Existing "secrets" (no trailing newline): becomes
	//   "secrets\nwork/\nledger/\n"
	// Existing "work/\n": becomes "work/\nledger/\n"
	// Second Add/RunDir/LedgerDir: bytes unchanged.
}

func TestClaims(t *testing.T) {
	// alpha run/run.md:
	//   "Plan: p.md\nDate: x\n\n## Manifest\ninternal/a.go\n- internal/b.go\n- `cmd/c.go`\n\n## Notes\nignored.go\n"
	//   → Claim{Slug: alpha, Paths: [internal/a.go internal/b.go cmd/c.go]}
	// beta run/run.md with no "## Manifest" heading → no claim
	// gamma has run/review.md only → no claim
	// Date equals the run.md mtime formatted 2006-01-02 (set it with os.Chtimes).
}

func TestGrants(t *testing.T) {
	want := []string{"coop work add", "coop work ls", "coop work path",
		"coop work run", "coop work claims", "coop work ledger"}
	// reflect.DeepEqual(Grants(), want); none has the prefix "coop work done"
}
```

- [ ] **Step 2: Run** `go test ./internal/work` — expect a build failure on
  the undefined names.

- [ ] **Step 3: Implement `store.go`.** One unexported `ensureStore(repo)`
  creates `.coop/` and brings `.dockerignore` up to date (line-wise compare,
  append missing lines, add a newline first when the file lacks a trailing
  one); `Add`, `RunDir` and `LedgerDir` call it. Validation happens before any
  write. Manifest parsing: lines after `## Manifest` up to the next line
  starting with `#`; trim space, a leading `- `, and surrounding backticks;
  skip empties.

- [ ] **Step 4: Run** `go test ./internal/work` — expect PASS.

---

### Task 3: `coop work` CLI

**Files:**
- Create: `cmd/coop/workcli.go`
- Test: `cmd/coop/workcli_test.go`
- Modify: `cmd/coop/main.go` (dispatch, beside the `isToolsCmd` block at
  ~line 207)

**Covering tests:** `go test ./cmd/coop -run 'TestWorkCLI|TestIsWorkCmd'`

**Interfaces:**
- Consumes: `work.RepoRoot`, `List`, `Get`, `Add`, `AddOptions`, `Done`,
  `RunDir`, `LedgerDir`, `Claims`.
- Produces:

```go
func isWorkCmd(args []string) bool // args[0] == "work"
func runWorkCLI(args []string, cwd string, now func() time.Time, stdout, stderr io.Writer) int
```

`main` calls `runWorkCLI(os.Args[1:], cwd, time.Now, os.Stdout, os.Stderr)`
with `cwd` from `os.Getwd()`.

Behaviour, exact:

| Command | stdout | Exit |
|---|---|---|
| `work add <text> [--after S] [--from S] [--slug T]` | the new slug + `\n` | 0 |
| `work ls [--json] [--all]` | board (below) | 0 |
| `work path <slug>` | card dir + `\n` | 0; unknown slug 1 |
| `work done <slug>... [--reason R]` | nothing | 0 |
| `work run <slug>` | run dir + `\n` | 0 |
| `work claims` | claims (below) | 0 |
| `work ledger` | ledger dir + `\n` | 0 |
| no/unknown verb, missing operand | usage on stderr | 2 |
| any `work` error | `coop work: <err>` on stderr | 1 |

Flags may appear before or after positionals (hand-parse; `flag` stops at
the first positional). `add` takes exactly one positional.

`ls` text: one line per card, `fmt.Fprintf(w, "%-13s %s  %s\n", label, slug,
title)`, where label is the stage, or `waiting` when `Card.Waiting`; a
waiting line ends with `  [after <slug>]`, a card with `From` and not waiting
ends with `  [from <slug>]`. Order: review, implementing, planned, specced,
inbox (waiting last within inbox), then done; by slug within a group. Done
cards are omitted unless `--all`. `--json` prints the same ordered,
same-filtered `[]work.Card` with `json.MarshalIndent(…, "", "  ")`; an empty
board prints `[]`.

`claims` text: per claim `<slug>  <date>\n` then each path indented two
spaces. No claims prints nothing.

- [ ] **Step 1: Write the failing tests.** A helper builds a temp repo with
  `.git/` and runs `runWorkCLI` with a fixed clock (2026-12-01), returning
  exit code, stdout, stderr.

```go
func TestIsWorkCmd(t *testing.T)            // {"work"} true; {} and {"tools"} false
func TestWorkCLIAddAndLs(t *testing.T) {
	// add "Footer stale" → stdout "2026-12-01-footer-stale\n", exit 0
	// add --after 2026-12-01-footer-stale "revisit gh shim" (flag first) and
	// add "third" --from 2026-12-01-footer-stale (flag last) both exit 0
	// ls → exactly:
	//   "inbox         2026-12-01-footer-stale  Footer stale\n" +
	//   "inbox         2026-12-01-third  third  [from 2026-12-01-footer-stale]\n" +
	//   "waiting       2026-12-01-revisit-gh-shim  revisit gh shim  [after 2026-12-01-footer-stale]\n"
	// ls --json unmarshals to 3 cards in that order
}
func TestWorkCLIDoneHidesAndUnblocks(t *testing.T) {
	// done <first> --reason "shipped" → exit 0, empty stdout
	// ls: first absent; the after-card's label is now "inbox"
	// ls --all: first present with label "done"
}
func TestWorkCLIPaths(t *testing.T) {
	// path/run/ledger print the absolute dirs; run creates run/.gitignore
	// path nope → exit 1, stderr has "coop work:", stdout empty
}
func TestWorkCLIClaims(t *testing.T)        // one run.md with a manifest → "slug  date\n  a.go\n  b.go\n"
func TestWorkCLIRepoResolution(t *testing.T) {
	// cwd = repo/internal/deep → add works, card lands under repo/.coop/work
	// cwd = a temp dir with no .git → exit 1, stderr "coop work:", and no
	//   .coop directory is created there
}
func TestWorkCLIUsage(t *testing.T) {
	// {"work"}, {"work","frob"}, {"work","add"}, {"work","add","a","b"},
	// {"work","path"}, {"work","done"} → exit 2, usage on stderr
}
```

- [ ] **Step 2: Run** the covering command — expect a build failure.
- [ ] **Step 3: Implement** `workcli.go` and the `main.go` dispatch block
  (comment: capture is called from inside sessions and must not pay for a
  TUI).
- [ ] **Step 4: Run** the covering command — expect PASS.

---

### Task 4: skills derived from superpowers — brainstorm, plan, tdd

**Files:**
- Create: `internal/skills/plugin/skills/brainstorm/SKILL.md`
- Create: `internal/skills/plugin/skills/brainstorm/builder-check-prompt.md`
- Create: `internal/skills/plugin/skills/plan/SKILL.md`
- Create: `internal/skills/plugin/skills/tdd/SKILL.md`
- Create: `internal/skills/plugin/skills/tdd/writing-good-tests.md`
- Create: `internal/skills/plugin/NOTICE`
- Modify: `internal/skills/plugin/.claude-plugin/plugin.json` (description)
- Modify: `internal/skills/skills.go` (package comment only: no longer "one skill")
- Test: `internal/skills/derived_test.go`

**Covering tests:** `go test ./internal/skills`

**Sources** (read-only; copy, then change):
`~/.claude/plugins/cache/claude-plugins-official/superpowers/7.0.2/skills/`
`brainstorming/{SKILL.md,builder-check-prompt.md}`,
`writing-plans/SKILL.md`,
`test-driven-development/{SKILL.md,writing-good-tests.md}`, and `LICENSE`
two levels up.

**Interfaces:**
- Consumes: the `coop work` verbs from Task 3, by name only.
- Produces: skill names `brainstorm`, `plan`, `tdd` (frontmatter `name:`),
  and the two contract strings `/coop:sdd` consumes: every plan task carries
  a `**Files:**` block and a `**Covering tests:**` line.

- [ ] **Step 1: Write the failing test** `derived_test.go`.

```go
func TestDerivedSkills(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	// WritePlugin(dir); for each skill read skills/<name>/SKILL.md
	forbidden := []string{"superpowers:", "docs/superpowers", "git commit",
		"git add", "worktree", "visual-companion", "Visual Companion",
		"browser", ".sdd/", ".ledger/", "$(coop"}
	want := map[string][]string{
		"brainstorm": {"name: brainstorm", "coop work add", "coop work path",
			"--from", "/coop:plan", "/coop:tdd", "spec.md",
			"Never implement before your partner says yes",
			"builder-check-prompt.md"},
		"plan": {"name: plan", "coop work path", "plan.md", "**Files:**",
			"**Covering tests:**", "/coop:sdd"},
		"tdd": {"name: tdd", "writing-good-tests.md", "coop work ledger",
			"open.md"},
	}
	// every forbidden string absent from all three; every wanted string present
}

func TestDerivedReferencesMaterialize(t *testing.T) {
	// skills/brainstorm/builder-check-prompt.md and
	// skills/tdd/writing-good-tests.md exist and are non-empty;
	// NOTICE exists and contains "Jesse Vincent" and "MIT License"
}

func TestPluginDescriptionNamesTheWorkflow(t *testing.T) {
	// plugin.json still parses, name == "coop", description mentions "workflow"
}
```

- [ ] **Step 2: Run** `go test ./internal/skills` — expect FAIL (files missing).

- [ ] **Step 3: Write `brainstorm/SKILL.md`** from the brainstorming source,
  changed as follows and otherwise kept:
  - frontmatter `name: brainstorm`; description says what it is for and
    drops the "You MUST use this before any creative work" compulsion.
  - Delete the Visual Companion section, the "Show, don't tell" offer of it,
    and every sentence that mentions a browser tab or mockups-in-browser.
    Text sketches stay.
  - Add to "Lay out the approaches": explain the mechanism in prose before
    presenting options.
  - Size the Work becomes: **small change** → the short design stays in the
    conversation, no `spec.md`, no plan; state it, then ask to implement.
    Include verbatim: "Never implement before your partner says yes." After
    the yes, hand off to `/coop:tdd`. **Project** → full design at
    `spec.md` in the card directory, builder check kept, then `/coop:plan`.
  - The card: once the topic is clear, run `coop work add "<one-paragraph
    what and why>" --slug "<topic>"` and remember the printed slug; when
    invoked with a slug argument, adopt that card instead. Get its directory
    with `coop work path <slug>` — as its own command, never inside
    `$(…)` — and write `spec.md` there.
  - Before ending: anything agreed as "later" or out of scope but wanted is
    captured with `coop work add "<text>" --from <slug>`.
  - "Where it goes" names the card directory only; drop "committed".
  - The hard gate's last line names `/coop:plan` (project) and `/coop:tdd`
    (small change, after the yes).
- [ ] **Step 4: Copy `builder-check-prompt.md`** unchanged.
- [ ] **Step 5: Write `plan/SKILL.md`** from the writing-plans source:
  - frontmatter `name: plan`; takes the card slug as its argument, and with
    none runs `coop work ls` and asks which.
  - Reads `spec.md` from, and writes `plan.md` to, the directory
    `coop work path <slug>` prints.
  - Overview: drop "Frequent commits" and the worktree Context paragraph.
  - Plan header's agentic-worker line becomes: execute with `/coop:sdd
    <slug>`; no git write commands.
  - Task Structure: every task carries `**Files:**` (exact paths, Create /
    Modify / Test) and a new mandatory `**Covering tests:**` line holding one
    runnable command. State that both are required because `/coop:sdd`
    builds its manifest and its per-task gate from them, and that a task
    without them is a plan defect the self-review must catch (add it as
    self-review item 6).
  - Remove the Commit step from the task template and from Step Granularity.
  - Execution Handoff becomes: link the plan, ask whether it captures what
    they want, then name `/coop:sdd <slug>` as the next step. No choice of
    execution method.
- [ ] **Step 6: Write `tdd/SKILL.md`** from the test-driven-development
  source, kept whole except:
  - frontmatter `name: tdd`; description adds that it is coop's
    direct-implementation path for a small change or fix — one session, no
    plan, no subagents.
  - Reword the one "before commit" phrase so no instruction to commit
    remains; add under the Final Rule a "Finishing" section: no git write
    commands; run `coop work ledger` (own command), then append one line to
    `<that dir>/open.md` with `>>`, format
    `- YYYY-MM-DD HH:MM | path/one.go, path/two.go | one-sentence summary | <slug>`
    — the last field only when the work belongs to a card.
  - Any cross-reference to another superpowers skill is removed or pointed
    at the coop skill of the same role.
- [ ] **Step 7: Copy `writing-good-tests.md`**, removing any `superpowers:`
  reference.
- [ ] **Step 8: Write `NOTICE`**: one sentence that `skills/brainstorm`,
  `skills/plan` and `skills/tdd` are derived from superpowers 7.0.2, then the
  full text of its `LICENSE`.
- [ ] **Step 9: Update** `plugin.json` description to
  `"coop's workflow skills (brainstorm, plan, sdd, tdd, ledger) and toolbox setup (init)"`
  and the `skills.go` package comment's first sentence to match.
- [ ] **Step 10: Run** `go test ./internal/skills` — expect PASS, including
  the pre-existing tests.

---

### Task 5: skills moved from `~/.claude` — sdd, ledger

**Files:**
- Create: `internal/skills/plugin/skills/sdd/SKILL.md`
- Create: `internal/skills/plugin/skills/ledger/SKILL.md`
- Test: `internal/skills/personal_test.go`

**Covering tests:** `go test ./internal/skills`

**Sources** (read-only): `~/.claude/skills/sdd/SKILL.md`,
`~/.claude/skills/ledger/SKILL.md`.

Runs after Task 4 (same package's tests), not in a wave with it.

- [ ] **Step 1: Write the failing test** `personal_test.go`.

```go
func TestMovedSkills(t *testing.T) {
	forbidden := []string{"superpowers", ".sdd/", ".ledger/", "worktrees/",
		"land.patch", "$(coop"}
	want := map[string][]string{
		"sdd": {"name: sdd", "coop work path", "coop work run",
			"coop work claims", "coop work ledger", "coop work add",
			"--from", "plan.md", "Covering tests", "open.md"},
		"ledger": {"name: ledger", "coop work ledger", "coop work done",
			"--reason", "git add", "git commit -F", "| <slug>"},
	}
	// WritePlugin to a temp dir; assert as in TestDerivedSkills
}

func TestLedgerNeverRunsGit(t *testing.T) {
	// ledger SKILL.md contains "Do not run `git commit`, `git add`"
}
```

- [ ] **Step 2: Run** `go test ./internal/skills` — expect FAIL.

- [ ] **Step 3: Write `sdd/SKILL.md`** from the source, changed:
  - Argument is the card slug (none → `coop work ls`, ask). The plan is
    `plan.md` in the directory `coop work path <slug>` prints. Drop "This
    replaces superpowers:…" and name `/coop:plan` where the source names
    writing-plans.
  - Every `.sdd/<slug>/…` path becomes a path under RUN, the directory
    `coop work run <slug>` prints (run once in Setup; it creates the
    self-ignoring directory, so the `.sdd/.gitignore` step is deleted).
  - Setup step 3's claim scan is `coop work claims`, ignoring this slug's
    own line; the stop-and-ask rule on overlap is unchanged.
  - Setup step 2: a plan from `/coop:plan` declares `Files:` and
    `Covering tests:` per task; the infer-and-ask path stays, described as
    the fallback for a hand-written plan.
  - Resume: `RUN/run.md` with a `## Manifest` → unfinished, ask resume or
    discard. `RUN/review.md` with no `run.md` → a finished prior run: say so
    and empty RUN (keep its `.gitignore`) before starting fresh. Delete the
    paragraph about leftovers from older skill versions.
  - Finishing gains two steps after releasing `run.md`:
    1. run `coop work ledger`, then append with `>>` to `<dir>/open.md` one
       line: `- YYYY-MM-DD HH:MM | <every manifest path, comma-separated> | <one-sentence summary> | <slug>`;
    2. for each review finding deliberately not fixed, and each concern in
       `progress.md` left open, run
       `coop work add "<finding, with file:line>" --from <slug>` and list the
       new slugs in the report.
  - Red flags: keep all that still apply; the worktree/branch/commit ones
    stay (they are prohibitions), reworded to avoid the literal `worktrees/`.
- [ ] **Step 4: Write `ledger/SKILL.md`** from the source, changed:
  - Files live in the directory `coop work ledger` prints (run it first, as
    its own command); delete the create-directory-and-gitignore sentence.
  - Entry format: `- YYYY-MM-DD HH:MM | paths | summary | <slug>`, the
    fourth field optional; three-field lines are valid everywhere.
  - write: attach the slug when this session is working on a card (it was
    started from one, or created one); otherwise leave the field off.
  - close, new step between drafting the message and moving lines: collect
    the slugs of the selected entries; a card is finished only if **no entry
    remaining in `open.md` carries its slug**. For those, run one
    `coop work done <slug>... --reason "<subject>"` (this prompts — expected),
    and print, above the commit line,
    `git add .coop/work/<slug>/done.md` per card. State that an abandoned
    commit is undone by deleting `done.md`.
  - show: print the slug field when present.
  - The closing rule stays verbatim: "Do not run `git commit`, `git add`, or
    any other git write command, and do not offer to."
- [ ] **Step 5: Run** `go test ./internal/skills` — expect PASS.

---

### Task 6: inject the grants; document the store

**Files:**
- Modify: `cmd/coop/main.go` (the `hub.WriteHookSettings(p, exe)` call, ~line 288)
- Modify: `cmd/coop/toolscli.go` (`sessionSettingsPath`, ~line 409)
- Test: `cmd/coop/workgrants_test.go`
- Create: `docs/work.md`
- Modify: `CLAUDE.md`, `README.md`

**Covering tests:** `go test ./cmd/coop ./internal/hub ./internal/work ./internal/skills`

**Interfaces:**
- Consumes: `work.Grants() []string`, `hub.WriteSessionSettings(path, exe string, allow []string) error`, `toolbox.Grants(repo) []string`.
- Produces: `func sessionGrants(repo string) []string` in `toolscli.go` —
  `toolbox.Grants(repo)` followed by `work.Grants()`.

- [ ] **Step 1: Write the failing test** `workgrants_test.go`.

```go
func TestSessionSettingsCarryWorkGrants(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	repo := t.TempDir()
	p := sessionSettingsPath(repo, "/usr/local/bin/coop")
	// p != ""; the file's permissions.allow contains
	//   "Bash(coop work add *)" … one per work.Grants() entry,
	// and no rule containing "coop work done"
}

func TestSessionGrantsOrder(t *testing.T) {
	// sessionGrants(repo with no shims) == work.Grants()
}
```

- [ ] **Step 2: Run** `go test ./cmd/coop -run 'TestSession'` — expect FAIL.
- [ ] **Step 3: Implement.** `sessionSettingsPath` passes
  `sessionGrants(repo)`; `main.go` calls
  `hub.WriteSessionSettings(p, exe, work.Grants())` and its comment stops
  saying "no grants" (it now carries the `coop work` capture grants and
  nothing repo-specific). `hub.WriteHookSettings` itself is left alone.
- [ ] **Step 4: Write `docs/work.md`**: the store layout and what is
  committed vs ignored; the stage table; `after`/waiting; every `coop work`
  verb; the five skills and how a card moves through them (small change vs
  project); which verbs are pre-granted and why `done` prompts; the
  abandoned-commit note; and a "by hand" section — remove
  `~/.claude/skills/{sdd,ledger}`, disable superpowers for sessions coop
  launches, update any global instruction that names `.sdd/`; sessions
  started outside coop get no `/coop:*` skills; existing
  `docs/superpowers/`, `.sdd/`, `.ledger/` are left as history.
- [ ] **Step 5: Update `CLAUDE.md`**: Architecture list gains
  `internal/work`; a "The work store" section in the file's existing voice
  covering derived-not-stored, the CLI as sole owner of the layout, the
  grant split, and that the skills are embedded like `/coop:init`; the
  `internal/skills` bullet and "The init skill" intro no longer say "one
  skill". **Update `README.md`**: a short workflow section linking
  `docs/work.md`, and a credit line for superpowers (MIT, Jesse Vincent).
- [ ] **Step 6: Run** the covering command — expect PASS.

---

## After the run (human, needs a real `claude`)

Not gated by any test, because no unit test can ask Claude Code's
permission matcher: in a coop-launched session confirm that `coop work ls`
(no arguments) and `coop work add "x"` run without a prompt and that
`coop work done x` prompts. If the bare, argument-less form prompts, the
fix is in `work.Grants`/`hub.BashRule` rendering, not in the skills.
