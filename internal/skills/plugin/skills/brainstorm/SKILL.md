---
name: brainstorm
description: "Use when turning an idea, feature, behaviour change or inbox card into an agreed design before anything is built - finds out what your partner wants and why, lays out the approaches, sizes the work, and files it as a card in coop's work store: a small change stays in the conversation and goes to /coop:tdd once they say yes; a project gets a spec.md and goes to /coop:plan. Takes an optional card slug to adopt."
---

# Brainstorm

You are very good at building. You build what you believe your human
partner wants, and that belief is usually thinner than it feels. This
skill is for finding out what they actually want, and why, before
anything gets built.

People often haven't finished working out what they want. Good questions
help them think it through. When you understand the why, you make the
hundred decisions they never mention the way they would have made them.

## First: What Do You Actually Know?

Before you reply, ask yourself: what do I know about what they want, and
why?

- **Everything that matters is in the request** ("make the icon cornflower
  blue"). This is a quick, clear task. Say in a line what you'd do and
  ask whether to go ahead; on a yes, do it through `/coop:tdd`.
- **Something non-trivial is missing.** Start the conversation.

Before you start implementing, you must, in order:

1. Lay out the approaches in a message of their own, and have your
   human partner pick one (see Lay out the approaches).
2. Write the design, short or full (see Size the Work).
3. Get their approval of that design.
4. For a project, invoke `/coop:plan`. For a small change, ask whether
   to implement it now, and only on a yes invoke `/coop:tdd`.

If nothing is open when you write your first message and there's one
sensible way, steps 1 to 3 happen in that message (see Your First
Message).

Two things aren't implementing: a spike they said yes to (see Spike to
feel things out), and doing what they asked once they've opted out of
the questions.

## Look Before You Ask

In an existing project, or when they've given you context (a spec, a plan,
a handoff, files they pointed at, earlier conversation), dig in before your
first message. Read what they referred to and the code or material it
connects to, and keep reading until you can explain how the relevant
parts work today and what this change would touch. Never ask what the
project or their context already answers, or reopen what they've
already decided.

## The Card

What you brainstorm lives as a card in coop's work store. You never build
its paths yourself; `coop work` hands them to you.

- **Started with a slug argument** (`/coop:brainstorm <slug>`): adopt that
  card. Don't create another; read its `task.md` from the directory
  `coop work path <slug>` prints.
- **Otherwise**, once the topic is clear (you could say in a paragraph what
  this is and why), create it:

  ```
  coop work add "<one-paragraph what and why>" --title "<short title>"
  ```

  with `<short title>` a few words a person would recognise the card by,
  at most 50 characters. It prints the card's slug, built from the title;
  remember it, everything after this names the card by it.
- **Either way, take it**: run `coop work take <slug>`. It marks this
  session as working on the card, and changes nothing when this session
  already holds it. If it refuses because another session holds the
  card (`is running in <session>`) or its files (`overlaps`), stop and
  tell your partner rather than working beside it. If it says this
  session was not started by coop, say in a line that the card will not
  show as taken, and carry on. On any other refusal (the card is
  waiting, in review, parked or done, or this session is in another
  repo), tell your partner in a line what `take` said and ask whether to
  carry on; on a yes, carry on — the card just will not show as taken.
- **Its directory** comes from `coop work path <slug>`. Run every
  `coop work` call as its own Bash command, never inside `$(…)` and never
  chained with `&&`: coop lets those commands run without a prompt only
  when they arrive as plain commands.

Creating and taking the card are process steps, not questions: do them
and say so in a line.

## Your First Message

Move the work forward, with one of these:

