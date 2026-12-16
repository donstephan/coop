# The work store — setup and use

The work store is a per-repo list of units of work — **cards** — kept in
`.coop/work/` beside the code. It exists because the brainstorm → spec → plan
→ implement → commit flow works inside one session and loses things between
sessions: "pick this up after X lands", a review finding nobody fixed, scope
agreed as "later". Those used to end up in a `review.md`, a memory note, or
nowhere. Now they are a card, and one command shows them all.

Six skills in the plugin coop already injects — `/coop:brainstorm`,
`/coop:plan`, `/coop:tdd`, `/coop:sdd`, `/coop:debug` and `/coop:ledger` — run
the flow over the store, a seventh, `/coop:commander`, keeps several sessions
fed with its cards, and one small CLI, `coop work`, is the only thing that knows its
layout.

## The store

```
.coop/
  .dockerignore            gains work/, ledger/ and commander/ on first use
  work/<slug>/
    task.md                what and why; optional from:/after: header lines
    spec.md                the design (a project has one; a small change doesn't)
    plan.md                the implementation plan
    done.md                date, then the commit subject or a dismissal reason
    parked.md              date, then why it was put off
    run/                   self-ignoring: run.md progress.md base/ review.md
  ledger/                  self-ignoring: open.md closed.md COMMIT_MSG
  commander/               self-ignoring: round.md
```

A slug is the date plus up to five words of the topic:
`2026-12-01-footer-goes-stale-old`. A second card with the same topic on the
same day gets `-2`, a third `-3` — capturing never fails on a collision.

**Committed:** `task.md`, `spec.md`, `plan.md`, `done.md`, `parked.md`. **Ignored:** each
card's `run/`, the whole `ledger/` and the whole `commander/`, by a `.gitignore` containing `*` that
`coop work` drops into each directory when it creates it (a `.gitignore` you
have edited is left alone). The split follows what each file means in another
checkout. "Implementing" and "needs review" describe *this* working tree and
are false in any other, so they stay here. "Done" has to travel, or a second
checkout shows finished work as still planned; so does "parked", a decision
about the work rather than about this tree.

`.coop/` is also the toolbox overlay's docker build context, so coop appends
`work/`, `ledger/` and `commander/` to `.coop/.dockerignore` — line by line, keeping
whatever you had there — so no card ever reaches an image build.

## Stages

A card's stage is **derived from which files exist**, every time it is read.
There is no status field to update, and so none that can disagree with the
files. First match wins:

| Stage | Evidence |
|---|---|
| done | `done.md` |
| implementing | `run/run.md` |
| review | `run/review.md`, or an open ledger entry tagged with the card's slug (and no `run/run.md`) |
| planned | `plan.md` |
| specced | `spec.md` |
| inbox | `task.md` only |

Moving a card is creating or deleting a file. In particular, **deleting
`done.md` reopens a card** — there is no verb for that, because there is
nothing else to undo.

### Waiting

A card created with `--after <slug>` carries `after: <slug>` in its `task.md`,
and reads as **waiting** for as long as that other card is not done. The
moment it is, the waiting card is plain inbox again. That is the whole
resurfacing mechanism: "revisit the gh shim after the toolbox lands" is a card
that stays out of the way and then comes back by itself.

Only an inbox card is shown as `waiting`. A card you have already taken
further — specced, planned, a run in progress — keeps its stage in
`coop work ls` and ends with `[after <slug>]`, so you can still see what it
was meant to follow. A done card is never waiting.

If the card it waits on is later deleted, it reads as **not** waiting. A
predecessor that vanished must not hide a card forever.

### Parked

A parked card is one you have looked at and decided **not now** — not
untriaged, like inbox, and not gone, like `rm`. `coop work park` writes
`parked.md` (the date, then the reason) and `coop work unpark` deletes it.
Parking sits beside the stage rather than replacing it, so a planned card you
put off is still planned when you pick it back up. Only cards not yet started
can be parked: an implementing card holds its run's files, a card in review is
waiting on your commit, and a done card has nothing left to defer.

A parked card stays on the board, under its own heading at the bottom, with
how long it has been parked — that is what keeps a backlog from becoming a
graveyard. It is left out of every count, out of `coop work ls` unless
`--all`, and out of the session-start note, which says only how many there
are. The age comes from the date inside `parked.md`, not the file's mtime,
which git does not keep. Parked wins over waiting: a card that is both shows
as parked. A card waiting on a parked card stays waiting, since the parked
one is not done.

