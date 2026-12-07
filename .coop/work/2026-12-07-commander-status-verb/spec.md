# Commander status verb and a slot-driven watch

## Intent

The commander costs a model turn over a growing context every time it
wakes, and most of what it does in a wake needs no judgement. Each wake it
runs `coop work round`, reads `round.md`, runs `coop work ls`, `coop work
sessions` and `coop work claims`, then works through about sixty lines of
prose in its `SKILL.md` (Wake step 4) to decide, per round card, whether it
is running, stopped on the human, awaiting a plan review, launchable, and
whether it holds a slot. That table is a deterministic lookup. It also wakes
far more often than it can act: `coop work watch` exits on every session
that goes idle, so a brainstorm or plan session the human is talking to
costs one commander wake per exchange, each concluding "still your turn".

Two changes:

1. The table moves into Go. One verb, `coop work status`, prints the round
   with every card already classified and the free-slot count.
2. `coop work watch` runs the same classification each tick and exits only
   when a slot frees or something becomes launchable into a free slot.

## Goals

- A wake needs one read (`coop work status`) where it needed five calls.
- The classification rules are unit-tested Go, not prose.
- The commander is not woken by a session stopping on the human or
  resuming, by a conversation in a plan or brainstorm session, or by
  anything outside the round.
- `SKILL.md` shrinks: Wake step 4 becomes a short glossary of what each
  disposition means for the report.

## Non-goals

- The file-overlap check before an sdd launch stays with the model
  (`coop work claims`, `coop work path`, reading `plan.md`). A run deletes
  its `run.md` as its card reaches review, which frees a slot, so an overlap
  clearing always coincides with a wake the watch gives anyway.
