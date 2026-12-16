# The work store — setup and use

The work store is a per-repo list of units of work — **cards** — kept in
`.coop/work/` beside the code. It exists because the brainstorm → spec → plan
→ implement → commit flow works inside one session and loses things between
sessions: "pick this up after X lands", a review finding nobody fixed, scope
agreed as "later". Those used to end up in a `review.md`, a memory note, or
nowhere. Now they are a card, and one command shows them all.

Six skills in the plugin coop already injects — `/coop:brainstorm`,
`/coop:plan`, `/coop:tdd`, `/coop:sdd`, `/coop:debug` and `/coop:ledger` — run
the flow over the store, a seventh, `/coop:work`, shows which card to pick up
next and starts it in the session it runs in, and one small CLI, `coop work`,
is the only thing that knows its layout.

## The store

```
.coop/
  .dockerignore            gains work/ and ledger/ on first use
  work/<slug>/
    task.md                what and why; optional from:/after:/priority:/title: header lines
    spec.md                the design (a project has one; a small change doesn't)
    plan.md                the implementation plan
    done.md                date, then the commit subject or a dismissal reason
    parked.md              date, then why it was put off
    run/                   self-ignoring: run.md progress.md base/ review.md
  ledger/                  self-ignoring: open.md closed.md COMMIT_MSG
```

A slug is the date plus up to five words of the topic — of the short title,
when the card is created with one: `2026-12-01-footer-goes-stale-old`. A
second card with the same topic on the same day gets `-2`, a third `-3` —
capturing never fails on a collision.

**Committed:** `task.md`, `spec.md`, `plan.md`, `done.md`, `parked.md`. **Ignored:** each
card's `run/` and the whole `ledger/`, by a `.gitignore` containing `*` that
`coop work` drops into each directory when it creates it (a `.gitignore` you
have edited is left alone). The split follows what each file means in another
checkout. "Implementing" and "needs review" describe *this* working tree and
are false in any other, so they stay here. "Done" has to travel, or a second
checkout shows finished work as still planned; so does "parked", a decision
about the work rather than about this tree.

`.coop/` is also the toolbox overlay's docker build context, so coop appends
`work/` and `ledger/` to `.coop/.dockerignore` — line by line, keeping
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
nothing is written. Task text that itself begins `after:`, `from:`,
`priority:` or `title:` is kept as text: `coop work add` writes it below an
empty header, so it is the card's description rather than a header.

### Priority

A card's level is `high`, `normal` or `low`. `normal` is the default and is
stored as nothing at all; the other two are a `priority: high` or
`priority: low` line in `task.md`'s header, so the level is committed and
travels with the card. Any other value there is ignored. Most cards never
need one: it exists so that you can say "this first" about a card the
derived order would put later.