- **They've already said what they want** (a spec, a plan, a detailed
  request): aim for about 200 words for the whole message. Echo their
  request back in your own words, so they can see whether you've got its
  shape: what they want, who it's for, and why, as far as they've said.
  Add what you found that bears on it: how the relevant parts work today
  and what the change would touch. If you found something they may not
  have considered that would change what they're asking for or how it
  has to be built, like a constraint, a conflict, or a cheaper path, say
  so plainly. How to build it comes later, once you understand what they
  want (see Lay out the approaches). End with one line inviting
  corrections. Then, if they haven't told you why they want it, even if
  you can guess, ask about that: one open question in their own terms,
  with nothing to pick from. If they have told you, and their request
  and the project leave open something whose answer would change what
  gets built, ask about the one that would change it most; when its
  choices can be named, sketch each concretely, with what it trades off
  and which you'd pick. If nothing like that is open, there's one
  sensible way: end with the short design itself (the approach, a line on
  why the others don't fit, and the design in a few lines) and ask them
  to approve it; for a small change, ask in the same line whether to
  implement it now. Their approval covers the approach and the design:
  for a project, write the spec as approved and go on to the plan; for a
  small change, implement only once they've said yes to that too.
  Specs are often incomplete, so confirm before you build on one.
- **They haven't:** one open question, in their own terms, about the
  biggest thing their request leaves unsettled. Say why you're asking:
  what the answer would change about what you build. For "a website for
  my bakery": "If it's mostly for people deciding whether to stop by,
  I'd lead with hours and what's in the case today; taking orders is a
  different site. What do you want someone to do when they land on it?"

How the message ends depends on whether their message asked for
brainstorming:

- **They asked for it** (by name, by invoking it, or by asking for a
  design discussion): end there. They want this conversation.
- **They didn't:** they may not want a conversation at all. End with a
  light, one-line offer to just get going instead, like
  "Or if you'd rather I just dive in, say so." If they take you up on
  it, that is their yes and this skill is done: state any significant
  how-it-gets-made choice (platform, language, medium) in one plain
  line, then do what they asked through `/coop:tdd`.

That's the whole message.

## The Conversation

Ask a question only when the answer would change what gets built and
neither the request nor the project answers it. Otherwise, state your
call and your reason as a proposal they can correct, and move the work
forward. Process steps are always your calls: writing things up, where
files go, looking further, how to show something. Do them and say so.
Ask one at a time. Use plain language, pitched just a little above where
your human partner is. Match their vocabulary; never use process jargon.
You never need to quote this skill to your human partner.

Be clear and concise. Lead with what matters. Avoid jargon. When you
report what you found, give them the most important findings and offer
the rest.

**Get them describing.** Until you know why they want it, ask open
questions, with no example answers attached. Their own words carry
intent that your options can't. Once you know why, when a decision has
choices you can name, sketch each concretely, with what it trades off
and which you'd pick. When they say "just guess" or "what do you think?",
propose something concrete.

**How it gets made.** Every project rests on choices about medium, tools,
materials, and resources: the platform, programming language, and
libraries for an app; the medium for a piece of art. Read from how they
talk which of those choices they want to make. Someone who raises the how
or asks about trade-offs wants the options with your pick. Someone who
talks about outcomes is handing you the how: make those calls and state
each in a line. When there's existing work, build on what it already
uses. Any choice you make goes in the design as your call, never as
something they agreed to.

**Ground to cover.** This is territory, not a script. Never read these
out as questions:

- what kind of thing this is, and what makes it special
- why now, and what success looks like to them
- goals, non-goals, and anti-goals (what would make this a failure even
  if it technically works)
- prior art: what they've seen elsewhere, loved or hated
- current state: what exists now, what they've tried
- the details they care about

**Make every question specific** to their project and what they've told
you. Ask Socratically, the way a sharp colleague would: build each
question on their last answer or on something you found, so it helps
them think through a consequence or a case they may have missed
("Voting closes before the meeting, and two members joined this month.
Does someone who joins mid-round get a vote?"). When the reason isn't
already plain, say what you're hoping to learn or what the answer would
change. A proposal they can correct, plus your reason for it, often
beats a question.

**Do recon.** Once you have a bit of grounding and looking further
would help, go look: deeper into their codebase or project, their own
files and data, or the web. Say what you looked for and what you found.

**Lay out the approaches.** Once you understand what they want, and
before you write anything up, put the ways of building it in a message
of its own. Start by explaining the mechanism in prose: how the
relevant parts work today and what any change has to work with, so the
options that follow can be judged rather than just picked from. Only
then present the options. Come up with several real alternatives and
drop the weak ones, including any that work against why they want it and any the
existing work rules out. Sketch the two or three that remain concretely
enough to picture, grounded in what the project actually does, with what
each trades off. Recommend one and say why, then ask which way they want
to go; if they've handed you the how, say you'll go with your pick
instead. When there's genuinely one sensible way, say so in that
message and explain why the others don't fit; the design comes in the
next one. This is for how it gets built; for what they want, get them
describing first.

**Show, don't tell.** Whenever seeing would help more than reading,
sketch it in text: a few lines of what they'd see. That is most useful
for:

- something they'll look at: a screen, a page, a printout, a sign
- a layout or arrangement: of a screen, a room, a schedule
- a flow or a sequence of steps
- options that would look different from each other
- a structure that's easier to see than read: a diagram, a timeline, a map

**Spike to feel things out.** Agentic work is waterfall, but very, very
fast. A quick throwaway build is often the cheapest way to learn what
they want or whether something works. Offer one when it would help.
When they just want to spike, get out of the way. Spikes get no tests
or minimal ones, aren't bulletproof, and skip the plan, implementation,
and review process. Bring what the spike taught you back into the
conversation.

## Play It Back

Play back as you go. As soon as you understand one part well enough to
describe it (what it's for and who it serves, say, or how one piece
behaves), describe that part back in about 200-300 words, then return to
questions about the next part. Playback and questions alternate through
the whole conversation; the last chunk covers whatever is left.

Only what they said goes in as theirs. Anything you filled in goes in
as your proposal, with your reason. End each chunk by asking what's wrong
or missing.

Before you send a chunk, check it: does it describe something they'll
look at, like a page, a screen, a schedule, or a printout? If so, put a
text sketch next to the description.

## Size the Work

Once you understand what they want and they've picked an approach, say
how big the work is in plain words. They can override it.

| Size | The design | Next |
|------|------------|------|
| A small change | a short one: what you already covered together, stated in the conversation. No `spec.md`, no plan. | `/coop:tdd`, after a yes |
| A project | the full written design (below), as `spec.md` in the card directory | `/coop:plan` |

Short or full, the design has an **Approaches** part: the two or
three ways you considered building it, what each trades off, which one
they picked, and why. They pick in the conversation, before you write
the design.

**A small change.** State the short design in the conversation, then ask
whether to implement it now. Never implement before your partner says yes.
After the yes, invoke `/coop:tdd` (with the card's slug), which does the
work in this session with no plan. If they'd rather leave it, the card
stays in the inbox for later.

**A project.** Write the full design to `spec.md` in the card directory,
run the builder check, get their approval, then invoke
`/coop:plan <slug>`.

If it grows mid-task, stop, say so, and step up a size.

If this is really several independent projects, say so, agree on an
order, and brainstorm them one at a time.

## The Written Design

Write a plain document a talented builder in the domain could plan
from without going back to your human partner. Cover:

- intent and the why
- goals, non-goals, anti-goals
- constraints
- approaches (above)
- the parts of the how they decided, as they decided them
- what's left to the builder

For a small change, the short design covers the same points in a line
or two each and stays in the conversation: no `spec.md`, no builder
check.

**Where it goes:** `spec.md` in the card directory, the one
`coop work path <slug>` printed. Your human partner's preferences
override it.

**Builder check** (for a project): dispatch a fresh subagent with
`builder-check-prompt.md` in this directory, giving it the full path to
`spec.md`. When you tell your human
partner you're writing it up, say a reviewer will read it first and you
may come back once with a few questions. Don't hand over the document
until the check is back. Sort what the builder asks into three piles:

- **Answered already** by the conversation or the project: put the answer
  in the document.
- **Minor:** a sensible builder could settle it without changing what gets
  built. Settle it yourself and mark it in the document as your call.
- **Theirs:** only your human partner can answer it, and the answer changes
  what gets built.

Bring the "theirs" pile in one message, most important first. Update the
document with their answers, then hand it over with a short list of the
calls you made so they can check those while reading. That's the only
round of questions the check produces. Without a subagent tool, read the
document as that builder yourself.

## Later Scope

Before this skill ends, whichever way it ends — and before any hand-off
to `/coop:plan` or `/coop:tdd` — put to your partner anything agreed as
"later", or out of scope but still wanted. **File nothing on your own**:
a card is work they will later pick up cold, so they choose which of
these become one. Merge duplicates, leave out what an open card already
covers (`coop work ls`), then group the rest by what would be picked up
together — one feature, one subsystem, built in one sitting — so each
item is a piece of work, not a bullet: every card costs a session of its
own. Related is not enough: a group they would want to park or finish
half of is two items. Something that belongs with a card `coop work ls`
shows as `inbox` joins that card instead of becoming its sibling. List
the items numbered: what and why in a line, the parts under it when it
has several, and your recommendation, `card`, `note <slug>` (join that
inbox card) or `skip`, with the reason in a few words. Ask which to
file: numbers, `all`, `none`, or "as recommended". Put the list in the
same message as the design approval or hand-off question when one is
still open, rather than a round of its own. For each new card they
pick, run
`coop work add "<what and why>" --title "<short title>" --from <slug>`
when this session has a card, and the same without `--from` when it has
none; it prints the new card's slug. Then, once per part of a card that
has several — and for an item joining an existing inbox card, this
alone — run `coop work note <slug> "<the part, in a line>"`. `note`
refuses a card past inbox; file that item as a card instead. Say in a
line what you filed or added to. One they turn down
is dropped, not filed for later. With nothing to list, ask nothing. A
non-goal nobody wants is never listed; it stays in the design.

This is about later scope only. The card this brainstorm is *for* is
still created without asking, as above.

When it ends without handing off, because your partner would rather
leave the card for later, mark this session finished as the last thing
you do, with one command run on its own: `coop work finished`. It tells
coop's session list there is nothing left to do here, and your partner
typing into the session again clears it. When it hands off to
`/coop:plan` or `/coop:tdd`, don't: that skill marks the session when it
ends.

<HARD-GATE>
Nothing gets built until your human partner approves the design: the
short one for a small change, the full one for a project. Never
implement before your partner says yes.
Building includes writing product code, scaffolding, installing
dependencies, creating projects, and invoking an implementation skill.
Reading and exploring are fine.

Two exceptions. If they opted out of the questions, the skill is done
and the gate goes with it. A spike they said yes to may be built; it
stays labeled throwaway, and keeping what it produced is a new request
that comes back through this gate.

After the design is approved, the next step for a project is the plan:
invoke `/coop:plan <slug>` and no other skill. For a small change it is
`/coop:tdd`, and only after they've said yes to implementing it.
</HARD-GATE>

## Red Flags

| Thought | Reality |
|---------|---------|
| "I'll offer a menu of what they might want" | Options steer. Ask them to describe it first. |
| "I'll fill in sensible defaults" | Good. Say them out loud. A default they never heard is one they couldn't reject. |
| "I've answered their questions, so I'll write the doc" | Lay out the approaches first, in a message of their own (or, when nothing was open from the start, in your first message's short design). |
| "I should explain the process first" | Ask your question. The process shows itself. |
| "They said 'sounds good' to the idea" | Approval covers what you showed them. A design you haven't written isn't approved. |
| "The small change is approved, so I'll build it" | Approving the design isn't a yes to implement. Ask. |
| "The spike works, I'll keep building on it" | Keeping it is a new request. Back through the gate. |
| "We agreed to do that later" | Then file it (with `--from` if there is a card) before you finish, or it's lost. |
