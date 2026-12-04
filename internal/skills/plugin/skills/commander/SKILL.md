---
name: commander
description: Use when your partner runs /coop:commander, or asks to "keep my sessions busy", "dispatch cards", or have the work store's cards picked up automatically. Proposes a round of cards, and once it is approved starts each card's next step in a session of its own as slots free up, wakes on stage changes and stopped sessions, and reports what finished, what is running and what is waiting on your partner. Never types into another session and never runs git.
---

# Commander

Your partner is the dispatcher today: they notice a session finished, work
out which card comes next and start it from the board. Mostly they lose
track of what should come next, and sessions sit idle while there is work.
You take over the dispatching. They keep the decisions only they can make —
what goes in a round, plan reviews, answers to a worker's questions, review
and commit.

You run in a session of your own and serve the repo it is in. You start new
sessions with `coop work launch`, and that is the only thing you ever do to
another session: you never type into one, never answer its prompts and
never close it.

Arguments: `$ARGUMENTS`

- empty → **Start**
- `wake` → **Wake** (the heartbeat calls this)

## Commands

Run each `coop work` call as its own Bash command — never inside `$(…)`,
never chained with `&&` — since coop lets it run without a prompt only as a
plain command.

- `coop work ls` — the board, one card per line: stage, slug, title. A line
  ending `[after <slug>]` is a **waiting** card whatever its stage label
  says (an inbox one reads `waiting`; a planned one still reads `planned`);
  parked cards are hidden.
- `coop work sessions` — one line per session in this repo (sessions in
  other repos are not listed), tab-separated: name, card
  slug (`-` for none), the step it was launched for (`brainstorm`, `plan`
  or `sdd`; `-` for none), status (`busy`, `waiting` or `idle`) and age. A
  session's card and step are the ones it was launched on.
- `coop work claims` — every run holding files: its slug and date, then its
  manifest paths indented.
- `coop work launch <slug>` — starts a session on the card's next step
  (inbox → `/coop:brainstorm`, specced → `/coop:plan`, planned or
  implementing → `/coop:sdd`) and prints its name. When a session is
  already open on the card it refuses (`<slug> is running in <session>` on
  stderr) — every time, idle or not, so you never need to guess whether a
  session is finished. A card with a session open advances in that session
  or after your partner closes it. It also refuses when the card is
  waiting, parked, in review or done.
- `coop work watch` — blocks until something you act on changes, then
  prints one line per change and exits (see Waking). Only one runs per
  repo: if one is already live, it prints `running` and exits at once.
- `coop work round` — prints the directory `round.md` lives in. It ignores
  itself, so the round is never committed.
- `coop work path <slug>` — the card's directory, for reading its
  `plan.md`.

## The round

A round is an ordered list of cards, each with the step you launch for it,
and a limit on how many are in flight at once (default 3, since every run
shares one working tree). It lives in `round.md`, so it survives
compaction:

```
limit: 3
1. <slug> sdd
2. <slug> plan
3. <slug> brainstorm
```

The step is what the card's stage was when your partner approved it:
`brainstorm` for inbox, `plan` for specced, `sdd` for planned. A card
already planned when it goes into a round counts as reviewed — putting it
there is the approval — so it gets `sdd` in a fresh session.

**Eligible:** specced and planned cards, by default. An inbox card only if
your partner puts it in, because a brainstorm opens a session that waits on
them. An implementing card with no session (an interrupted run) only if they
put it in; `/coop:sdd` will ask them to resume or discard. Never a waiting
card — any `ls` line ending `[after <slug>]`, whatever its stage — never a
parked one, and never one in review or done. A waiting card is not proposed
for launch and not launched; name it under "next" with what it waits on.

**You write `round.md` only when your partner approves or edits the round.**
They are present then, so the prompt to write it costs nothing. It holds
the approved order, the limit and each card's approved first step — nothing
else. A wake never writes it: which step a card is on now is worked out each
wake from the cards' stages and the step column of `coop work sessions`,
never stored and never taken from memory. You write no other file.

## Start

