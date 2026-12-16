# `/coop:work`: pick the next card, in this session

## Intent

The operator wants help with one thing: knowing which card to start next,
and starting it. `/coop:commander` was built for more than that — rounds,
slots, a background watch, a heartbeat, automatic refills — and in use only
the starting was worth having. Once a session is on a card the operator
works it through to the end themselves, so the lifecycle tracking helped
nobody, and automatic refills started sessions before they were ready for
them, which added work rather than removing it.

So the commander goes, and `/coop:work` replaces it: a skill run in an
ordinary session that shows the cards free to pick up, most important
first, and on a yes takes one **in that session** and runs its next step
there. Nothing runs in the background and nothing starts unasked.

Cards also gain a priority, because nothing in the store can say "this
first" today.

## Goals

- `/coop:work` lists the free cards in a ranked order with a one-line
  description each, recommends the first, and on a yes carries it into
  its next step in the same session.
- A card taken this way is visibly taken: the board shows its `●`, and a
  second `/coop:work` in another session does not offer it.
- Two runs never get started on overlapping files through this skill.
- A card has a priority level the operator sets, and every ordered view
  of cards respects it.
- Everything that existed only for the commander is removed.
- A card has a short title a person can recognise, and the board shows
  it in place of the slug.

## Non-goals

- Starting sessions from the CLI or from a skill. The board's `enter`
  stays as the only thing that starts a session on a card.
- Tracking a card after it is taken. The step skills and the board
  already do what is needed.
- An exact, hand-maintained order of cards.

## Anti-goals

- Anything that takes or starts a card without the operator saying yes
  in that moment.
- Any stored state about who is working on what, beyond the pane tags
  that already exist. Stage stays derived from files; "taken" stays a
  pane option that dies with its pane.
- Ranking or free/taken rules living in skill prose. The commander's
  classification had to be moved into Go once already
  (`2026-12-07-commander-status-verb`).

## Approaches

**Where the picked card is worked.**

- *In the session that ran the skill* — chosen. The operator opens a
  session, runs `/coop:work`, stays in it to the end. Several cards at
  once means several sessions, each running it. Needs no launching
  machinery.
- *An on-demand dispatcher* (`/coop:work 3` starts three sessions and
  stops). Rejected: it keeps `coop work launch` and its rules, and puts
  three sessions in front of the operator at once, which is the workload
  they were getting away from.

**Priority.**

- *A level on the card* (`high`, `normal`, `low`) — chosen. Smallest
  thing that lets the operator say "this first"; a derived order handles
  the rest, so most cards never need a level.
- *A strict per-repo order.* Rejected: every new card needs placing, and
  the list is a second file that can disagree with the cards.
- *Nothing stored, derived order only.* Rejected: an important inbox card
  could never outrank a trivial planned one.

**Where the logic lives.**

- *Two CLI verbs and a thin skill* — chosen. `coop work next` ranks and
  filters, `coop work take` tags the session and refuses a taken card;
  both unit-tested.
- *Skill-only, over `ls`/`sessions`/`claims`.* Rejected: untestable
  ranking, whole plans read into context for the overlap check, and no
  tag, so nothing else would know the card is taken.

## Design

### Priority

- A card's level is `high`, `normal` or `low`. `normal` is the default
  and is stored as the absence of anything.
- It lives in `task.md`'s header as `priority: high` or `priority: low`,
  beside `from:` and `after:`, so it is committed and travels. A value
  that is not one of the two words is dropped on read, like an invalid
  `after:`.
- `coop work priority <slug> high|normal|low` sets it by rewriting the
  header and nothing else in the file. `normal` removes the line. It
  works at any stage but done.
- The verb is **not granted**: it prompts, like `park`. Raising a card is
  the operator's call, and a session must not be able to move its own
  card up. For the same reason `coop work add` gets no `--priority`
  flag — `add` is granted with a wildcard, so the flag would be an
  unprompted way to set a level. Follow-ups are filed at `normal`.
  *(My call; the operator agreed that raising is theirs.)*
