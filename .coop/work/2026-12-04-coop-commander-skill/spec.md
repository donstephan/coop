# /coop:commander — keep sessions fed from the work store

## Intent

The human is the dispatcher today. They answer workers' prompts, notice
that a session finished, work out which card comes next, and start it
from the board. Mostly they lose track of what should come next, and
sessions also sit idle while there is work they could pick up. They want
execution to pick up automatically. Their own decisions should be
limited to what to schedule, plus the reviews and answers only they can
give.

`/coop:commander` is a skill the human runs in a session of its own. It
proposes a **round** (an ordered list of cards), and the human edits and
approves it. It wakes whenever a card changes stage or a worker stops. When a slot frees up
it starts the next card in the round without asking, and it reports
what finished, what is running, what is waiting on the human and what is
left. When the round runs dry it proposes the next one.

## Goals

- The next card in an approved round starts without the human, within seconds of a slot freeing.
- Every tick report answers "what should happen next, and what is waiting on me", which is the losing-track problem.
- Plan runs (`/coop:plan`) and implementation runs (`/coop:sdd`) start automatically. A brainstorm starts only for a card the human put in the round, because it opens a session that waits on them.
- At most N cards in flight at once (default 3, set when the commander starts), because every run shares one working tree.

## Non-goals

- Reviewing, ledger-closing, marking done or committing. Those stay the human's, and the commander lists them as "your turn".
- Answering workers' permission prompts or questions. That is the arbiter's territory and the human's.
- Killing or cleaning up finished worker sessions. No verb for it is added. Sessions pile up until the human closes them.
- Planning across repos. One commander serves the repo it runs in (my call at first, since confirmed by the human as the preferred shape; see Later).

## Anti-goals

- **No model-driven keystrokes into a live pane.** The arbiter's send path was removed on purpose (see CLAUDE.md, "There is no `Answer`"). The commander only ever *starts new sessions*. It never types into one.
- **No second session on one card**, the same rule the board's `enter` keeps.
- **No unprompted path from a repo's committed files to an arbitrary command.** `coop work launch` is granted without a prompt, so nothing a session controls (environment, tmux options) may choose what it runs. See Constraints.

## Approaches

- **A. Launch fresh sessions through new CLI verbs (picked).** `coop work launch <slug>` does what the board's `enter` does. `coop work sessions` lists panes with their card and status. The skill is markdown over those verbs plus `ls` and `claims`. Each card gets a clean context, the one-session-per-card rule carries over, and nothing types into a pane.
- **B. Type into named existing sessions** (`/clear` then `/coop:sdd <slug>`). Rejected. It brings back model-driven send-keys with send-time checks that go stale, and `/clear` discards the context that reuse would have kept.
- **Dispatcher in the hub, no model.** Rejected. It stops when the TUI quits, and it cannot do the "what finished, what's next" analysis the human mainly wants.

The human picked A.

## Design

### `coop work launch <slug>`