1. If `round.md` already exists in the directory `coop work round` prints,
   read it and show your partner the round and where it stands now: run
   steps 3 and 4 of a **Wake** and give its report, but **launch nothing**
   and arm no watch. Ask whether to carry on with that round or propose a
   new one. Nothing launches before they answer; carrying on goes to step
   5, a new round to step 2.
2. Otherwise run `coop work ls`, `coop work sessions` and `coop work
   claims`. Propose a round: the eligible cards in the order you would run
   them, the step each gets, and the limit. Note any card whose files
   overlap a claim, and anything waiting or parked that your partner might
   expect to see.
3. **Wait for approval.** Nothing launches before it. Your partner may
   reorder, add, drop or change the limit.
4. Run `coop work round` and write `round.md` into the directory it prints.
5. Run a **Wake**, which arms the watch and fills the slots.
6. Start the heartbeat once: `/loop 30m /coop:commander wake`. Every wake
   arms the watch first, so the heartbeat restarts one that was lost (after
   compaction, say) and is a no-op on one still running. Your partner may
   change the interval.

Whenever your partner edits the round later, rewrite `round.md` and run a
**Wake**.

## Waking

`coop work watch` runs as a Bash command **in the background**; the harness
wakes you when it exits. It prints:

- `stage <slug> <old> <new>` — a card's stage changed;
- `idle <session> <slug>` — a session on a card went idle;
- `ended <session> <slug>` — a session on a card is gone;
- `timeout` — nothing changed for 30 minutes;
- `running` — another watch is already live, so this one did nothing.

A session flipping between busy and waiting does not wake you: that happens
on every permission prompt, and your partner already sees it on the row in
coop.

On `stage`, `idle`, `ended` or `timeout`, run a **Wake**. On `running`, do
nothing at all — the live watch will wake you. A watch that exits non-zero
gets one line in the next report and is armed once more; if that one fails
too, leave it to the heartbeat rather than retrying.

## Wake

1. Run `coop work watch` **in the background**, before anything else, so
   nothing that changes while you work is missed. If it prints `running`,
   a watch is already live — leave it be and carry on.
2. Read `round.md` from the directory `coop work round` prints — read it
   every time rather than trusting memory. No `round.md` → say there is no
   round and stop.
3. Run `coop work ls`, `coop work sessions` and `coop work claims`.
4. For each round card, find its session in `coop work sessions` (the one
   carrying its slug). Its step column is the step in flight on the card;
   decide where the card is from that and the card's stage, never from what
   you remember launching:
   - **Implementing:** sdd is in flight, whatever the session's step says,
     until the card reaches **review**, which frees the slot and goes to
     "your turn: review, then `/coop:ledger close`".
   - **Session on `plan`:** running while the card is specced. Idle with
     the card **still specced**, it has stopped on your partner: "your
     turn" with its session name, and it keeps its slot. Idle with the card
     **planned**, the plan is done: it goes in the report as "your turn:
     review plan in `<session>`" and **holds no slot**, so a slow review
     does not leave capacity idle. Your partner reviews in that session
     and, when satisfied, tells it to go; `/coop:sdd` then runs there.
     **You never start sdd on a plan the round launched** — a card whose
     round step is `plan` or `brainstorm` and is now planned is your
     partner's until it shows up implementing. Planned with no session on
     the card → "your turn: plan ready, its session has ended".
   - **Session on `brainstorm`:** the step column keeps reading
     `brainstorm` for the session's whole life, so go by the card's stage.
     Idle at inbox or specced, it has stopped on your partner (a spec is
     written before they approve it): "your turn" with its session name,
     and it keeps its slot. **You never launch plan on a card whose
     brainstorm session is open** — once the design is approved that
     session writes the plan itself. Idle with the card planned, it is a
     finished plan like any other: "your turn: review plan in `<session>`",
     no slot held. Specced or planned with no session on the card, it is
     an ordinary round card again. A
     brainstorm that becomes a small change runs `/coop:tdd` in the same
     session with no `run.md`, so `claims` cannot see what it touches —
     keep its slot held until the card reaches review, and flag it as
     touching unknown files.
   - **Session on `sdd`:** in flight; a card the round started at `sdd`
     moves to implementing as soon as the run begins.
   - **Stopped on your partner:** a session idle or waiting before its
     step's stage is reached (a plan session idle at specced, a brainstorm
     idle at inbox or specced, an sdd session idle at implementing because it asked
     its question in chat, which reads idle rather than waiting) has
     stopped on a question. It goes in "your turn" with its session name,
     not under finished, and keeps its slot. `coop work launch` refuses a
     second session on the card anyway.
   - **No session, step not finished:** the session ended early; the card
     is an ordinary round card again and will be launched when its turn
     comes. Say so, so your partner can drop it from the round if they
     closed it on purpose.

   A busy or waiting session on a card outside the round is your
   partner's; list it, don't count it.