`coop work priority <slug> high|normal|low` sets it, rewriting the header and
nothing else in the file; `normal` removes the line. It works at any stage
but done. On the board, `p` cycles the selected card normal → high → low →
normal. It is **yours to set**: the verb is not granted, so a session asks
before running it, and `coop work add` has no flag for it (see
[Permissions](#permissions)). Follow-ups a skill files arrive at `normal`.

The level changes order within a stage, never across stages: the board,
`coop work ls` and the session-start note put high before normal before low
inside each stage group, then go on as before. Repo order and the counts do
not change. `coop work next` is the one view that ranks by level first, since
it is choosing what to start (see [Picking up a card](#picking-up-a-card)).

One granted verb does move a card in `next`: within a level, a card others wait
on ranks first, so a session running `coop work add --after <slug>` can put the
named card ahead of the others at its own level. It cannot lift a card across a
level, which is why `priority` is the verb that prompts.

### Short titles

A slug is made from whatever was typed at capture, so a board of slugs reads
`risks-single-tree-outside-last`. A card can carry a short title instead: a
`title: <text>` line in `task.md`'s header, one line, at most 50 characters,
no control characters. A value that breaks those rules is refused when it is
written and ignored when it is read. It is separate from the task text's first
line, which stays the card's description.

- `coop work add "<what and why>" --title "<short title>"` sets it at capture,
  and builds the slug from the title rather than the text when `--slug` is
  not given.
- `coop work title <slug> "<short title>"` sets or replaces it on an existing
  card, rewriting only the header.
- On the board, `t` opens a prompt holding the card's current title.

Where there is one, the board shows it in place of the slug, `coop work ls`
prints it before the description, the session-start note leads the card's
line with it (slug in brackets), and `coop work next` prints it as a field of
its own. Older cards have none and show as they always did; nothing migrates.
Every skill that files a card passes `--title`.

The header is always rewritten in the order `from:`, `after:`, `priority:`,
`title:`, so an older `coop` that knows only the first two still reads them.

## `coop work`

Run from anywhere in the repo: the repo is the nearest directory at or above
the working directory holding a `.git` entry (a file counts, as in a linked
checkout). Outside any repo it says so and creates nothing.

| Command | What it does |
|---|---|
| `coop work add "<text>" [--after S] [--from S] [--title T] [--slug T]` | Create a card with `text` as its `task.md`; prints the slug. `--title` is the card's [short title](#short-titles), and the slug is built from it when `--slug` is not given; an invalid one is an error and nothing is written. `--slug` is a topic to build the slug from (`gh shim` → `<today>-gh-shim`), for when the text is too long to make a good one; one already dated (`2026-11-28-gh-shim`) is used as given, with the usual `-2` suffix on a collision. A `--slug` that is empty, contains `/`, `\` or `..`, or starts with `.` is an error and nothing is written. |
| `coop work ls [--json] [--all]` | The board: review, implementing, planned, specced, inbox, each ordered high, normal, low, then waiting cards last, then by slug. A card that is not `normal` ends `[high]` or `[low]`. Parked and done cards only with `--all`, parked ones after the rest and ending `[parked since <date>]`, done ones last. |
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
| `coop work next` | The cards free to pick up in this repo, ranked, then what was left out and why — see [Picking up a card](#picking-up-a-card) for the rules. Tab-separated lines: `card`, slug, stage (with the board's detail, `planned 7 tasks`), level, the step taking it would start (`brainstorm`, `plan`, `sdd`), short title (`-` for none) and the task text's first line, one per offered card in rank order; `skip`, slug and reason (`session <name>`, `after <slug>`, `overlaps <slug>: <path>`) for each card left out for a reason you can act on; `review` and `parked` with a count, each only when non-zero; and `note` with `sessions not checked: tmux unreachable` when it cannot reach coop's tmux, in which case it lists the cards from the store alone. The calling session never counts as being on a card. Writes nothing. |
| `coop work take <slug>` | Mark the session it runs in as working on the card: set `@coop_card` and `@coop_step` on its own pane (`$TMUX_PANE`) and clear its finished mark, then print the step. A pane already on the card succeeds whatever the card's stage — say a session the board's `enter` started on a waiting card — and only has its `@coop_step` updated when the card's step changed, as for a session that went from plan to sdd in place; for a card in review or done it writes nothing, prints no step and says so on stderr (`coop work: <slug> is in review: no step left to run`), still exiting 0. One on another card is moved to this one. Otherwise refused, writing nothing, for a card that does not exist, is done, in review, parked or waiting; `coop work: <slug> is running in <session>` while another session in this repo is on it (unless that session is idle and finished); `coop work: <slug> overlaps <other>: <path>` when it would start sdd on a plan touching a file another card holds; when the session's own start directory is in a different repo from the one you ran it in; and `coop work: this session was not started by coop` without a coop pane. Two takes run one at a time, through a lock file in `~/.local/state/coop`, so two sessions taking one card at once cannot both win; nothing is written in the repo. |
| `coop work priority <slug> high\|normal\|low` | Set the card's [priority](#priority). Refused for a done card. Prompts; see [Permissions](#permissions). |
| `coop work title <slug> "<title>"` | Set or replace the card's [short title](#short-titles). An empty, over-long or multi-line title is an error. |
| `coop work finished` | Mark the session it runs in as finished — the last step of `/coop:sdd`, `/coop:tdd`, a `/coop:plan` whose approved plan you chose not to run in that session, and a `/coop:brainstorm` that ends without handing off. The session list draws that row as a faint `⊘` (a working or waiting status still shows instead) and counts it in the header, and the board's `●` beside a card becomes `⊘` once every session on it is finished: a session there is nothing left to do in, ready to close. It marks only its own pane (`$TMUX_PANE`; an error outside tmux), needs no repo and writes nothing in the store. Typing into the session again, resuming or clearing it, or taking a card it was not on with `coop work take`, takes the mark off. |

Flags go before or after the text, either way round. Errors are one line on
stderr and exit 1; usage mistakes exit 2.

`ls` output looks like this:

```
review        2026-11-28-gh-shim  shim gh with the host's auth
inbox         2026-12-01-footer-goes-stale  Footer goes stale — The footer keeps the old size after a resize  [high]
inbox         2026-12-01-third  third  [from 2026-12-01-footer-goes-stale]
waiting       2026-12-01-revisit-gh-shim  revisit gh shim  [after 2026-12-01-footer-goes-stale]
```

After the slug comes the card's short title and a dash, when it has one, then
the first line of the task text. `--json` prints the same cards, in the same
order, with their stage, directory and headers (`name` is the short title,
`title` the task text's first line).

The skills never build a card path themselves — they ask `coop work path`,
`run` or `ledger` and use what comes back. That is what makes the CLI the
single owner of the layout: if it ever moves, the skills don't change.

## The skills

| Skill | Reads | Writes | Hands off to |
|---|---|---|---|
| `/coop:brainstorm [slug]` | the request, the repo | a card (`coop work add`), `spec.md` for a project | `/coop:plan` or, after a yes, `/coop:tdd` |
| `/coop:plan <slug>` | `spec.md` | `plan.md` | `/coop:sdd`, in the same session if you say so at approval |
| `/coop:sdd <slug>` | `plan.md` | the code; `run/`; a ledger entry; the follow-up cards you pick | you, for review |
| `/coop:tdd [slug]` | the request | the code; a ledger entry | you |
| `/coop:debug` | the failure, the code | the follow-up cards you pick, for problems found on the way | `/coop:tdd` for the fix (inside an `sdd` run, the implementer fixes it), or `/coop:brainstorm` when the cause needs a design change |
| `/coop:ledger [write \| close]` | `ledger/open.md` | `COMMIT_MSG`; `done.md` for finished cards | you, for the commit |
| `/coop:work [slug]` | `coop work next` | nothing; it tags its own session with `coop work take` | the card's step skill, in the same session |

None of them runs a git write command, creates a worktree or a branch. You do
all git.

**The step skills tag their own session.** `/coop:brainstorm`, `/coop:plan`,
`/coop:sdd` and `/coop:tdd` each run `coop work take <slug>` as soon as they
know their card — at the start when given a slug, and for a brainstorm that
files its card, right after `coop work add` — so a session you pointed at a
card by typing `/coop:sdd <slug>` shows on the board as on it, exactly as one
that got there through `/coop:work` or the board's `enter`. `/coop:tdd` with no
card runs nothing. When the take is refused because another session holds the
card or its files, the skill stops and tells you rather than working beside
it; outside a coop session it says the card will not show as taken and
carries on. On any other refusal — the card is waiting, in review, parked or
done, or the session is in another repo — it tells you what `take` said and
asks whether to carry on, the card just not showing as taken if you say yes.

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
   `/coop:sdd` runs on. Once you say the plan captures what you want, it
   asks whether to run it now, in this session: on a yes it goes straight
   into `/coop:sdd`, on a no it marks the session finished and the card
   comes up, planned, in the next `/coop:work`.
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

### Picking up a card

`/coop:work` answers "what should I work on next" and starts it. Run it in an
ordinary session: it runs `coop work next`, shows at most the first five cards
it offers, numbered, each with its short title (or slug), stage, level when not
`normal`, the step it would get, and a line on what the card is, then what was
left out and why and how many cards are in review or parked. It recommends
the first and **always asks** which to take, even with one card. On your pick
it runs `coop work take <slug>` and invokes the card's step skill —
`/coop:brainstorm`, `/coop:plan` or `/coop:sdd` — **in the same session**, and
that skill owns the session from there. `/coop:work <slug>` skips the list and
takes that card. Working several cards at once is several sessions, each
running `/coop:work`; it never starts a session, never types into another,
never runs git, and never runs `done`, `rm`, `park` or `priority`.

Which cards are offered, and in what order, is decided by `coop work next`,
not by the skill. A card is offered when all of these hold:

- its stage is inbox, specced, planned or implementing — review is waiting on
  you, done is done;
- it is neither parked nor waiting;
- no other session in this repo is on it, except one that is idle and marked
  finished, which has nothing left to do there. Plain idle does not count: a
  brainstorm writes `spec.md` before you approve it, and an sdd that asked
  you something in chat reads idle too. A session counts as in this repo by
  its start directory's git root;
- when its step would be `sdd`, its plan's declared files (the `**Files:**`
  blocks) overlap no file another card holds. A card holds the files in its
  live run manifest (`coop work claims`), and also, while a session is on it
  for `sdd` and its run has not written a manifest yet, the files its plan
  declares — that covers the moment between a take and `/coop:sdd` writing
  `run.md`, when a second session would otherwise be offered an overlapping
  card. Two free planned cards that overlap each other are both offered;
  taking one makes the other drop out. A card's own leftover `run.md` is no
  overlap.

A planned card is offered for `sdd` whether or not anyone approved its plan in
its own session: your yes at the moment of taking is the approval. An
implementing card with no session is a run that was interrupted; it is offered
like any other, and `/coop:sdd` asks whether to resume or discard it.

Offers are ranked, first difference wins: level (high, normal, low); then a
card some other open, unparked card waits on (`after:`) before one nothing
waits on; then furthest along first (implementing, planned, specced, inbox);
then oldest, by slug. The session that runs `next` or `take` never counts as
being on a card, so asking what to do next from a session still on its last
card does not hide it.

Two accepted gaps:

- The board's `enter` and a `take` on the same card can **race**: `enter`
  tags its new session just after creating it, so a take inside that window
  can succeed beside it and the card gets two sessions. It needs you pressing
  `enter` on the very card another session is taking, in the same instant.
  Two takes cannot race each other; they run one at a time.
- A repo reached by **two spellings** of its path (a symlink and its target)
  counts as two repos. A session started under one is not seen as on the card
  by a `next` or `take` run under the other, so the card can be offered and
  taken twice; run from the path you start sessions in.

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

Every `coop work` verb **except `done`, `rm`, `park` and `priority`** is pre-granted — one
`Bash(coop work <verb> *)` rule each — in the settings file coop injects into
the sessions it launches, so capturing a card never stops a session to ask.
The verbs that are run with no arguments at all — `ls`, `claims`, `ledger`,
`finished` and `next` — also get the exact rule (`Bash(coop work ls)`), so a bare call is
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
paragraph to a card `add` could have created, so it is too. `priority` prompts
because ranking is your call: a session must not be able to move its own card
up the list. For the same reason `add` has no flag to set a level — `add` is
granted, so such a flag would be an unprompted way round the prompt.

`title` is granted: a title changes nothing about what gets worked or when,
and sessions need it to name the cards they file. `next` writes nothing, and
`take` writes only the calling session's own pane options and a lock file
under `~/.local/state/coop`, outside every repo; neither chooses anything
about what runs, and no `coop work` verb starts a session. The board's `enter`
is the only thing that does.

On Codex the prompt needs help. `done`, `rm`, `park` and `priority` only write files in the repo, so
inside Codex's sandbox they would run with no request at all. In a Codex
session they refuse there, saying to run them again with escalated
permissions, and that request is the dialog you see. It guards against a
slip, not against a session set on getting round it.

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
All of them are there, `$coop-work` included. `-plugin=false` skips the
links.

On the board, `enter` on a card that would start a session asks
`start with claude or codex?` when both are installed: `c`, `x`, or `enter`
for the one the `n` picker last used. Jumping to a session already open on a
card never asks. To move a half-finished card, such as an `sdd` run that
Claude left halfway, close its session, press `enter`, and pick the other;
`sdd` resumes from its progress file. coop still refuses a second session on a
card that has one open. A conversation does not move, only the card.

`$coop-work` in a Codex session takes a card in that session, as
`/coop:work` does in a Claude one; nothing starts a Codex session but the
board.

On Codex only `coop work finished`, `coop work next` and
`coop work take <slug>` (one valid slug, nothing after it) are approved
without asking, by `coop hook` rather than a settings file: they need coop's
tmux, which Codex's sandbox cannot reach, and write nothing under `.coop`. The
verbs that only write files in the repo, `title` among them, run inside
Codex's sandbox and need no approval. `done`, `rm`, `park` and `priority` ask
as described under [Permissions](#permissions). What approval
means there is in [docs/toolbox.md](toolbox.md#codex-sessions).

## Resurfacing

Capture only helps if the cards come back. Two things bring them back: every
session is told what is open, and the hub has a board.

### The session-start note

When coop launches a session, `coop hook` answers its `SessionStart` event
with a short note: follow-ups for this repo are captured with
`coop work add "<what and why>" --title "<short title>" [--after <slug>]` and
listed with `coop work ls`, then one line per open card — `stage  slug — title`,
or `stage  short title (slug) — title` for a card with a short title — in
board order (review, implementing, planned, specced, inbox, high before low
within each), a card that is not `normal` marked `[high]` or `[low]` and a
waiting card marked with what it waits on. Parked cards are left out and tallied in a last line,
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
                                 ↑Arbiter channels          7 tasks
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
  INBOX, high before normal before low within each, then every parked card
  under PARKED whatever its stage (an empty heading is left out). A card shows
  as its short title, or as its slug without the date when it has none.
  `●` means a live session is on that card: one the board launched on it, or
  one that took it with `coop work take`. The column after it is `↑` for a
  `high` card and `↓` for a `low` one, blank for `normal`.
- The right-hand text is the age (`41d`) when the card is parked, `⏳ <card>`
  when it is waiting — either beats the detail, so a blocked card never
  looks free — else the detail (`4/9`
  checkboxes from `run/progress.md` while implementing, `7 tasks` from the
  plan's `### Task` headings when planned). Where a card came from is not on
  the row — it is in the card's `task.md`, which the preview shows — so the
  title gets the room.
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
tick and immediately on opening and after an add, a done, a drop, a park, a
priority change or a title.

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
| board | `p` | cycle the card's priority normal → high → low → normal — no confirm, since the next press moves it on again |
| board | `t` | prompt for the card's short title, starting from the current one; `enter` saves, `esc` cancels |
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
`@coop_step`, which `coop work next` and `take` read with the session list —
the same two tags `coop work take` sets on a session of yours; anyone on the socket can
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