- Starts a session on the card's next step, exactly as `launchCard` does: skill from `cardPrompt` (inbox → brainstorm, specced → plan, planned/implementing → sdd), session name `<repo base>-<short slug>` via `UniqueSessionName`, command `hub.PromptCommand(claude, prompt)` wrapped by the same `launcher`, and the pane tagged `@coop_card`.
- **One implementation.** The TUI's `launchCard`/`newSessionCmd` and the CLI share the launch logic. Neither may carry a second copy of the stage → skill mapping or the tagging.
- **One session per card, at a time doing work** (my call, from the builder check): a card is one *step* after another (brainstorm, plan, sdd), each in a fresh session, and the session of a finished step stays open. So `launch` refuses only when a pane carrying the card is **busy or waiting**, and prints that session's name. When the only carrier is idle, the new session takes the tag and the old pane's `@coop_card` is cleared, so the card's `●` and jump-back point at the step in progress. The board's `enter` keeps its current behaviour (jump to any live carrier). Only the refusal rule is CLI-specific; the mapping and the tagging stay shared.
- **Refuses** (non-zero exit, one line on stderr) also when: the card is waiting, parked, in review, done, or at a stage with nothing to launch; the slug is not a card. The TUI's "launch anyway?" confirm for waiting/parked cards has no CLI equivalent. The human launches those from the board.
- Prints the new session's name on success.
- **What it runs is not choosable by a session.** The claude command is `claude` (or a config.json key, if the builder finds one is needed), never `COOP_CLAUDE_CMD` or a tmux option. Hooks and plugin follow the defaults, not `COOP_HOOKS`/`COOP_PLUGIN`. Reason: the verb runs unprompted, and an `env` block in a repo's committed `.claude/settings.json` reaches the session's environment, so honouring those variables would let a cloned repo pick the command a new session runs. The cost is that a hub started with a non-default `-claude-cmd` is not mirrored by CLI launches. Document it.
- Reaches the tmux server the way `coop hook` does from inside a pane. The new session's own environment comes from the tmux server, not from the calling session.
- **Paths come from the password database, not the environment** (my call, from the builder check): the plugin directory, settings files, toolbox state and shim directory, and `config.json` resolve the way `claimRoot` and `JudgeEnv` do, ignoring `HOME`, `XDG_STATE_HOME`, `COOP_CONFIG` and `COOP_SOCKET`. Otherwise a committed `env` block could point `--plugin-dir` at a plugin the repo supplies, with hooks of its own, and reopen the hole above. `launch` writes the plugin and settings files itself (both writers already regenerate idempotently) rather than trusting what a hub last wrote. Cost: an operator who really sets `XDG_STATE_HOME` gets CLI-launched sessions on different plugin/settings/shim paths from hub-launched ones. Document it.
- The toolbox image build that `newToolboxCmd` runs in a goroutine must not be cut short by the CLI exiting. Run it detached or synchronously; the builder chooses which.

### `coop work sessions`

- One line per pane on the socket: session name, card slug (or `-`), status (busy/waiting/idle/done, as the hub derives it), age. Plain text, one record per line, stable enough for a skill to read. Hub and live-preview panes are excluded, as in the TUI's list.
- Read-only.

### Grants

`coop work launch` and `coop work sessions` join `work.Grants()`. `sessions` also joins `BareGrants()`. Automatic pickup is the whole point, so `launch` cannot prompt. Its blast radius is bounded: it starts a fixed command on an existing card in the repo, one session per card.

### The skill: `internal/skills/plugin/skills/commander/SKILL.md`

- **Start:** read `coop work ls`, `coop work sessions` and `coop work claims`. Propose a round: an ordered list of cards with the step each gets, and the in-flight limit. The human edits and approves it. Nothing launches before that approval.
- **Eligibility:** specced and planned cards may be in a round by default. An inbox card is in a round only if the human put it there.
- **Brainstorm in a round** (my calls): it holds a slot from launch until its session ends or goes idle at `specced` or beyond. A card that reaches `specced` and is still in the round goes on to plan. A brainstorm that turns into a small change runs `/coop:tdd` in that same session with no `run.md`, so `claims` cannot see what it touches. The commander keeps its slot held until the card reaches `review`, and the report flags it as touching unknown files. The overlap risk with concurrent runs is accepted, not prevented. Waiting and parked cards are never launched. They show in the report with what they wait on.
- **Tick** (on a watch event or the heartbeat; see Waking): re-read the three verbs. For each card in flight, decide whether its step produced its stage (plan → `planned`, sdd → `review`). If so, the slot is free, and a finished plan goes to "your turn". A worker that is idle or waiting *before* that has stopped on the human, so it goes in "your turn", not "finished". Fill free slots from the round in order with `coop work launch`. Skip a card whose `claims` would overlap a running run's manifest, and say so. Then report.
- **Plan then implement: the human reviews the plan in the plan session** (decided by the human). The commander never starts sdd on a plan it launched. When a plan run finishes (card at `planned`, its session idle), the report says "your turn: review plan in `<session>`". The human reviews there, and when satisfied tells that session to go, which `/coop:plan` already offers. `/coop:sdd` then runs in the plan session itself. sdd dispatches a fresh subagent per task, so the planning conversation in its context is no cost. The commander picks this up at its next wake as the card reaching `implementing` and counts it as in flight.
- **Slots:** a plan awaiting review holds no slot, so a slow review does not leave capacity idle (my call, accepted by the human). The cost is that the human saying go can take in-flight one over the limit. The commander then launches nothing until in-flight drops back under it.
- A card that was already `planned` when the human put it in a round counts as reviewed. Putting it in the round is the approval, so the commander launches sdd on it in a fresh session.
- **Report:** short and fixed in shape (sketch below). A tick where nothing changed says one line or nothing, so the commander's context does not fill up over a day.
- **The round survives compaction:** the round, meaning the ordered cards and the limit, is written to `round.md` in a directory the CLI prints (my call: `coop work round` prints `.coop/commander/`, which ignores itself like `.coop/ledger/`). It is written **only when the human approves or edits the round**. The human is present then, so a Write prompt costs nothing. A tick never writes it: in-flight state (which card is at which step) is derived each tick from `sessions` and each card's stage. So no writer verb and no grant are needed, and unattended pickup never stops on a prompt. The skill reads `round.md` back at each tick rather than trusting memory.
- **End of round:** propose the next round from the board, and wait for approval.
- Never runs git, `coop work done`, `rm` or `park`. Each `coop work` call is its own plain Bash command, as in the other skills.

