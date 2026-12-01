# coop work store + owned workflow skills — design

Project 1 of 3. Projects 2 (planner view in the hub, "open work" in the
session note) and 3 (one-click dispatch from a card) are separate specs and
are out of scope here; this one must be useful with no TUI change.

## Intent

The brainstorm → spec → plan → implement → review/commit flow works inside
one session and loses things between sessions: follow-ups ("pick this up
after X lands"), deferred review findings and agreed later scope end up in
`review.md` files, memory notes, or nowhere. The flow is also spread over
three owners — superpowers (brainstorming, writing-plans), two personal
skills (`sdd`, `ledger`) and three directories (`docs/superpowers/`, `.sdd/`,
`.ledger/`).

coop takes the whole flow in: one store per repo under `.coop/work/`, five
skills shipped in the plugin coop already injects, and one small CLI that is
the only thing that knows the store's layout.

## Goals

- One directory per unit of work; its stage is **derived** from which files
  exist, never stored in a status field.
- A capture path cheap enough that agents and the human both use it.
- `/coop:brainstorm`, `/coop:plan`, `/coop:sdd`, `/coop:ledger` ship in
  coop's plugin and read/write only the store.
- The plan format is a contract `sdd` can rely on.

## Non-goals

- Any TUI change, any session launched by coop on a card's behalf, any
  session-start listing of open work (projects 2 and 3).
- Migrating existing `docs/superpowers/*`, `.superpowers/*`, `.sdd/*`,
  `.ledger/*`. They stay as history. *(my call)*
- Touching `~/.claude`: removing the personal `sdd`/`ledger` skills and
  disabling superpowers in coop sessions are the operator's to do; the docs
  say so.

## Anti-goals

- A status field, index file or database that can disagree with the files.
- Any git write command, in any skill or CLI verb. The human does all git.
- Worktrees, branches, per-task reviewers, a browser mockup tool.
- Skills that build store paths by hand instead of asking the CLI.

## Constraints

- `.coop/` is committed and is the docker build context for the toolbox
  overlay. The work store must not reach an image build.
- Plugin skills reach only sessions coop launched (`--plugin-dir`), like
  `/coop:init`.
- The plugin tree is regenerated from the binary on every hub launch; skills
  are embedded under `internal/skills/plugin/skills/`.
- brainstorming, writing-plans and test-driven-development derive from superpowers 7.0.2 (MIT,
  © 2025 Jesse Vincent): the notice ships in the plugin tree and the README
  credits it.

## Approaches

1. **Derive a board from the files the current flow already writes**, leave
   skills where they are. Cheapest, but three owners and three directories
   remain, and plan format stays whatever superpowers emits.
2. **Keep superpowers, redirect its output** into `.coop/work/` via session
   context; own only `sdd`/`ledger`. No fork to maintain, but no control over
   what brainstorming and planning do.
3. **Own all the skills in coop's plugin, one store under `.coop/`.**
   *Chosen by Don:* control over direction and behaviour, and the skills are
   mature enough that upstream drift costs little.

## The store

```
.coop/
  .dockerignore            work/ and ledger/ excluded from the build context
  work/<slug>/
    task.md                what and why, one short paragraph; optional
                           `from: <slug>` and `after: <slug>` header lines
    spec.md                design doc (optional — small changes skip it)
    plan.md                implementation plan
    done.md                date + commit subject, or a dismissal reason
    run/                   self-ignoring (.gitignore containing `*`)
      run.md  progress.md  base/  review.md      — exactly sdd's files today
  ledger/                  self-ignoring: open.md closed.md COMMIT_MSG
```

`<slug>` is `YYYY-MM-DD-<topic>`, as plan filenames are today.

Committed: `task.md`, `spec.md`, `plan.md`, `done.md`. Ignored: `run/`,
`ledger/`. Reason: "implementing" and "needs review" describe one working
tree and mean nothing in another checkout; "done" has to travel or a second
checkout shows finished work as planned. *(my call)*

Stage, first match wins:

| Stage | Evidence |
|---|---|
| done | `done.md` |
| review | `run/review.md`, no `run/run.md` |
| implementing | `run/run.md` |
| planned | `plan.md` |
| specced | `spec.md` |
| inbox | `task.md` only |

A card with `after: X` where X is not done is additionally **waiting**; the
moment X is done it is plain inbox again. That is the whole resurfacing
mechanism at the data level — project 2 renders it.

## `coop work` (new `internal/work`, `cmd/coop/workcli.go`)

The one reader/writer of the layout; skills call it rather than `mkdir`.
The repo is the git toplevel of the cwd.

- `coop work add "<text>" [--after <slug>] [--from <slug>] [--slug <topic>]`
  — creates the card with `task.md`, prints the slug. Creates
  `.coop/.dockerignore` entries on first use.
- `coop work ls [--json]` — the derived board for this repo, waiting cards
  marked. Done cards hidden unless `--all`.
- `coop work path <slug>` — prints the card directory, nothing else.
- `coop work done <slug>... [--reason <text>]` — writes `done.md` for each
  slug; several at once so a ledger close is one call. Deleting `done.md`
  reopens a card — there is no verb for it.
- `coop work run <slug>` — ensures `run/` and its self-ignoring
  `.gitignore` exist, prints the path.
- `coop work claims` — every card with a live `run/run.md`, with its date
  and manifest paths: the claim scan `sdd` used to do by glob.
- `coop work ledger` — ensures `.coop/ledger/` and its `.gitignore` exist,
  prints the path.

So the CLI owns every directory; a skill knows only the filenames inside the
`run/` and `ledger/` paths it was handed (`run.md`, `progress.md`, `base/`,
`review.md`; `open.md`, `closed.md`, `COMMIT_MSG`). *(my call, from the
builder check)*

Every verb **except `done`** is granted in the settings file coop injects
(both the per-toolbox one and the so-far grant-free `hooks-settings.json`),
one `Bash(coop work <verb> *)` rule each, so capture never prompts. `done`
prompts: it hides a card and unblocks whatever waits on it, and it happens
at a ledger close, where the human is present anyway. *(my call)*

## The skills

All five: no git writes, no worktrees, paths from `coop work path`.

**`/coop:brainstorm`** — from superpowers brainstorming, changed:
- no visual companion; no "commit the spec";
- explain the mechanism in prose before laying out options;
- small change → the short design stays in the conversation, no `spec.md`
  and no plan; it may be implemented directly in that session, but the skill
  **must ask and get a yes before implementing** *(Don's rule)*; a project → `spec.md` in the card, builder check kept;
- creates the card (`coop work add`) once the topic is clear, or adopts an
  inbox card when started from one;
- scope agreed as "later" is captured with `coop work add --from <slug>`
  before the skill ends;
- hands off to `/coop:plan` for a project, or — after the yes — to
  `/coop:tdd` for a small change.

**`/coop:tdd`** — from superpowers test-driven-development (with its
`writing-good-tests.md` reference), changed:
- it is the direct-implementation path: one session, no plan, no subagents,
  no `run/` — the alternative to `/coop:sdd`, not a step inside it;
- usable by name on its own for a fix that never went through brainstorm;
- no commit steps; on finishing it appends a ledger entry (tagged with the
  slug when there is a card) so the change reaches `/coop:ledger close` the
  same way an `sdd` run does.

`/coop:sdd`'s implementer subagents are **not** pointed at it in this
project: their gate is the plan's covering tests, and changing how they work
is a separate decision. *(my call)*

No session-start "you must check for skills" hook ships with the plugin.

**`/coop:plan`** — from superpowers writing-plans, changed:
- writes `plan.md` in the card;
- every task **must** carry `Files:` (exact paths) and `Covering tests:` (one
  command) — the contract `sdd` consumes;
- no commit steps inside tasks, no worktree or branch mentions;
- hands off to `/coop:sdd <slug>`.

**`/coop:sdd`** — the personal skill, changed:
- `.sdd/<slug>/` → `.coop/work/<slug>/run/`; the claim scan reads
  `.coop/work/*/run/run.md`;
- the infer-and-ask step for missing file lists stays as a fallback for
  hand-written plans;
- Finishing additionally (a) appends one ledger entry for the run — the
  manifest paths, a summary, tagged with the slug — and (b) files every
  review finding it deliberately did not fix as
  `coop work add --from <slug>`.

**`/coop:ledger`** — the personal skill, changed:
- `.ledger/` → `.coop/ledger/`;
- entry gains an optional fourth field, the slug:
  `- date | paths | summary | <slug>`; three-field lines still parse;
- `write` attaches the slug when the session is working on a card (it was
  started from one, or `/coop:brainstorm` created one); an untagged entry is
  still valid — a direct fix need not have a card;
- `close` marks a card done only when, after the close, **no open entry
  still carries its slug** — a run entry closed while a later review-fix
  entry stays open leaves the card in review. For those cards it calls
  `coop work done` once and prints `git add <those done.md paths>` ahead of
  the `git commit -F` line, so the marker rides in the same commit. It still
  runs neither;
- an abandoned commit leaves a card falsely done, exactly as it already
  leaves entries in `closed.md`; deleting `done.md` undoes it. Accepted, and
  said in `docs/work.md`. *(my call)*

## Docs and tests

- `docs/work.md` — the operator guide (layout, stages, the five skills, the
  two things to do by hand in `~/.claude`); a section in `CLAUDE.md`.
- `internal/work`: stage derivation table-tested over temp dirs, `after`
  waiting/unblocking, `claims` output, `run`/`ledger` creating their ignore
  files once, slug validation (a slug is a path component — reject
  anything `safeTool`-style checks would), `add` idempotence on `.dockerignore`.
- `internal/skills`: all six skills materialize; the derived ones contain no
  commit/worktree instruction and no reference to `docs/superpowers` or
  `.sdd/`.

## Left to the builder

- Whether skills invoke `coop` by bare name or by an absolute path written
  into the materialized skill (bare name is on `PATH` wherever the reserved
  set already assumes it).
- Exact `task.md` header syntax and `ls` output format.
- How much of each superpowers skill's prose survives beyond the listed
  changes.