`--from <slug>` is the other header: where the card came from (a follow-up
filed during a brainstorm, a review finding left over from a run). It changes
nothing about the stage; `coop work ls` shows it.

Both must name a card that **exists when you add** — a typo is an error, and
nothing is written. Task text that itself begins `after:` or `from:` is kept
as text: `coop work add` writes it below an empty header, so it is the
card's title rather than a header.

## `coop work`

Run from anywhere in the repo: the repo is the nearest directory at or above
the working directory holding a `.git` entry (a file counts, as in a linked
checkout). Outside any repo it says so and creates nothing.

| Command | What it does |
|---|---|
| `coop work add "<text>" [--after S] [--from S] [--slug T]` | Create a card with `text` as its `task.md`; prints the slug. `--slug` is a topic to build the slug from (`gh shim` → `<today>-gh-shim`), for when the text is too long to make a good one; one already dated (`2026-11-28-gh-shim`) is used as given, with the usual `-2` suffix on a collision. A `--slug` that is empty, contains `/`, `\` or `..`, or starts with `.` is an error and nothing is written. |
| `coop work ls [--json] [--all]` | The board: review, implementing, planned, specced, inbox (waiting cards last), each sorted by slug. Parked and done cards only with `--all`, parked ones after the rest and ending `[parked since <date>]`, done ones last. |
| `coop work note <slug> "<text>"` | Append `text` to an inbox card's `task.md` as a paragraph of its own, so a related finding joins that card instead of becoming a sibling. The title stays the first line. Refused for any card past inbox: from `spec.md` on, nothing reads `task.md` back into the design. |
| `coop work path <slug>` | Print the card's directory, nothing else. |
| `coop work done <slug>... [--reason R]` | Write `done.md` for every slug. All are checked first, so one typo leaves none closed; an already-done card is left as it is. |
| `coop work park <slug> [--reason R]` | Write `parked.md`. Refused for an implementing, review or done card; an already-parked card keeps its first date. |
| `coop work unpark <slug>` | Delete `parked.md`; a card that is not parked is left as it is. |
| `coop work rm <slug> [--force]` | Delete the card's directory and print `unblocked: <slug>` for each card that was waiting on it. Refused while its `run/run.md` exists, even with `--force` — delete that file to abandon the run first. Refused while open ledger entries carry the card, unless `--force`; those entries are left as they are, and a later close drops the slug it can no longer mark done. A committed card still needs a `git rm` (or the deletion staged) to leave other checkouts. |
| `coop work run <slug>` | Create the card's self-ignoring `run/` if needed; print it. |
| `coop work claims` | Every card whose `run/run.md` exists with a `## Manifest` section, whatever its stage: its slug, the date (the file's modification time), and the paths listed under that heading. |
| `coop work ledger` | Create the self-ignoring `.coop/ledger/` if needed; print it. |
| `coop work ledger add --files a,b [--slug S] "<summary>"` | Append one entry to `open.md`, stamped with the current time, and print it. Paths are repo-relative; a `\|`, a newline or a control character in any field is an error, as is a `--slug` naming no card. |
| `coop work ledger ls` | The open entries, numbered from 1, oldest first. |
| `coop work ledger close --subject S <n>...` | Move the numbered entries to `closed.md`, each followed by `  ↳ S`, and rewrite `open.md` without them. Prints the closed lines, then `finished: <slug>` for each card no entry still open carries. One bad number and nothing is written. |
| `coop work launch <slug> [--agent claude\|codex]` | Start a session on the card's next step, exactly as the board's `enter` does ([Launching from a card](#launching-from-a-card)), and print its name. `--agent` names the provider; without it, Claude, or Codex when that is the only one installed, and naming one that is not on `PATH` is an error, not a fallback. Refused, `coop work: <slug> is running in <session>`, while any session in this repo is open on the card, whatever its status or step, except a session that is idle and marked finished (`coop work finished`): the session says its skill ran to the end, which plain idle never proves (a brainstorm writes `spec.md` before you approve it, and an idle sdd may be a question asked in chat), so any other card with a session open advances in that session or after you close it. Also refused for a waiting, parked, review or done card — the board's "launch anyway?" has no CLI form — and, `coop work: <slug> overlaps <other slug>: <path>`, when the plan an sdd launch would run declares a file in its `**Files:**` blocks that another run's manifest holds; a plan with no such blocks is checked against nothing. It finds the tmux server the way `coop hook` does, by the socket named in `$TMUX` (`coop` outside tmux). Nothing is written — plugin, settings — until every refusal check has passed, so a refused launch writes nothing. |
| `coop work sessions` | One line per session of this repo on coop's socket (its start directory is in this repo; sessions in other repos and hubs are left out): name, card slug (`-` for none), step the session was launched for (`brainstorm`, `plan`, `sdd`; `-` for none), `busy`, `waiting` or `idle`, and age (`12m`, `3h`), tab-separated. `done` reads `idle` — nothing is running either way — and nothing here marks a session seen or writes anything. |
| `coop work status` | The round with every card classified, read fresh: a `round` line (limit, in flight, free), one numbered line per round entry (disposition, slug, approved step, stage with progress, its session's name, status and age, `after <slug>` for a blocked card), `unreadable` for a `round.md` line it could not parse, `session` for this repo's sessions on no round card, and `offer` for open specced or planned cards outside the round that are neither waiting nor parked. Dispositions: `running` and `stopped` hold a slot; `plan-review`, `review`, `done`, `finished`, `ready`, `blocked`, `parked` and `missing` do not. No `round.md` prints `no round`. A round line that names a provider (see [Codex](#codex)) shows it after the step. Takes no operands, launches nothing, writes nothing and does not create `.coop/commander/`. |
| `coop work watch [--timeout D]` | Block, polling once a second, classifying the round as `status` does, and exit 0 only when a slot is free and a round card stopped holding a slot, became `ready`, or the limit was raised. It prints one line per trigger: `<disposition> <slug>`, or `limit <old> <new>`. A session going idle on you or resuming, a conversation in a plan session (`plan-review` and back), and anything outside the round wake nothing. After `D` (default `4h`: the heartbeat is what recovers a lost watch, so a short timeout would only be a second idle wake) it prints `timeout`; with no `round.md` it prints `no round` and exits at once. Only this repo's sessions are watched. One watch runs per repo: it creates `.coop/commander/` as `round` does and holds a lock file in it for its lifetime, and a second one prints `running` and exits 0 at once. |
| `coop work round` | Create the self-ignoring `.coop/commander/` if needed (with its `.gitignore`, and a `commander/` line in `.coop/.dockerignore`); print it. |
| `coop work approve <slug>` | Record that you approved the card's plan — `/coop:plan` runs it on your yes, just before `coop work finished`. It writes an empty `approved` file in the card's `run/`, so it is machine-local like the run it releases, and it lapses if `plan.md` is edited afterwards. Refused for a card that is not planned. The commander reads it as the release for `/coop:sdd` once the plan's session is gone. |
| `coop work finished` | Mark the session it runs in as finished — the last step of `/coop:sdd`, `/coop:tdd`, an approved `/coop:plan`, and a `/coop:brainstorm` that ends without handing off. The session list draws that row as a faint `⊘` (a working or waiting status still shows instead) and counts it in the header, and the board's `●` beside a card becomes `⊘` once every session on it is finished: a session there is nothing left to do in, ready to close. It marks only its own pane (`$TMUX_PANE`; an error outside tmux), needs no repo and writes nothing in the store. Typing into the session again, or resuming or clearing it, takes the mark off. |

Flags go before or after the text, either way round. Errors are one line on
stderr and exit 1; usage mistakes exit 2.

`ls` output looks like this:

```
review        2026-11-28-gh-shim  shim gh with the host's auth
inbox         2026-12-01-footer-stale  Footer goes stale after resize
inbox         2026-12-01-third  third  [from 2026-12-01-footer-stale]
waiting       2026-12-01-revisit-gh-shim  revisit gh shim  [after 2026-12-01-footer-stale]
```

The title is the first line of the task text. `--json` prints the same cards,
in the same order, with their stage, directory and headers.

The skills never build a card path themselves — they ask `coop work path`,
`run` or `ledger` and use what comes back. That is what makes the CLI the
single owner of the layout: if it ever moves, the skills don't change.

## The skills

| Skill | Reads | Writes | Hands off to |
|---|---|---|---|
| `/coop:brainstorm [slug]` | the request, the repo | a card (`coop work add`), `spec.md` for a project | `/coop:plan` or, after a yes, `/coop:tdd` |
| `/coop:plan <slug>` | `spec.md` | `plan.md` | `/coop:sdd` |
| `/coop:sdd <slug>` | `plan.md` | the code; `run/`; a ledger entry; the follow-up cards you pick | you, for review |
| `/coop:tdd [slug]` | the request | the code; a ledger entry | you |
| `/coop:debug` | the failure, the code | the follow-up cards you pick, for problems found on the way | `/coop:tdd` for the fix (inside an `sdd` run, the implementer fixes it), or `/coop:brainstorm` when the cause needs a design change |
| `/coop:ledger [write \| close]` | `ledger/open.md` | `COMMIT_MSG`; `done.md` for finished cards | you, for the commit |
| `/coop:commander` | the board, `coop work sessions`, `claims` | `commander/round.md`, only when you approve or edit a round | new sessions, through `coop work launch` |

None of them runs a git write command, creates a worktree or a branch. You do
all git.

### A small change

1. `/coop:brainstorm` finds out what you want, lays out the approaches, and
   files a card (inbox) once the topic is clear — or adopts the card you
   started it from.
2. The short design stays in the conversation: no `spec.md`, no plan. It
   **asks before implementing**, and only on a yes hands to `/coop:tdd`.
3. `/coop:tdd` does the work in that session, test first, and appends a
   ledger entry tagged with the card's slug.
4. `/coop:ledger close` drafts the commit message and marks the card done.

Nothing on this path writes a spec, a plan or a `run/`, so the card sits in
inbox until `/coop:tdd`'s ledger entry lands; from then it reads as review —
an entry in `.coop/ledger/open.md` whose fourth field is the card's slug is
the evidence — until the close marks it done. `/coop:tdd` also works by
name for a fix that never went through a brainstorm; its ledger entry then
carries no slug.

### A bug

`/coop:debug` triggers on its own when a session hits a bug or a failing
test, and works by name too. It finds the root cause before anything is
changed — reproduce, compare against working code, one hypothesis at a
time — and then hands the fix to `/coop:tdd`, whose first failing test is
the reproduction and whose ledger entry gets the fix into the next commit.
It asks before editing unless you already asked for the fix. Unrelated
problems it trips over are never drive-by edits: it lists them with a
`card` or `skip` recommendation and files (`coop work add`) only the ones
you pick. Inside a `/coop:sdd` run the implementer debugs the same
way but fixes within its own files and leaves the ledger to the run.

### A project

1. `/coop:brainstorm` → the card plus a `spec.md` (**specced**), after a
   builder check: a fresh subagent reads the spec as the person who has to
   build from it, and you answer only what it could not settle.
2. `/coop:plan <slug>` → `plan.md` (**planned**). Every task declares
   `Files:` (exact paths) and `Covering tests:` (one command) — the contract
   `/coop:sdd` runs on.
3. `/coop:sdd <slug>` → writes `run/run.md` with the run's manifest
   (**implementing**), snapshots the before-state into `run/base/`, runs a
   fresh subagent per task gated on its covering tests, and one review over
   the whole run at the end. Finishing deletes `run.md` (**review**), appends
   one ledger entry, and lists the review findings it chose not to fix as
   numbered follow-up candidates, grouped by what would be picked up
   together rather than one per finding, each with a `card`,
   `note <slug>` (add to that inbox card) or `skip` recommendation. It
   files only the ones you pick (`coop work add --from <slug>`, then
   `coop work note` per finding); the list is also kept at the end of
   `run/progress.md` in case you answer later.
4. You review — `run/review.md` and `run/base/` are left on disk for exactly
   that — and `/coop:ledger close` marks the card done.

Anything agreed as "later" during a brainstorm is put to you the same way
before the skill ends, and the ones you pick are filed with `--from`.

### Claims

Before it starts, `/coop:sdd` runs `coop work claims` and stops if another
card's run has declared any of the same files. A finished run deletes its
`run.md`, so a claim that is still there is either live or abandoned, and
only you can say which — the skill asks rather than clearing it.

### The commander

`/coop:commander` is for when you are the bottleneck between steps: a
session finished and nobody noticed, or nobody remembered which card came
next. Run it in a session of its own. It reads the board, `coop work
sessions` and `claims`, and proposes a **round** — an ordered list of
cards, the step each gets, and how many may be in flight at once (default
3, because every run shares one working tree). Specced and planned cards
are eligible by default; an inbox card only if you put it in, since its
brainstorm opens a session that waits on you. Waiting and parked cards
never are. Nothing starts until you approve. The round is then written to
`round.md` in the directory `coop work round` prints, so it survives
compaction; it is rewritten only when you approve or edit a round. Which
card is at which step is never stored — every wake reads `coop work
status`, which works it out again from the cards' stages and the sessions
tagged with them.

A round line is `<slug> <step>`, and may end with a third word, `claude` or
`codex`, to run that step on that provider; without one the commander uses
the default (Claude unless you say otherwise).

From then on it fills free slots in order with `coop work launch`, skipping
a card whose plan names a file another run has claimed. It wakes on
`coop work watch`, run in the background; every wake — the watch's or the
`/loop 30m` heartbeat's — **arms the watch first**, then reads `coop work status`,
then launches, so nothing that changes while it works is missed. A heartbeat
that finds the watch still running stops there and says nothing: the watch
would have woken it had anything changed, so sessions stopped on you are
listed in the next real wake, not every half hour. Only one
watch runs per repo; arming one while another is live just prints
`running`. Each wake ends with a
short report — finished, in flight, **your turn**, next — or one line when
nothing changed.

- **Plans are reviewed where they were written.** When a plan run finishes
  the report says "your turn: review plan in `<session>`". You review it
  there and approve it there; the session records the approval on the card
  (`coop work approve`) and marks itself finished, the card turns `ready`, and the commander starts `/coop:sdd` in a session of its
  own. It never starts sdd on a plan you have not approved, and `coop work
  launch` refuses a second session on any card whose session is not idle
  and finished. A plan awaiting your review holds no slot, so a slow review
  leaves no capacity idle.
- Closing an approved plan's session before the commander has started the
  run (every slot was taken) is fine: the approval is on the card, so it
  still reads `ready`. A plan whose session ended *without* your approval
  reads `plan-review` with no session, and the report asks you to change
  its step in `round.md` to `sdd`.
- Typing into a finished session in the same moment the commander launches
  on its card gives that card two sessions; the board's `enter` and a
  launch racing is the same shape.
- A card already **planned** when you put it in a round counts as reviewed:
  the commander starts sdd on it in a fresh session.
- A **brainstorm** session carries its card on to the plan itself once you
  approve the design; the commander never starts a plan session beside it
  while that session is open and not finished.
  Idle at inbox or specced it is waiting on you and holds its slot; idle
  at planned it is a plan awaiting review, as above; one that ends "leave
  it for later" reads `finished`, and the report asks you to close it or
  drop the card. A specced card whose brainstorm session you closed is
  picked up for plan like any other. One
  that turns into a small change runs `/coop:tdd` with no
  `run.md`, so `claims` cannot see it; it holds its slot until review and
  the report flags it as touching unknown files.
- `coop work launch` itself refuses a run whose plan overlaps another
  run's files, so the commander reads no plan. A `ready` card refused for
  an overlap with a run outside the round is not woken for when that run
  finishes; it is tried again at the next wake.
- A worker that goes idle or waiting before its step is done has stopped on
  you, and is listed under your turn with its session name.
- A launch refused because a session is open on the card is reported as
  "your turn: <card> has a session open (<session>)", and the card is
  skipped that wake; the commander never works around it.

It never types into another session, answers a worker's question, closes a
session, runs git, or runs `coop work done`, `rm` or `park`. Reviews,
ledger closes and commits stay yours.

**Refill.** A round usually runs out of cards to launch while something is
still in flight — two quick cards finish beside one long one. As soon as a
slot is free and nothing in the round can be launched, the report ends by
offering the eligible cards that are not in the round yet, each with its
step: `2 slots free, round has nothing to launch — add <slug> (sdd)?`.
Nothing launches on the offer. Your yes, or your own pick, adds them to
`round.md` and they start on the next wake; adding a planned card is its
approval for sdd, as it is when a round starts. It asks again only when the
cards it would offer change, and with every slot free the offer is simply
the next round.

### The ledger and `done`

The skills never edit the ledger's files: `/coop:tdd`, `/coop:sdd` and
`/coop:ledger write` add entries with `coop work ledger add`, and
`/coop:ledger close` moves them with `coop work ledger close`. Both take an
exclusive lock on `.coop/ledger/.lock`, and close writes `closed.md` before it
swaps a rewritten `open.md` into place, so an entry another session adds
mid-close survives and a crash leaves an entry in both files rather than
neither. That is the reason the verbs exist: a hand-rolled close in shell once
truncated `open.md`. Numbers are positions in `ls`; adds only ever join the
end, so only a second close running at once can renumber the list, and the
skill re-reads `ls` immediately before closing and checks what was printed.

`/coop:ledger close` marks a card done only when **no entry still open in the
ledger carries its slug**: a run's entry closing while a later review-fix entry
for the same card stays open leaves the card in review. A card `coop work ls`
still shows as **implementing** is never marked done — the skill names it to
you instead. The close verb reports which cards it finished; for those it
runs one `coop work done` with all of them, the commit subject as the reason, then prints what to run — one
`git add` per finished card's directory (as `coop work path` prints it; `run/`
ignores itself, so this stages `task.md`, `spec.md`, `plan.md` and `done.md`
together), then the commit, reading `COMMIT_MSG` from the ledger directory:

```
git add <card directory>
git commit -F <ledger directory>/COMMIT_MSG
```

so the done marker goes into the same commit as the work. It runs neither.
If `coop work done` names an unknown slug it writes nothing at all; the skill
reports that slug, re-runs for the rest and carries on.

**If you abandon that commit, the cards are left falsely done** — just as the
ledger's entries are left in `closed.md`. Delete the card's `done.md` to
reopen it. That is accepted rather than guarded against: the alternative is a
skill that waits on git, and git is yours.

## Permissions

Every `coop work` verb **except `done`, `rm` and `park`** is pre-granted — one
`Bash(coop work <verb> *)` rule each — in the settings file coop injects into
the sessions it launches, so capturing a card never stops a session to ask.
The verbs that are run with no arguments at all — `ls`, `claims`, `ledger`,
`sessions`, `status`, `watch`, `round` and `finished` — also get the exact rule (`Bash(coop work ls)`), so a bare call is
covered whether or not Claude Code's matcher lets the wildcard form match zero
arguments. Checked against a live `claude` (2.1.336): the wildcard form
already matches a bare call there, so the exact rule is insurance, not a fix.
That is both the per-repo file a toolbox session gets and the
`hooks-settings.json` every other session gets: the grants need no shim behind
them, so every session coop launches has them. As with the toolbox grants,
nothing is written into your repo.

**`done` prompts, on purpose.** It hides a card and unblocks whatever waits on
it, and it is called at a ledger close, where you are present anyway. `rm`
prompts for the same reason and more: what it deletes is gone unless it was
committed. `park` prompts because it too takes a card out of every session's
view — a session that found a card inconvenient must not be able to shelve it
unasked. `unpark` only brings one back, so it is granted, and `note` only adds a
paragraph to a card `add` could have created, so it is too.

On Codex the prompt needs help. Those three only write files in the repo, so
inside Codex's sandbox they would run with no request at all. In a Codex
session they refuse there, saying to run them again with escalated
permissions, and that request is the dialog you see. It guards against a
slip, not against a session set on getting round it.

**`launch` is granted too, and that one is a decision.** Picking up the next
card unattended is the commander's whole point, so `launch` cannot stop to
ask. What bounds it is what it can run: a fixed command — plain `claude`, or plain `codex` when asked for with `--agent`, with the
next step — on a card that already exists in the repo, never a
second session on a card that has one open. `sessions` and a refused launch write nothing; `round` and
`watch` create the self-ignoring `.coop/commander/` (with its `.gitignore`,
and a `commander/` line in `.coop/.dockerignore`), and `watch` a lock file in
it. Because `launch` runs
unprompted, nothing the calling session controls may choose what it starts:
it ignores `COOP_CLAUDE_CMD`, `COOP_CODEX_CMD`, `COOP_HOOKS`, `COOP_PLUGIN`, `COOP_CONFIG`,
`COOP_SOCKET`, `HOME` and `XDG_STATE_HOME`, and resolves the plugin,
settings, toolbox state and `config.json` under your home from the password
database — a committed `env` block in a repo's `.claude/settings.json`
reaches a session's environment, and honouring any of those would let a
cloned repo pick what the next session runs. Two costs follow:

- A hub started with a non-default `-claude-cmd`, or with
  `XDG_STATE_HOME` set, is **not mirrored** by sessions `coop work launch`
  starts: they run plain `claude` (or `codex`), with plugin, settings and shims under
  `~/.local/state/coop`.
- The board's `enter` and a `coop work launch` on the same card can
  **race**: the card's tag is set just after the session is created, so two
  launches inside that window can both start one. It needs you pressing
  `enter` on the very card the commander is starting, in the same instant.

The skills run each `coop work` call as its own plain command — never inside
`$(…)` and never chained with `&&` — because a rule names a command as
written, and a call buried in a larger one is not guaranteed to match it.

Sessions you start outside coop get none of these grants (and none of the
skills, below); `coop work` still works there, it just asks. So does a session
launched with `-hooks=false`, which gets no settings file at all.

### Codex

With `codex` installed beside `claude`, any step can run on either. The skills
are the same files: coop rewrites them as it writes them out, so
`/coop:plan` becomes `$coop-plan`, linked into `~/.agents/skills`. Codex has no
plugin prefix, which is why they are `coop-<name>`. They appear in every Codex
session, including ones you start yourself, and work there with prompts.
`commander` is not among them, since it leans on Claude Code's `/loop`; the
commander runs on Claude and can start cards on Codex. `-plugin=false` skips
the links.

On the board, `enter` on a card that would start a session asks
`start with claude or codex?` when both are installed: `c`, `x`, or `enter`
for the one the `n` picker last used. Jumping to a session already open on a
card never asks. To move a half-finished card, such as an `sdd` run that
Claude left halfway, close its session, press `enter`, and pick the other;
`sdd` resumes from its progress file. coop still refuses a second session on a
card that has one open. A conversation does not move, only the card.

`coop work launch <slug> --agent codex` does the same from the CLI, and a
round line may end `codex` (see [The commander](#the-commander)).

On Codex only `coop work finished`, `sessions` and `status` are approved
without asking, by `coop hook` rather than a settings file. The verbs that
only write files in the repo run inside Codex's sandbox and need no
approval; `launch` and `watch` need out of it, so they ask. `done`, `rm` and
`park` ask as described under [Permissions](#permissions). What approval
means there is in [docs/toolbox.md](toolbox.md#codex-sessions).

## Resurfacing

Capture only helps if the cards come back. Two things bring them back: every
session is told what is open, and the hub has a board.

### The session-start note

When coop launches a session, `coop hook` answers its `SessionStart` event
with a short note: follow-ups for this repo are captured with
`coop work add "<what and why>" [--after <slug>]` and listed with
`coop work ls`, then one line per open card — `stage  slug — title`, in board
order (review, implementing, planned, specced, inbox), a waiting card marked
with what it waits on. Parked cards are left out and tallied in a last line,
`+N parked (coop work ls --all)`. It lists at most 15 cards and ends `…and N more`;
titles are flattened to one line and cut at 120 characters. The repo is the
git root of the session's working directory; outside any repo there is no
note. It is sent on **every** `SessionStart` source, `compact` included — the
failure it guards against is a session that has forgotten, 200k tokens in. It
is joined to the toolbox note when there is one, and nothing is written to
disk. Sessions you start outside coop do not get it.

### The board

`w` in the hub opens the work board; `w` again returns to the sessions. It has
two columns: every repo on the left, the selected repo's cards on the right.
The repos are those in `config.json` plus the repo of every live session. The
nav widens for it — two fifths of the window, at least 72 columns and at most
110, chosen when `w` is pressed; in a terminal too narrow to leave the preview
40 columns beside 72, it keeps its usual width and shows one column at a time,
`→` swapping to the board and `←` back. A repo name too long for its column is
cut in the middle, so `enclave-admin` and `enclave-api` stay told apart.

```
 repo          rv im pl in      REVIEW
▸coop        ●  2  1  1  3        hook-nudges
 sprocket-v2 ●  1  ·  ·  2      IMPLEMENTING
 dotfiles       ·  ·  ·  1      ● toolbox-v2                4/9
                                PLANNED
                                  arbiter-channels          7 tasks
                                INBOX
                                  footer-stale-old
                                  revisit-gh-shim      ⏳ toolbox-v2
                                PARKED
                                  sqlite-export              41d
```

- In the repo column, `●` means a session is live in that repo, and `·` is
  zero. `rv im pl in` are review, implementing, planned (specced included)
  and inbox counts. Repos with a card in review sort first, then by how much
  is open.
- On the board, cards sit under REVIEW, IMPLEMENTING, PLANNED, SPECCED and
  INBOX, then every parked card under PARKED whatever its stage (an empty
  heading is left out), shown by slug without its date.
  `●` means a live session was launched on that card.
- The right-hand text is the age (`41d`) when the card is parked, `⏳ <card>`
  when it is waiting — either beats the detail, so a blocked card never
  looks free — else the detail (`4/9`
  checkboxes from `run/progress.md` while implementing, `7 tasks` from the
  plan's `### Task` headings when planned). Where a card came from is not on
  the row — it is in the card's `task.md`, which the preview shows — so the
  slug gets the room.
- **Waiting and parked cards are listed but not counted.** The numbers in the repo
  column and in the sessions header (`5 sessions · 2 review · 3 inbox`) mean
  "things you could pick up now"; a blocked or parked card is not one.
- **The session list carries the same counts per repo**, right-aligned on
  each repo heading (`dataset-v2 … 3 inbox`), zero counts left out. A
  heading is matched to its repo through the session's directory, so a
  session started in a subdirectory still shows its repo's counts; they
  appear after the first scan, a few seconds after coop starts.
- The preview on the right shows the card: its session if one is live, else the
  first of `run/review.md` (review only), `plan.md`, `spec.md`, `task.md`,
  rendered as markdown by `coop view` and paged with `less`. Rendering needs
  nothing installed beyond `less`; a host without it gets the raw text. Hard
  line breaks inside a list item are kept as written.

The board is read from the store, not kept: it is rescanned every fifth poll
tick and immediately on opening and after an add, a done, a drop or a park.

| Focus | Key | Action |
|---|---|---|
| repos | `↑↓` `j` `k` | move; the board follows |
| repos | `→` `l` `enter` | focus the board |
| board | `↑↓` `j` `k` | move between cards |
| board | `←` `h` `esc` | back to repos |
| board | `enter` | launch or jump (below) |
| board | `D` | confirm, then mark the card done (`dismissed in coop`) |
| board | `P` | park the card, or unpark a parked one — no confirm, since the same key undoes it (`parked in coop`) |
| board | `X` | confirm, then `coop work rm` the card; if open ledger entries carry it, a second confirm names them and its yes is `--force`. An implementing card is refused without asking. |
| either | `+` | prompt for text, `coop work add` in the selected repo |
| either | `w`, or `esc` from repos | back to sessions |

Clicking selects a row in either column.

### Launching from a card

`enter` on a card does the first that applies:

| Card | What happens |
|---|---|
| has a live session | jump to that session; never a second one |
| parked | asks `<card> is parked — unpark and launch?`; `y` unparks it and goes on, anything else cancels |
| waiting | asks `<card> waits on <other> — launch anyway?`; `y` goes on, anything else cancels |
| inbox | new session running `/coop:brainstorm <slug>` |
| specced | new session running `/coop:plan <slug>` |
| planned | new session running `/coop:sdd <slug>` |
| implementing, no session | new session running `/coop:sdd <slug>` — its own resume-or-discard question takes over |
| review | nothing to launch; waiting on your commit and `/coop:ledger close` |

On a Codex session the same step starts as `$coop-<step> <slug>`; see [Codex](#codex).

The new session is named `<repo>-<card without date>`, starts in the repo
root, and is tagged with the card in a tmux pane option, `@coop_card`, which
is what the board's `●` reads, and with the step it was launched for in
`@coop_step`, which `coop work sessions` and `status` read with the session list; anyone on the socket can
write either, so the worst a forged value does is a wrong `●` or a wrong
step. Under `-plugin=false` launch still
starts the session, but it has no `/coop:*` skills, so the slash command it
opens with does nothing useful.

## What to do by hand

coop does not touch `~/.claude`. If you used superpowers or personal `sdd` /
`ledger` skills before this, these are yours to do:

- **Remove the personal skills** `~/.claude/skills/sdd` and
  `~/.claude/skills/ledger`. `/coop:sdd` and `/coop:ledger` replace them, and
  two skills answering "execute this plan" — one writing `.sdd/`, one writing
  `.coop/work/` — will split your runs between them.
- **Disable superpowers** for the sessions coop launches. Its brainstorming
  and planning skills write `docs/superpowers/`, commit, and trigger on the
  same requests the `/coop:*` ones do. coop does not switch it off for you;
  disabling it with `/plugin` applies to every session, not only coop's.
- **Update any global instruction that names `.sdd/`** (or `.ledger/`, or a
  personal skill by name), for example in `~/.claude/CLAUDE.md`, to point at
  `/coop:sdd`, `/coop:ledger` and `.coop/work/` instead.

Existing `docs/superpowers/`, `.sdd/` and `.ledger/` directories are left as
they are. Nothing migrates them; they are history.

**Sessions started outside coop get no `/coop:*` skills.** The plugin is
handed to each session with `--plugin-dir` when coop launches it, exactly like
`/coop:init`, so a `claude` you start yourself does not see it. `-plugin=false`
(`COOP_PLUGIN=0`) turns all eight off for coop's sessions too.

## Credits

`/coop:brainstorm`, `/coop:plan`, `/coop:tdd` and `/coop:debug` are derived
from [superpowers](https://github.com/obra/superpowers) 7.0.2, © 2025 Jesse
Vincent, under the MIT License. The notice ships in the plugin tree
(`internal/skills/plugin/NOTICE`).