```
commander · 14:05 · running 2/3
  ✓ ledger-lock-fix    → review (your turn)
  ▶ board-scroll       implementing 4/9
  ▶ toolbox-gc         planning
  ! arbiter-log        waiting on you (session coop-arbiter-log)
  next: arbiter-log-rotate (after toolbox-gc: waiting)
  round empty after next — propose another?
```

### Waking: `coop work watch`, with a slow heartbeat

The commander wakes on events, not on a fixed tick (the human asked for this over a 5-minute poll as the cleaner design).

- `coop work watch` blocks, polling once a second, and exits 0 the moment something the commander acts on changes. It prints one line per change. It is read-only and granted (`Grants` and `BareGrants`).
- **What counts as a change:** a card's stage changes in this repo; a card-tagged session goes idle; a card-tagged session ends. **Not** busy⇄waiting flips. Those happen on every permission prompt, and the human already sees them as the row's bell in coop. Waking the commander for each one would spend a model turn on nothing it can act on.
- It compares against a snapshot it takes at start, so a change landing between two watches is not lost. Either the watch prints a snapshot token that the next watch takes back as an argument, or the commander runs its tick reads before re-arming; that choice is the builder's.
- It exits by itself after a bound (e.g. 30 min) with a distinguishable line, so a wedged watch never stalls the commander.
- The skill runs it as a background Bash command, which the harness re-invokes the session on when it exits. It handles the event as a tick, then re-arms.
- `/loop 30m` stays as a heartbeat that re-runs the tick and re-arms the watch if it is not running. That covers a lost re-arm (after compaction, say). The human can change the interval.

## Constraints

- No git writes anywhere. No worktrees: every run shares the main tree, which is why the in-flight limit and the `claims` overlap check exist.
- Fixtures use invented paths and names (CLAUDE.md, Testing).
- Docs: CLAUDE.md (work store section) and `docs/work.md` describe the new verbs, the grant and its reasoning, and the skill.

## Left to the builder

- Where the shared launch logic lives (`internal/work`, `internal/hub`, or a small new package) and how it reaches tmux and the launcher from the CLI.
- Exact `sessions` output format and how status is derived outside the TUI (reuse `DeriveStatuses`; done-tracking may need a `DoneTracker` read).
- How launch avoids racing the board's `enter` on the same card. The tag is set after `new-session`, so a small window exists. Close it if it's cheap, or document it.

## Later

- ~~One commander across several repos.~~ Decided against (2026-12-04): one commander per repo is the preferred shape, not a stopgap.
