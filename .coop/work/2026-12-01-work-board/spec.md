# Work board, session-start resurfacing, launch-from-card — design

One batch (Don's call): the three pieces ship together, but the plan orders
them **session note → board → launch**, so stopping early leaves something
working.

## Intent

The work store (`.coop/work/`, `coop work`, the five `/coop:*` skills) gave
coop capture. Nothing resurfaces yet: a card is visible only to someone who
runs `coop work ls`. This batch closes the loop three ways — every session
is told what is open in its repo, the hub gets a planner view over every
configured repo, and `enter` on a card starts a session on that card's next
step.

## Goals

- A session coop launches learns, at start and after every compaction, how
  to capture a follow-up and what is open in its repo.
- The hub shows every configured repo's open work, one repo's board at a
  time, without leaving the TUI.
- One keypress takes a card to its next step; the board shows which cards
  have a session on them.
- No stored board state. Everything shown is derived from the store and
  from tmux on each refresh.

## Non-goals

- Telling you when a waiting card becomes unblocked (it just stops showing
  ⏳). *(my call — raised with Don, not asked for)*
- Editing a card's text, or moving a card between stages by hand; stages
  stay derived.
- Repos that are neither in `config.json` nor running a session.
- A full-width kanban; arbiter involvement of any kind.

## Anti-goals

- Scanning repos on the 1-second poll.
- Touching the Model from inside a `tea.Cmd`, or `Update` returning more
  than one command per message.
- A second session launched on a card that already has one.
- `coop hook` printing anything, or failing loudly, on any path that is not
  a successful `SessionStart` note.

## Constraints (from the code as it is)

- The live pane is pinned to `navCols()`; every `WindowSizeMsg` re-pins to
  it, so a wider mode **must** go through `navCols()`
  (`internal/tui/model.go:1227`, `resizeSelf` at 432).
- `retarget` (374) only knows two commands, `hub.AttachCmd` and
  `hub.PlaceholderCmd`; `liveTarget` is a session name reused by
  `resizeLive` (414), `visitedFunc` (236) and the poll's `liveTitleFor`.
- `launcher.command(dir, base)` appends `--settings`, `--plugin-dir`,
  `--add-dir` after `base`; `--add-dir` is variadic and must stay last, so
  anything positional goes in `base` — the way `hub.ForkCommand` does it.
- Nothing sets a pane option at session-create time today.
- `emitSessionNote` (`cmd/coop/hookcli.go:115`) emits only when the toolbox
  has shims on `PATH`; `TestRunHookCLINoOps` asserts empty stdout otherwise.
- `paneFormat` has 18 fields and tmux < 3.5 `vis(3)`-encodes the separator;
  parsers use `splitFields`.
- `e2e-smoke.sh` runs a fake claude (`sleep 300`) with hooks and plugin off.

## Approaches

1. **One list grouped by stage across all repos**, in the 48-column nav.
   First sketch; superseded — every repo's cards interleave and the list is
   the wrong shape for "what is going on in *this* repo".
2. **Two columns: repos with stage counts, then the selected repo's board.**
   *Chosen by Don.* Every configured repo is covered, one is viewed at a
   time, and the repo column is the cross-repo summary.
3. **Full-terminal kanban with real columns.** Rejected: it gives up the
   preview pane, which is what makes a card readable without opening it.

Launch-from-card is in this batch rather than a later one (Don's call): it
is what creates the session↔card link the board's `●` marker needs.

## Part 1 — the session-start note

`coop hook` on `SessionStart` returns one `additionalContext` made of up to
two paragraphs: the existing toolbox note (unchanged, still gated on shims)
and a new **work note**. Either may be absent; with neither, stdout stays
empty.

The work note is built by `work.SessionNote(repo string) string`, where
`repo` is `work.RepoRoot(payload.CWD)`. The repo comes from the payload's
cwd, not from `PATH` as the toolbox's does: a card belongs to the git repo
the session is in, and nothing here is keyed on a hashed slug. No repo root
→ no work note.

Content, facts only:

- Always, when a repo root resolves: two lines saying follow-ups for this
  repo are captured with `coop work add "<what and why>" [--after <slug>]`
  and listed with `coop work ls`.
- When there is open work: one line per open card, `stage  slug — title`,
  in board order (review, implementing, planned, specced, inbox; waiting
  cards marked with what they wait on), capped at 15 with `…and N more`.

Titles come from files in the repo — the same trust as its `CLAUDE.md` —
but are still flattened to one line and cut at 120 characters.

Emitted on every `SessionStart` source, `compact` included, for the reason
the toolbox note is: the failure being guarded is a session that has
forgotten, 200k tokens in. Every failure path is silent.
`TestRunHookCLINoOps` changes to assert empty stdout when the cwd is in no
git repo.

## Part 2 — the board

### Data

`internal/work` gains the read model; the TUI calls the package in-process
(the CLI is the skills' surface, the package is the layout's owner):

```go
type RepoBoard struct {
	Repo   string  // absolute repo root
	Cards  []Card  // open cards only, board order
	Counts struct{ Review, Implementing, Planned, Inbox int } // Planned includes specced
}                    // a waiting card is in Cards but in no count
func Boards(repos []string) []RepoBoard
```

`Card` gains `Detail string`, filled by the package: `4/9` from
`run/progress.md` checkboxes when implementing, `7 tasks` from `### Task`
headings in `plan.md` when planned, empty otherwise. A repo that fails to
read yields an empty board, never an error that blanks the others.

**Waiting.** A card with an unfinished `after:` is waiting at whatever
stage it has reached, on the board and in the work note alike (the CLI's
`ls` labels only inbox ones; the board does not copy that). Waiting cards
are listed but **not counted** — not in `Counts`, not in the header totals:
the numbers mean "things you could pick up now". They do count toward the
repo sort's open total, so a repo holding only blocked work does not sink
among the empty ones. *(my call)*

The repo set is `config.json`'s `repos` (re-read through the existing
`loadRepos` each scan) plus the repo root of every live pane's path,
de-duplicated. Repos sort: any in review first, then by open count
descending, then by name; a repo with nothing open stays listed, at the
bottom.

### Refresh

The scan rides inside the existing poll command — every 5th tick, and
immediately on entering work mode and after an add or a done — and its
result travels on `pollMsg`. One command per message still holds; the
1-second path does no extra I/O on the other four ticks.

The Model takes the store as an injected value (the `loadRepos`/`addRepo`
pattern), so tests substitute a fake; nil disables `w` with a footer
message.

### Layout

`w` toggles work mode (the key is free). `navCols()` returns **72** in work
mode — repo column 28, board column 44 — through the same
`resizeSelf → resizedMsg → retarget` chain the stat column uses. When the
terminal is too narrow for 72 plus a 40-column preview, work mode keeps
`navWidth` and shows one column at a time; `→` swaps repo column for board
and `←` swaps back. *(my call)* The Model
only ever sees its own pane's width, which is pinned, so deciding this
needs the window's width from tmux on entering work mode — one read and
one extra message hop on `w`.

```
┌ repos ────────────────────┐┌ coop ───────────────────────────────────┐
│ repo          rv im pl in ││ REVIEW                                  │
│▸coop        ●  2  1  1  3 ││   hook-nudges                           │
│ sprocket-v2 ●  1  ·  ·  2 ││ IMPLEMENTING                            │
│ dotfiles       ·  ·  ·  1 ││ ● toolbox-v2                4/9         │
│ blog           ·  ·  ·  · ││ PLANNED                                 │
│                           ││   arbiter-channels          7 tasks     │
│                           ││ INBOX                                   │
│                           ││   footer-stale-old     from arbiter     │
│                           ││   revisit-gh-shim      ⏳ toolbox-v2    │
├───────────────────────────┴┴─────────────────────────────────────────┤
│ ↑↓ repo   → open board   + add   w sessions                          │
└──────────────────────────────────────────────────────────────────────┘
```

- Repo column: `●` when any session is live in that repo; `·` is zero.
- Board: cards grouped under five headings — REVIEW, IMPLEMENTING, PLANNED,
  SPECCED, INBOX — a heading omitted when empty. Specced has its own
  heading even though the repo column folds it into `pl`: `enter` does a
  different thing on it. A card shows its slug without
  the `YYYY-MM-DD-` prefix; the title is not shown in the row (it is the
  first thing in the right pane). `●` on a card means a live session is
  tagged with it. Right-hand text is `⏳ <card>` when waiting — it
  wins over everything, so a blocked card never looks free — else `Detail`,
  else `from <card>`.
- One layout function is the single source of geometry for both drawing and
  click mapping, as `pickerLayout` is for the picker. Both columns scroll.

### Keys

| Focus | Key | Action |
|---|---|---|
| repos | `↑↓` `j` `k` | move; the board column follows live |
| repos | `→` `l` `enter` | focus the board |
| board | `↑↓` `j` `k` | move between cards |
| board | `←` `h` `esc` | back to repos |
| board | `enter` | launch or jump (Part 3) |
| board | `D` | confirm, then `work.Done` with reason `dismissed in coop` |
| either | `+` | prompt for text, `work.Add` in the selected repo |
| either | `w`, `esc` from repos | back to sessions |

Clicks select a row in either column. `?` lists these.

### The right pane

The live pane shows the selected card: its tagged session if one is live
(attached exactly as today), otherwise a pager on one file — the first that
exists of `run/review.md` (review only), `plan.md`, `spec.md`, `task.md`.
A review card from the `/coop:tdd` path has no `run/` at all, so it falls
through to its plan or task text. With focus on the repo column it shows that repo's
first card, or the placeholder when the repo has none.

This needs the live pane's *command* separated from its *session target*:
`hub.ViewFileCmd(path string) string` joins `AttachCmd` and
`PlaceholderCmd`, and `retarget` compares a command identity rather than a
session name. While the pane shows a file there is no session target, so
`resizeLive`, `visitedFunc` and the poll's retitle must all treat that as
"nothing selected" — viewing a card's file must never mark a session
visited or resize one. Leaving work mode retargets to the selected session.

### Sessions view

- Header gains the cross-repo totals: `coop  5 sessions · 2 review · 3 inbox`,
  each part omitted at zero.
- No new row line. A launched session is **named** for its card (Part 3),
  so the card is on the row already. *(my call — the earlier mockup had a
  `↳ card` line; this costs no rows and no change to `paneAt`.)*

## Part 3 — launch from a card

`enter` on a card, first match:

| Card | Action |
|---|---|
| has a live tagged session | leave work mode with that session selected |
| waiting (any stage) | confirm `<card> waits on <other> — launch anyway?`; `y` continues down this table, anything else cancels *(my call: a block you cannot override would need a hand edit of task.md)* |
| inbox | launch with `/coop:brainstorm <slug>` |
| specced | launch with `/coop:plan <slug>` |
| planned | launch with `/coop:sdd <slug>` |
| implementing, no session | launch with `/coop:sdd <slug>` (the skill's own resume/discard question takes it from there) |
| review | nothing to launch; footer says it is waiting on your commit and `/coop:ledger close` |

A launch is `newSessionCmd(name, repoRoot, hub.PromptCommand(m.claudeCmd,
prompt))`:

- `hub.PromptCommand(claudeCmd, prompt string) string` appends the
  shell-quoted prompt as a positional argument, on the **base** command, so
  `--add-dir` stays last (a `TestLauncherKeepsAddDirLastForPrompt` beside
  the fork one).
- The session is named `<repo basename>-<card without date>` through the
  existing uniqueness naming.
- In the same command, after `NewSession` succeeds, the hub sets
  `@coop_card` to the slug on the new session's pane — best-effort, with
  the usual comment. It is the first option written at create time; it is
  set by the hub rather than published by `coop hook` so the link exists
  with hooks off and before the first event.
- After launching, the hub leaves work mode with the new session selected.

`@coop_card` joins `paneFormat` (19 fields) and `hub.Pane` as `Card`. On
read it is kept only if `work.ValidSlug` accepts it; a card is matched to a
pane by slug **and** the pane path's repo root. Like every option on the
socket it is writable by any monitored session and is not a boundary — the
worst a forged value does is a wrong `●`.

**To verify against a real `claude`, not assume:** that a positional
`'/coop:sdd <slug>'` on an interactive launch runs the plugin skill as the
first prompt. If it does not, the prompt becomes plain language (`Use the
coop:sdd skill on card <slug>.`) and nothing else changes.

## Docs and tests

- `docs/work.md`, `CLAUDE.md` (work-store section, TUI conventions, the
  pane-option list), README key table.
- `internal/work`: `Boards` ordering and counts, `Detail`, `SessionNote`
  (cap, flattening, waiting marker, no-cards form).
- `internal/hub`: the 19th field through canned 3.4 and 3.5 output,
  `PromptCommand`, `ViewFileCmd`.
- `cmd/coop`: hook note composition for the four toolbox × work cases.
- `internal/tui`: message-by-message per the existing pattern — width
  change through `navCols`, narrow fallback, focus moves, each `enter` row
  of the table above (asserting `fakeTmux.created` and the option write),
  jump-not-relaunch, file view not marking a session visited, add and done
  round-trips.
- `e2e-smoke.sh` cannot exercise launch (its fake claude takes no
  arguments), the same accepted gap as duplicate; it does cover `w` opening
  and closing the board.

## Left to the builder

- The pager command inside `ViewFileCmd` (it must survive `q` or be
  respawned, and degrade when `less` is absent).
- The tmux target form for the create-time `SetPaneOption` — read the
  targeting comments in `internal/hub/tmux.go` first.
- Exact wording of the work note and the footer messages.
- Whether `Boards` reads files concurrently.