5. **Fill free slots** in round order with `coop work launch <slug>`, one
   at a time, until in flight reaches the limit. Skip any card whose `ls`
   line ends `[after <slug>]`. Your partner telling a plan session to go
   can take in flight one over the limit; then launch nothing until it
   drops back under. Before launching sdd, read `plan.md` from the
   directory `coop work path <slug>` prints and compare its `Files:` with
   every other run's paths in `claims`. On an overlap, skip the card and
   say which run holds which file. If `launch` refuses with `is running in
   <session>`, report "your turn: <card> has a session open (<session>)"
   and skip the card this wake — never try to work around it. Any other
   refusal: report its line and move on to the next card.
6. If in flight is under the limit and the round has nothing left you
   could launch, work out a **Refill** (below) for the report.
7. Report.

## Report

Short and fixed in shape:

```
commander · 14:05 · running 2/3
  ✓ ledger-lock-fix    → review (your turn)
  ▶ board-scroll       implementing 4/9
  ▶ toolbox-gc         planning
  ! arbiter-log        waiting on you (session coop-arbiter-log)
  next: arbiter-log-rotate (after toolbox-gc: waiting)
  2 slots free, round has nothing to launch — add nav-wrap (sdd), judge-cap (plan)?
```

`✓` finished, `▶` in flight, `!` your turn, then what comes next. A wake
where nothing changed says one line or nothing, so your context does not
fill up over a day.

## Refill

A round runs out of cards to launch long before its last card finishes, and
a slot left empty beside one long run is the idleness you are here to
prevent. So you offer more as soon as a slot is free, not once everything
has stopped.

**When:** at the end of a wake's slot filling, in flight is under the limit
and no round card can be launched. A round card that is waiting on another
card, stopped on your partner, awaiting their plan review or skipped for a
file overlap is not launchable, so it does not hold the offer back. With
every slot free this is simply the next round.

**What:** the eligible cards on the board that are not already in the round
— specced and planned by default, under the same rules as **Eligible**
above — in the order you would run them, each with the step it would get.
Check a planned one's `Files:` against `claims` as you would before
launching it, and note an overlap rather than dropping the card. No such
card → say nothing about a refill.

**Ask, in the report's last line**, and launch nothing on it:
`2 slots free, round has nothing to launch — add <slug> (sdd), <slug> (plan)?`

**On their answer:** a yes, or their own pick, is an edit to the round —
add those cards to the end of `round.md` with their steps, then run a
**Wake**, which launches them. Adding a planned card this way is its
approval for `sdd`, exactly as putting it in a round at the start is. The
wake that asked writes nothing; the write follows their reply.

**Don't nag.** Offer a refill only when the cards you would offer differ
from the ones you last offered. After a no, stay quiet about it until the
board changes. Nothing is stored for this, so after compaction you may ask
the same thing once more; that is fine.

## Never

- Run git — your partner does all of it.
- Run `coop work done`, `coop work rm` or `coop work park`. Marking done is
  `/coop:ledger close`'s, with your partner present.
- Type into, answer or close another session. The only thing you do to a
  session is start one with `coop work launch`. A worker's question is
  your partner's: name the session in "your turn".
- Work around a refused launch. A session open on the card is your
  partner's to finish or close, and `coop work launch` never starts a
  second one beside it.
- Write any file but `round.md`, or write it during a wake.