- `coop work launch` changes in one respect only (see "The finished
  mark"); its other refusals stand.
- The board's `enter` still jumps to any live session on the card,
  finished or not.
- No change to the heartbeat, the watch's default timeout or the
  one-watch-per-repo lock.
- `coop work sessions`, `ls` and `claims` stay as they are; Start still
  uses them to propose a first round.

## Anti-goals

- No writer verb for `round.md`. The model writes it when the human
  approves or edits a round, as now; Go only reads it.
- `status` and `watch` launch nothing, send no keystroke, write no done
  mark (status comes from `StatusFor`, never `DoneTracker`) and store
  nothing between runs.
- The watch must not wake once per exchange for any conversation between
  the human and a session, whatever step that session is on.

## Constraints

- `fleet` stays pure enough to test with `fakeTmux` and a temp store; no
  real tmux in unit tests, fixture names and paths generic.
- "This repo's session" keeps its meaning: a non-hub pane whose session
  path's repo root equals the repo, compared as strings.
- The watch polls once a second, so a tick may cost what it costs now —
  one `list-panes`, one `work.List` — plus reading `round.md`. No per-pane
  tmux call.
- `status` is called from inside sessions: it is dispatched like the other
  `coop work` verbs, runs on the host, and is granted in the injected
  settings (`work.Grants()` and `work.BareGrants()`), never prompted.

## Approaches

**Chosen: one pure classification in `internal/fleet`, two consumers.**
`status` prints it; `watch` computes it every tick and compares.

Considered and dropped:

- *The watch prints the full status when it exits.* Saves the `status`
  call, but the commander arms the next watch before it reads so that
  nothing changing in between is lost; a status printed by the old watch
  predates the new watch's baseline, so a slot freed in that gap would be
  in neither. The read has to come after arming, so the verb is needed
  regardless.
- *A combined dump verb with no classification.* Saves the round trips and
  leaves the table in prose, which is where the rules have already been
  wrong once (the brainstorm takeover, 2026-12-04).
- *A model-free dispatcher that launches from `round.md` itself.* Turns the
  watch from a read into the thing that starts sessions; out of proportion
  to what is left to save once the two changes above are in.

## Design

### Reading the round

`round.md` lives in the directory `coop work round` prints and is written
by the model:

```
limit: 3
1. <slug> sdd
2. <slug> plan
3. <slug> brainstorm
```

Parse leniently: a `limit: N` line (default 3 when absent or not a positive
integer); every other non-blank line is an entry — optional leading number
or bullet, a slug, then a step that is one of `brainstorm`, `plan`, `sdd`.
A line that is not an entry is kept and reported by `status` as unreadable,
never an error. A slug that fails `work.ValidSlug` makes the line
unreadable; a valid slug naming no card is an entry with disposition
`missing`. Order is file order. A slug listed twice counts once, at its
first position.

No `round.md` at all is "no round", distinct from an empty one.

### The session's step

`@coop_step` joins `paneFormat` and `hub.Pane` gains `Step`, validated on
read to the three known steps (anything else reads as none), so `fleet`
gets it from the `list-panes` it already runs. `Sessions` stops making a
`PaneOption` call per tagged pane, and `Snap`'s reason for skipping the step
goes away. (My call; the alternative, caching the step per pane inside the
watch, keeps a per-pane call and a second code path.)

### Dispositions

Each round entry gets exactly one disposition from: the entry's approved
step, the card (stage, waiting, parked), and the card's session — a non-hub
pane of this repo tagged with the slug. With several such panes, a busy or
waiting one is used in preference to an idle one. "Active" below means the
session's status is busy or waiting; "idle" means idle.

| Disposition | Holds a slot | Meaning for the commander |
|---|---|---|
| `running` | yes | a step is in flight |
| `stopped` | yes | its session is idle before its step's stage was reached: waiting on the human |
| `plan-review` | no | a plan is written and is the human's to review and start |
| `review` | no | the run is finished: the human reviews, then `/coop:ledger close` |
| `done` | no | finished |
| `finished` | no | its session ran its skill to the end without taking the card further (a brainstorm left for later): the human's to close, or to drop from the round |
| `ready` | no | can be launched now |
| `blocked` | no | waiting on its `after:` card |
| `parked` | no | parked |
| `missing` | no | the slug names no card |

Rules, first match wins:

1. No such card → `missing`.
2. Stage done → `done`. Stage review → `review`. (Whatever sessions exist.)
3. Parked → `parked`.
4. The card has a session:
   - session active → `running`;
   - session idle and marked finished (`@coop_finished`), card planned,
     and the session's step is `plan` or `brainstorm` → `ready`: the human
     approved the plan there, and the run starts in a session of its own;
   - session idle and marked finished otherwise → `finished`;
   - session idle, card planned, and the session's step is `plan` or
     `brainstorm` → `plan-review`;
   - session idle otherwise → `stopped`. This covers a brainstorm idle at
     inbox or specced, a plan session idle at specced, and an sdd session
     idle at planned or implementing (it asked its question in chat, which
     reads idle).
5. The card has no session:
   - waiting on an `after:` card → `blocked`;
   - planned and the entry's step is `plan` or `brainstorm` →
     `plan-review` (the plan the round launched is written and its session
     has ended with no approval left to read; the commander never starts
     sdd on a plan the human has not approved, so here they release it by
     changing the entry's step to `sdd`);
   - inbox, specced, planned (entry step `sdd`) or implementing → `ready`.
     An implementing card with no session is an interrupted run; launching
     it lets `/coop:sdd` ask the human to resume or discard, and it is in
     the round only because the human put it there.

The current skill says two things about a planned card with no session
whose round step was `brainstorm` — "an ordinary round card again" and
"never start sdd on a plan the round launched". Rule 5 takes the second.

### The finished mark

`@coop_finished` is set by a session itself as the last step of a skill
that ran to its end — for `/coop:plan`, once the human approves the plan —
and cleared when the human types into that session again. It is the proof
that a step finished which plain idle never was, and it is already on
`hub.Pane` (`Finished`).

- **Classification** uses it as rule 4 says: an approved plan makes its
  card `ready` for sdd in a fresh session, with no round edit and nothing
  for the human to type. A session that is active is never treated as
  finished, whatever the mark says.
- **`coop work launch`** stops refusing for a carrier that is idle and
  marked finished; any other carrier still refuses with a `BusyError`,
  exactly as now. This is the one change to launch.
- **Known gap, fails safe:** the approval lives on the plan session's
  pane. If the human closes that session before the commander has started
  the run (every slot was taken at the time), nothing records the approval
  and the card reads `plan-review` under rule 5 — the report asks them to
  change its step to `sdd`. Not closed here; a durable approval would be a
  stored status, which the store does not have.
- **Known race:** the human typing into a finished session in the same
  moment the commander launches on its card gives that card two sessions.
  Documented, like the `enter`-and-launch race beside it.

In flight is the number of round entries holding a slot. Free is
`limit − in flight`, floored at zero. Sessions of this repo that carry no
round card are listed by `status` and counted nowhere.

### `coop work status`

Prints, in this order, in a line-oriented form the model can read without
instructions beyond a short legend in the skill:

- a header with limit, in flight and free;
- one line per round entry, in round order: position, disposition, slug,
  the entry's step, the card's stage with `Card.Detail` when there is one
  (`implementing 4/9`), what it waits on for `blocked`, and for a card with
  a session its name, status and age;
- any unreadable `round.md` lines;
- this repo's sessions that carry no round card (name, card or `-`,
  status), so the report can list them;
- the cards a refill could offer: open cards not in the round that are
  specced or planned and not waiting or parked, with their stage.

With no `round.md` it prints `no round` and exits 0. It writes nothing, and
does not create `.coop/commander/` if it is absent. It takes no operands.

Shape, for illustration — exact columns are the builder's:

```
round	limit 3	in flight 2	free 1
1	running	2026-12-01-board-scroll	sdd	implementing 4/9	coop-board-scroll busy 12m
2	plan-review	2026-12-02-toolbox-gc	plan	planned 7 tasks	coop-toolbox-gc idle 3m
3	stopped	2026-12-03-arbiter-log	brainstorm	specced	coop-arbiter-log idle 6m
4	ready	2026-12-03-nav-wrap	plan	specced
5	blocked	2026-12-04-log-rotate	sdd	planned	after 2026-12-02-toolbox-gc
session	coop-scratch	-	idle
offer	2026-12-05-judge-cap	specced
```

### `coop work watch`

Each tick the watch reads `round.md`, the cards and the sessions, and
classifies, and compares with the previous tick (the first tick is the
baseline). It exits when a slot is free at this tick and any of:

- **a round card stopped holding a slot** — it held one at the previous
  tick and does not now — with one exception: it is now `plan-review` with
  its session still open, and it was already `plan-review` at an earlier
  tick of this watch. That exception is the conversation in a plan session
  and nothing else; a session that *ends* always counts, whatever
  disposition its card had before.
- **a round card became `ready`** that was not `ready` at the previous
  tick (a `blocked` card's predecessor finished, a card was unparked).
- **the limit is higher than at the baseline.**

What that rule is for, as cases the tests must pin:

| Situation | Wakes |
|---|---|
| a running card reaches review, done, or plan-review | yes |
| a session holding a slot ends, leaving its card `ready` or `plan-review` — including a card that was `ready` at the baseline, was launched, and whose session then died | yes |
| a `stopped` card is parked | yes |
| a `blocked` card's predecessor finishes while a slot is free | yes (`ready`) |
| the limit is raised in `round.md` | yes |
| a session goes idle on the human (`running` → `stopped`) or resumes | no |
| the human talks in a plan session at planned: `plan-review` → `running` → `plan-review` | no — it has been `plan-review` before |
| a plan session busy at the baseline finishes its plan | yes, once |
| the human answers in a plan session (`plan-review` → `running`) | no |
| the human approves a plan and its session marks itself finished (`running` → `ready`) | yes |
| a brainstorm ends "leave it for later" (`running` → `finished`) | yes |
| in flight drops from over the limit to the limit (free stays 0) | no |
| a card that was `ready` at the baseline stays `ready` (skipped for an overlap) | no |
| a card that was `plan-review` at the baseline is started, runs and reaches review | yes (`review` is new for it) |
| any change to a session or card outside the round | no |
| a card is added to the board, or a round entry is added | no — the model runs a Wake itself after it edits the round |

A card that finished while no slot was free (the round was over its limit)
does not wake; it is reported by the next `status`, whatever woke that.

Output, one line per trigger, then exit 0:

- `<disposition> <slug>` for each round card that triggered;
- `limit <old> <new>`;
- `timeout` after `--timeout` (default 30m), as now;
- `running` when another watch holds the lock, as now;
- `no round` when there is no `round.md` at the first tick — exit at once.

If `round.md` disappears or a tick cannot read it after the first, that
tick is skipped (no change, keep polling); a tmux or store error ends the
watch non-zero as now. The `stage`, `idle` and `ended` lines are gone, and
with them `Snapshot`, `Snap` and `Changes` in their current form.

### The skill

`internal/skills/plugin/skills/commander/SKILL.md`:

- **Commands** gains `coop work status` and the disposition legend; the
  watch entry lists the new lines.
- **Wake** becomes: arm the watch; run `coop work status` (`no round` → say
  so and stop); fill free slots with the `ready` cards in round order, one
  launch at a time, with the overlap check before an sdd launch unchanged;
  work out a refill from the `offer` lines when free slots remain and
  nothing is `ready`; report.
- Step 4's per-step prose is replaced by what each disposition means for
  the report: `stopped` → "your turn" with the session name; `plan-review`
  → "your turn: review plan in `<session>`", or "plan ready, its session
  has ended; change its step to sdd to start it" with no session; `review`
  → "your turn: review, then `/coop:ledger close`"; `finished` → "session
  finished without taking the card further: close `<session>`, or drop
  the card". The rule "you never start sdd on a plan the round launched"
  becomes "…until your partner approves it in its session": a plan is
  reviewed where it was written, approving it there is what releases it,
  and the run then starts in a fresh session. A `ready` card may still
  have a finished session open; `launch` starts beside it. Two things the table
  cannot say stay as prose: a brainstorm session may be implementing a
  small change through `/coop:tdd` with no claim, so its files are unknown;
  and the commander never works around a refused launch.
- **Waking** drops `stage`/`idle`/`ended` and says a watch line means "run
  a Wake"; `running` still means do nothing.
- **Start** step 1 uses `coop work status` to show where an existing round
  stands; step 2 is unchanged.
- The round, Refill, Report and Never sections keep their rules.

### Docs and grants

- `work.Grants()` and `work.BareGrants()` gain `coop work status`.
- `docs/work.md`: the verb table gains `status`; the `watch` and `launch`
  rows and the commander section are rewritten to the new rules, including
  "Plans are reviewed where they were written" (approve there; the
  commander starts the run in a session of its own) and the two notes
  under "The finished mark".
- `CLAUDE.md`'s commander section: the watch paragraph (what is and is not
  a change, `TestChangesIgnoresBusyWaitingFlip`) is rewritten, and the
  sentence that which card is at which step is "re-derived each wake from
  stages and `sessions`' step column" now names `fleet`'s classification.
  The `@coop_step` sentence says it is read through `paneFormat`. The
  launch paragraph ("refuses **every** carrier…") gains the finished-idle
  exception and why the mark is proof where idle was not.

## Left to the builder

- Names and types in `fleet` (the classification function, the round
  parser, what replaces `Snapshot`).
- The exact columns and separators of `status`, kept line-oriented with the
  disposition as a fixed keyword.
- Whether the round parser lives in `fleet` or `work`.
- Whether `PaneOption` leaves `fleet.Tmux` once nothing there calls it.
- Which existing skill tests assert on commander strings and need
  updating.
