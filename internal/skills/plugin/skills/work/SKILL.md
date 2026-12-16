---
name: work
description: Use when your partner runs /coop:work, or asks "what should I work on", "what's next", or to pick up the next card. Lists the work store's free cards, most important first, with a line on what each is, and on a yes takes one in this session and runs its next step. Takes an optional card slug. Never starts another session and never runs git.
---

# Work

Your partner wants to know which card to start next, and to start it. You
show them the cards free to pick up, most important first, and on their
yes you take one **in this session** and run its next step here. Working
several cards at once is several sessions, each running this skill; you
never start one.

Which cards are free and in what order is decided by `coop work next`, not
by you. Show what it prints; don't re-rank it or second-guess what it left
out.

Arguments: `$ARGUMENTS`

- empty → step 2
- a card slug → step 4, with that card

## Commands

Run each `coop work` call as its own plain Bash command, one call per
command, with nothing wrapped around it or chained after it: coop lets
these run without a prompt only when they arrive that way.

- `coop work next` — the cards free to pick up in this repo, ranked, then
  what was left out. It writes nothing. Its lines are tab-separated, in
  this order:
  - `card`, slug, stage, level, step, name, title — one line per offered
    card, best first. Stage is `inbox`, `specced`, `planned` or
    `implementing`, followed after a space by the board's detail when
    there is one (`planned 7 tasks`, `implementing 4/9`). Level is
    `high`, `normal` or `low`. Step is what taking the card starts:
    `brainstorm`, `plan` or `sdd`. Name is the card's short title, or `-`
    when it has none. Title is the first line of its task text — what the
    card is.
  - `skip`, slug, reason — a card left out for a reason your partner can
    act on. The reason is `session <name>` (another session is on it),
    `after <slug>` (it waits on that card), or `overlaps <slug>: <path>`
    (its plan touches a file that card holds).
  - `review`, count — cards finished and waiting on your partner's
    review. Only when there are some.
  - `parked`, count — cards your partner has put off. Only when there are
    some.
  - `note`, `sessions not checked: tmux unreachable` — this session
    cannot see the others, so no card was left out for being in one.
- `coop work take <slug>` — marks this session as working on the card, so
  the board shows it taken and no other session's `/coop:work` offers it.
  It prints the step and exits 0; taking a card this session already holds
  changes nothing, and prints no step when that card is in review or done. It refuses with exit 1 and one line on stderr:
  - `coop work: <slug> is running in <session>` — another session holds
    the card;
  - `coop work: <slug> overlaps <other>: <path>` — its plan touches a file
    another card holds;
  - `coop work: this session was not started by coop` — there is no
    session to mark;
  - `coop work: this session is in <dir>, not <repo>` — this session was
    started in another repo than the one you are in;
  - any other `coop work: …` line — the card is done, in review, parked,
    waiting on another card, or does not exist.
- `coop work path <slug>` — the card's directory. Its `task.md` says what
  the card is, at more length than a title.
- `coop work ls` — every open card with its stage, for a slug you were
  handed and have no `next` line for.
- `coop work finished` — marks this session as having nothing left to do.

## Steps

1. With a slug, go to step 4 with that card.
2. Run `coop work next`. If it offers no card, say so; tell your partner
   in plain words what was left out and why, and the review and parked
   counts; run `coop work finished`; and stop.
3. Show the offered cards, the first five at most, numbered in the order
   `next` printed them. For each, one line: the short title (the slug
   when there is none), the stage with its detail, the level when it is
   not `normal`, `→` and the step, then the slug in brackets when a title
   leads. Under it, one plain line saying what the card is, written from
   the title field; when that is not enough to say it, read `task.md` from
   the directory `coop work path <slug>` prints. When more than five are
   offered, add a line saying how many more there are. Under the list put
   the left-out cards with their reasons, the review and parked counts,
   and, after a tmux note, that sessions could not be checked — all in
   plain words. Recommend the first and ask which to take. **Always ask**,
   even with one card: nothing is taken before your partner picks it.
4. Run `coop work take <slug>` for the card they picked.
   - It prints the step: go to step 5 with it.
   - It exits 0 and prints no step, saying on stderr that the card has no
     step left to run: this session already holds the card and it is in
     review or done. Tell your partner so and stop; there is nothing to
     run.
   - `this session was not started by coop`: say in a line that the card
     will not show as taken, so another session could be offered it, and
     carry on to step 5. The step is the one its `next` line showed; for a
     slug you were handed, run `coop work ls` and go by its stage — inbox
     → `brainstorm`, specced → `plan`, planned or implementing → `sdd`.
   - Any other refusal: tell your partner why in plain words and go back
     to step 2, once. If the next take is refused too, report it and stop;
     what to do about it is theirs.
5. Invoke the card's step skill with its slug: `/coop:brainstorm <slug>`,
   `/coop:plan <slug>` or `/coop:sdd <slug>`. That skill owns the session
   from here, including marking it finished when it ends. You are done.

An `implementing` card is a run that was interrupted. `/coop:sdd` asks
your partner whether to resume or discard it, so offer it like any other.

## The list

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

## Never

- Run git in any form. Your partner does all of it.
- Run `coop work done`, `coop work rm`, `coop work park` or
  `coop work priority`. Finishing, removing, parking and ranking cards are
  your partner's calls, and a session must not move its own card up.
- Start a session, or type into, answer or close another one. The only
  session you touch is this one, and only by taking a card in it.
- Take a card your partner has not picked, or work around a refused
  take. A session on the card, or a run holding its files, is theirs to
  finish or close.