- The board gets a key that cycles the selected card's level, through
  the injected `tui.WorkStore` like `Park`. It shows a small marker on
  `high` and `low` cards and none on `normal`.
- Within a stage group, the board, `coop work ls` and the session work
  note order cards high → normal → low, then as they do today. `ls`
  shows the level for a card that is not `normal`. Stage grouping itself
  does not change. Repo sorting and `Counts` do not change.

### Short titles

A slug is the first five words of whatever was typed at capture, and the
board shows only the slug, so cards read as `risks-single-tree-outside-last`.
A card gets a short title of its own. *(Everything in this section but
the wish itself is my call.)*

- It lives in `task.md`'s header as `title: <text>`, beside `from:`,
  `after:` and `priority:`. One line, at most 50 characters, no control
  characters; anything else is refused on write and dropped on read.
  This is distinct from what the code calls `Card.Title` today (the
  task text's first line), which stays as the card's description; the
  builder names the new field.
- `coop work add "<what and why>" --title "<short title>"` sets it at
  capture. When `--title` is given and `--slug` is not, the slug is
  built from the title rather than the text, so new slugs read better
  too.
- `coop work title <slug> "<short title>"` sets or replaces it on an
  existing card, rewriting only the header. It is granted: a title
  changes nothing about what gets worked or when, and sessions need it
  to name the cards they file.
- A card with no short title shows as it does today. Nothing migrates;
  old cards get one when someone sets it.
- Where it shows: the board draws the short title in place of the slug;
  `coop work ls` and `coop work next` print it as a field beside the
  slug, which commands still need; the session work note leads each
  line with it. In `/coop:work`'s list it heads each entry, with the
  slug beside it, and the one-line description still follows.
- The board gets a key to set the selected card's title, with a text
  prompt like the one that adds a card.
- Every skill that files a card passes `--title`: `/coop:brainstorm`
  (its own card and later-scope cards), `/coop:sdd` and `/coop:debug`
  for follow-ups. The work note's capture line names the flag too, so
  an ad-hoc `coop work add` from a session gets one.
- In a Codex session `title` writes a repo file and needs no tmux, so
  it runs inside the sandbox unasked like `add` and `note`.

### `coop work next`

Prints the cards free to pick up in this repo, ranked, then what was left
out and why. It writes nothing.

A card is **offered** when all of these hold:

- its stage is inbox, specced, planned or implementing;
- it is not parked and not waiting;
- no session in this repo carries it — except a carrier that is idle and
  marked `@coop_finished`, which has nothing left to do (the rule
  `fleet.Launch` uses today, kept as is, including "this repo" meaning
  the pane path's repo root);
- when its step would be `sdd`: its plan's declared files
  (`work.PlanFiles`) do not overlap files another card holds. A card
  holds the files in its live run manifest (today's `overlap` check),
  and — new — the files its plan declares while a session carries it
  with step `sdd` and it has no manifest yet. The second half closes
  the gap between a `take` and `/coop:sdd` writing its manifest, where
  a second session would otherwise be offered an overlapping card. Two
  free planned cards that overlap each other are both offered; taking
  one makes the other drop out. A card's own surviving `run.md` is not
  an overlap. *(My call.)*

The calling session's own pane never counts as a carrier, in `next` or
in `take`.

A planned card is offered for `sdd` whether or not anyone approved its
plan: `run/approved` is gone, and the operator's yes at the moment of
taking is the approval, as putting a planned card in a round was.
*(My call.)*

Ranking, first difference wins:

1. level: high, normal, low;
2. a card that some other open, unparked card names in `after:` comes
   before one nothing waits on;
3. stage, furthest along first: implementing, planned, specced, inbox;
4. oldest first (slug order, since a slug starts with its date).

Output is line-oriented and tab-separated, in this order:

- one line per offered card, in rank order: slug, stage (with the
  board's detail such as `4/9` when there is one), level, the step it
  would get (`brainstorm`, `plan`, `sdd`), then the title flattened to
  one line;
- one line per card left out for a reason the operator can act on: slug
  and the reason — `session <name>`, `after <slug>`, or
  `overlaps <slug>: <path>`;
- one line counting cards in review, and one counting parked cards,
  each only when non-zero.

An implementing card with no session is an interrupted run. It is
offered; `/coop:sdd` already asks whether to resume or discard.

When tmux cannot be reached (a session not started by coop), `next`
still prints the list from the store alone and adds a line saying
sessions could not be checked.

### `coop work take <slug>`

Marks the calling session as working on the card: sets `@coop_card` and
`@coop_step` (the step for the card's current stage) on `$TMUX_PANE`,
and clears `@coop_finished` there. It can only ever name its own pane,
like `finished`.

It refuses, writing nothing, when the card does not exist, is done, in
review, parked or waiting, when another session carries it (same
exception as above), or on the same file overlap `next` reports. Taking
a card the pane already carries succeeds and changes nothing. A pane
tagged with a different card is retagged: the session has moved on.

Two sessions taking the same card at the same moment must not both
succeed. How that is closed is the builder's, with one constraint: it
must not create or write a file inside the repo, because `take` has to
be safe to approve for a Codex session (below). A lock under coop's own
state directory, or tag-then-recheck with a deterministic loser, both
fit. The board's `enter` racing a `take` stays an accepted, documented
gap, as `enter` racing `launch` is today.

`take` resolves the repo from its cwd, while the carrier rule goes by
the pane's session path. When the two name different repos it refuses
rather than tag a pane with a card from another repo.

`codexWorkVerbs` is matched as exactly three words today; `take <slug>`
needs a match that allows one valid slug after it and nothing else.

Without `$TMUX_PANE` it fails with a message saying the session was not
started by coop.

### Grants

- `next`, `take` and `title` join `work.Grants()`; `next` joins `BareGrants()`.
- `priority` joins the ungranted set with `done`, `rm` and `park`.
- `launch`, `sessions`, `status`, `watch`, `round` and `approve` leave
  both lists.
- Codex: `codexWorkVerbs` becomes `finished`, `next`, `take` — the verbs
  that need tmux and write nothing under `.coop`. `priority` writes a
  repo file, so in a Codex session it gets the same sandbox refusal
  `done`, `rm` and `park` have.

### The skill

`internal/skills/plugin/skills/work/SKILL.md`, embedded and materialized
like the others. Arguments: empty, or a card slug.

1. With a slug: skip to step 4 with that card.
2. Run `coop work next`. Nothing offered → say so, show the left-out
   lines in plain words, run `coop work finished`, stop.
3. Show the offered cards, at most the first five, numbered. For each:
   slug, stage, level when not normal, the step it would get, and **one
   plain line saying what the card is**, written by the skill from the
   title `next` printed (reading the card's `task.md` when the title is
   not enough). Under them, the left-out cards with their reasons and
   the review and parked counts. Recommend the first and ask which to
   take. Always ask, even with one card.
4. Run `coop work take <slug>`. On a refusal, say why and go back to
   step 2 once. If it fails because the session was not started by coop,
   say the card will not show as taken and carry on.
5. Invoke the card's step skill with the slug: `/coop:brainstorm`,
   `/coop:plan` or `/coop:sdd`. That skill owns the session from there,
   including marking it finished.

It never runs git, never runs `done`, `rm`, `park` or `priority`, and
never starts or touches another session. Each `coop work` call is its
own plain Bash command.

Sketch of step 3:

```
1. Toolbox image cleanup · planned 7 tasks · high → sdd   (toolbox-gc)
   Delete superseded toolbox images automatically; they pile up after upgrades
2. Wrap long names in the nav · specced · high → plan   (nav-wrap)
   Wrap long session names in the nav instead of cutting them off
3. board-scroll · inbox → brainstorm
   Let the board scroll when a repo has more cards than rows

left out: ledger-lock (session coop-ledger-lock), judge-cap (overlaps arbiter-log: cmd/coop/toolscli.go)
2 awaiting your review · 1 parked

Take 1?
```

Codex sessions get it as `$coop-work`; nothing in it needs `/loop`.

### The step skills

**They tag their own session.** A session can reach a card without
`/coop:work` — the operator types `/coop:sdd <slug>` in a session they
opened — and it must still show as on that card. So `/coop:brainstorm`,
`/coop:plan`, `/coop:sdd` and `/coop:tdd` each run `coop work take
<slug>` as soon as they know their card: at the start when given a
slug, and for a brainstorm that creates its card, right after
`coop work add`. `/coop:tdd` with no card runs nothing. It is a no-op
when the pane already carries the card. When `take` refuses because
another session holds the card or its files, the skill stops and tells
the operator rather than working beside it; when it fails because the
session was not started by coop, the skill says so in a line and
carries on.

**`/coop:plan` asks at approval.** Today it ends its session once the
plan is approved, because the run was meant to start in a session of
its own. The operator sometimes wants that and sometimes wants to carry
straight on. So once they say the plan captures what they want, the
skill asks whether to run it now in this session. On a yes it invokes
`/coop:sdd <slug>` and does not mark the session finished — `/coop:sdd`
does that when it ends. On a no it runs `coop work finished` as today,
and the card is offered by the next `/coop:work` as planned. The
`coop work approve` call goes either way.

### Removal

Removed outright:

- the `commander` skill, its tests, and its entry in `codexSkipped`;
- the verbs `launch`, `sessions`, `status`, `watch`, `round`, `approve`,
  with their flags, grants and CLI tests;
- in `internal/fleet`: rounds, classification, status, wake and watch,
  `Launch`, `LaunchOptions`, and the session listing beyond what `next`
  and `take` use;
- `work.Approve`, `Card.Approved`, the `run/approved` file's reader, and
  `work.RoundFile` with the `.coop/commander/` directory's creation and
  its lines in the self-ignore and `.dockerignore` writers (an existing
  `.coop/commander/` on disk is left alone);
- `cliLauncher`, `realFleetLaunchOptions`, `lockWatch` and whatever else
  in `cmd/coop/workfleet.go` only `launch` and `watch` used;
- `coop tools prepare`, `startDetached`/`detachedEnv` and the detached
  branch of `newToolboxCmd` — the CLI launch was their only user
  (checked: one caller, in `cmd/coop/workfleet.go`);
- any mention of the commander, rounds or `launch` in the other skills
  (`/coop:plan`'s `coop work approve` call goes with its handoff
  rewrite, above).

Kept: `fleet.StepOf`, `Prompt`, `SessionName`, `Start` (the board's
`enter`), `@coop_step` and `hub.ValidStep`, `@coop_finished` and
`coop work finished`, the board's provider choice for Codex, and the
carrier and overlap rules, now shared by `next` and `take`.

Docs: `docs/work.md` loses the commander procedure and gains
`/coop:work`, priority and the two verbs; `CLAUDE.md`'s commander
section is replaced by a short one on `next`/`take`, and its grant,
Codex and skill-list passages are brought in line; `docs/toolbox.md`
and the package comment in `internal/skills/skills.go` likewise.

## Constraints

- The repo's standing rules: no git writes from skills, each `coop work`
  call a plain command, grants only in injected settings, tests never
  touch a real tmux or use real paths.
- `take` and `next` must be safe unprompted: they choose nothing about
  what runs, and `take` writes only the caller's own pane options.
- That a skill can hand off to another skill by invoking it is already
  relied on (`/coop:brainstorm` → `/coop:plan`); `/coop:work` uses the
  same mechanism.

## Left to the builder

- The exact text of `next`'s lines and of each refusal.
- Which board keys cycle priority and set a title, and what the
  priority marker looks like.
- How the same-moment `take` race is closed, within the constraint
  above.
- Whether what remains of `internal/fleet` stays a package or folds into
  `hub`/`work`.
- Test names. Expected coverage: ranking order, each offer/left-out
  rule, each `take` refusal and the retag, header read/write of
  `priority` and `title` (including that setting one leaves the other
  and the task text untouched), the slug built from a title, the grant lists, and skill-text tests in the style of
  `TestMovedSkills`, covering the new skill, the `take` line in each step
  skill and `/coop:plan`'s new handoff. One by-hand check against a live `claude` that
  `/coop:work` takes a card and lands in the step skill.
