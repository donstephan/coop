# Codex sessions in coop

## Intent

coop runs and watches Claude Code sessions. This adds OpenAI's Codex CLI as
a second provider, so a session can be either one.

The why, in Don's words: Claude usage runs out even on the top plan, and an
OpenAI account would help balance that. So the point is being able to put
real work on Codex, not only to see a Codex row. Getting a second opinion
from a different model came up too; Don will do that by hand, and it is out
of scope here.

## Goals

- Start a Codex session from coop and have its row tell the truth: working,
  waiting, done, idle.
- Run the workflow skills on Codex, so a card can be brainstormed, planned
  or implemented there, including finishing an `sdd` run that Claude left
  halfway.
- Use the repo's toolbox from Codex without a prompt on every command.
- Someone with only Claude installed sees no difference at all.

## Non-goals

- Switching providers automatically, or reading how much quota is left.
- Moving a conversation between providers. A card moves; a chat does not.
- Running the commander *on* Codex.
- Asking one provider to review the other's work.
- Providers other than these two. Don't build a plugin system; two named
  providers is enough.

## Anti-goals

Any of these makes it a failure even if it works:

- coop edits `~/.codex/config.toml`, or any Codex setting of the user's.
  (Codex itself writes trust decisions there when the user makes them. That
  is fine.)
- coop passes `--dangerously-bypass-hook-trust`, or pre-writes a trust
  hash. Trusting the hooks is the user's call.
- coop's hooks run in Codex sessions coop did not start.
- A command is approved without a prompt on an assumption that has stopped
  holding.

## Approaches considered

Codex has hooks much like Claude Code's. The question was how coop gets its
hooks and skills into a Codex session.

- **A. Launch flags (chosen).** Hooks go on the command line with `-c`;
  skills are linked from `~/.agents/skills`. Closest to how Claude sessions
  work today, and Codex sessions started elsewhere are left mostly alone.
  Costs: the skills are listed in every Codex session, and `codex --help`
  marks `-c` deprecated (it works in 0.175; OpenAI's docs do not call it
  deprecated).
- **B. A Codex plugin.** One package for hooks and skills, but the hooks
  would run in every Codex session and a coop upgrade probably means a
  reinstall. Not tested.
- **C. A separate `CODEX_HOME`.** Fully isolated, but a second login,
  settings and history to keep in step.

## What we know about Codex 0.175

Tested on this machine on 2026-12-09, against a fake local model and then
once on the real account, unless marked *docs* (from OpenAI's docs) or
*untested*.

Launching:

- `codex --no-daemon -c 'hooks.<Event>=[{hooks=[{type="command",command="…",timeout=5}]}]' … '<prompt>'`
  works. `codex fork` also takes `--no-daemon` and `<SESSION_ID>`.
- `--no-daemon` is required. Codex otherwise uses a shared background
  server; the one running here has no `TMUX_PANE` and no shim directory on
  its `PATH`.
- With it, hooks run as children of the session's own process, with the
  right `TMUX` and `TMUX_PANE`.
- Codex runs the model's commands through a login shell by default. With a
  `.profile`/`.bashrc` that puts another directory first, a shimmed command
  ran the **host's** copy. `-c allow_login_shell=false` fixed it: the shim
  ran.
- `pane_current_command` is `codex`.
- The first launch in a folder asks to trust the folder. The first launch
  with new or changed hooks shows "Hooks need review". Trust is stored per
  event as a hash of the hook's definition, under one key for all hooks
  passed by flag, so changing the command string asks again.

Hook events (stdin JSON has the same `hook_event_name`, `session_id`,
`cwd`, `tool_name`, `tool_input.command` fields Claude sends):

| Event | When | Meaning for the row |
|---|---|---|
| `SessionStart` | with the first prompt, not at launch; `source` is `startup`, `resume`, `clear`, `compact` or `fork` (last four: *docs*) | as for Claude |
| `UserPromptSubmit` | a prompt is sent | busy |
| `PostToolUse` | a tool finished | busy |
| `PermissionRequest` | about 0.1s before the dialog is drawn | waiting |
| `Interrupt` | esc mid-turn, and also esc on an approval dialog | idle |
| `Stop` | the turn ended | idle |
| `SessionEnd` | `/quit` | clear |

- There is no `Notification` or `PermissionDenied` event. `Interrupt` fills
  a gap Claude has.
- `Interrupt` and `SessionEnd` allow a timeout of 3 seconds at most (*docs*).
- Printing nothing and exiting 0 was fine on every event, `Stop` included.
- `SessionStart` accepts the same `hookSpecificOutput.additionalContext`
  JSON, and the model saw it.
- `PermissionRequest` accepts
  `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
  and then shows no dialog.

Subagents run in the same process and pane, with the parent's `session_id`
and an `agent_id` of their own. A subagent fires `UserPromptSubmit`,
`PostToolUse` and `SubagentStart`/`SubagentStop`, but no `SessionStart` and
no `Stop`.

Title: `⠋ <topic> | <repo>` while working (a braille spinner),
`[ ! ] Action Required | …` alternating with `[ . ] Action Required | …`
while a dialog is open, no prefix when idle.

Sandbox: Codex runs the model's commands in a sandbox that blocks unix
sockets, so `docker` and `tmux` fail inside it. That breaks every toolbox
shim, and the `coop work` verbs that talk to tmux (`finished`, seen). Verbs
that only touch files work. A command the model asks to run "with escalated
permissions" goes through `PermissionRequest` and, once approved, runs
outside the sandbox. Told so in its context, the real model asked on its
first try; the hook approved `go version` and it ran in the toolbox
container.

Skills: loaded from `.agents/skills/` in the repo and from
`~/.agents/skills/`, through symlinks (all tested). A first prompt of
`$<skill-name> <args>` runs the skill. Pointing `skills.config` at a path
does not load it.

Dialog: pressing a digit answers it at once.

Transcript: `~/.codex/sessions/YYYY/MM/DD/rollout-<time>-<session id>.jsonl`.
Lines of `"type":"turn_context"` carry the model. `event_msg` lines whose
payload is `token_count` carry `info.last_token_usage.input_tokens`, which
already includes cached tokens. OpenAI says the format is not stable.

## The design

### Which providers are available

At startup the hub looks for `claude` and `codex` on `PATH`, once.

- Only one found: everything uses it and nothing asks.
- Both found: coop asks, as below.
- Neither found: coop starts anyway, and starting a session says what is
  missing.

The Codex command gets a flag and environment variable beside `-claude-cmd`
/ `COOP_CLAUDE_CMD`, carried to the hub the same way, and the lookup is on
each command's first word. It must be possible to turn Codex off with it:
`scripts/e2e-smoke.sh` has to behave the same on a machine that has Codex.

### Choosing one

Don decided that `n` is where you choose. The exact keys are our call.

`n` picker, with both installed:

```
new session   [claude]  codex     tab switches
> coop
  sprocket-v2
+ add new repo
```

`enter` starts the highlighted provider, including after adding a repo. The
choice starts on Claude and is remembered until the hub exits.

Board `enter`, when it would start a session, with both installed, asks in
the footer the way its other confirms do:

```
start with claude or codex?   c claude · x codex · esc
```

`enter` there takes the remembered choice. It comes after the waiting/parked
confirm, when there is one. Jumping to a card's open session never asks.

`d` uses the same provider as the row it copies (`codex fork <id>`).

With one provider installed, neither the picker line nor the footer question
appears.

### Rows

- A row running Codex carries a dim `codex` tag; Claude rows look as they do
  now. The tag must not push out the status glyph or the title, and gives
  way first when space is short.
- coop records a session's provider on its pane when it starts it. A pane
  without that record whose command is `codex` counts as Codex.
- Preview, digit answers, `x` and the `s` column work as for Claude. Digit
  answers need `codex` in the default allowed commands.
- Status prefers the hooks and falls back to the title, as now. The fallback
  learns `Action Required` as needs-input; the spinner rule already fits.
- A subagent's events (those with an `agent_id`) must not leave a row wrong.
  Its approval dialog still reads waiting, and clears once answered. Apart
  from that they change nothing, since a subagent that outlives its parent's
  turn would otherwise turn the row busy with no `Stop` to end it.
- The `s` column reads the Codex transcript. Anything missing or unfamiliar
  is blank, never `0k`. Session ids come from a pane option any process can
  write, so check the shape before using one in a file path or pattern.

### Launching

A Codex session's command is the Codex command, `--no-daemon`,
`-c allow_login_shell=false`, one hook flag per event in the table, and the
toolbox `PATH` prefix as today. The login-shell flag is not optional: the
pre-approved commands below rest on a command's name meaning its shim. `-hooks=false`
drops the hook flags. Claude's `--settings` and `--plugin-dir` never go on a
Codex command.

The hook flags name the running binary and must stay the same from launch to
launch, because any change makes the user review them again. So nothing
per-repo or per-session goes in them.

The hook command tells `coop hook` that it is Codex calling.

### Session note

A Codex session gets the toolbox and work notes Claude sessions get, at
`SessionStart`, plus a short paragraph: these commands need to run outside
the sandbox, so ask for escalated permissions on the first try. It lists the
repo's shimmed commands and the `coop work` verbs that talk to tmux. Any
skill named in a note is written the way Codex invokes it.

### Pre-approved commands

> **Changed during implementation.** Review found ways round the rules below,
> so what was built approves less. Where they differ, this wins:
>
> - The only `coop work` verbs approved are `finished`, `sessions` and
>   `status`, and only when `coop` on `PATH` is coop itself. The rest either
>   run inside the sandbox without asking, or ask.
> - The list is carried in the session's own launch command
>   (`COOP_CODEX_GRANTS`), not in a file, so a later launch can't widen it.
> - Toolbox commands are approved only while the toolbox is on and
>   `.coop/toolbox.json` and `.coop/tools.Dockerfile` are as they were at
>   launch.
> - "In the repo's container" doesn't contain an approved command: every
>   toolbox container shares the host's `/tmp`, and coop's tmux socket with
>   it.

Claude sessions get a list of commands they may run without asking. Codex
has no per-session way to pass one, so `coop hook` answers
`PermissionRequest` with "allow" when **all** of these hold, and otherwise
prints nothing and the dialog appears as normal:

1. It is a Bash request and the command is one simple command: plain words
   and quoted strings only. Anything with `;`, `&`, `|`, a redirect, a
   substitution, a variable, a glob, a leading `VAR=`, a newline or a path
   in front of the command name is never approved. When in doubt, don't
   approve.
2. Its leading words match an entry in the list a Claude session in that
   repo would be launched with: the repo's shimmed, `allow`ed toolbox
   commands and the granted `coop work` verbs.
3. For a toolbox command, the session really has that repo's shim directory
   on its `PATH` and the shim exists.

The list is fixed when the session is launched and read from coop's own
state directory, under the password database's home. It is never read from
`.coop/toolbox.json` at the moment of asking: that file is in the workspace,
so a session could edit it and approve itself.

An approved request never marks the row waiting.

`coop work done`, `rm` and `park` must ask on Codex as they do on Claude, and
leaving them off the list is not enough. They only write files in the repo,
so inside Codex's sandbox they would run with no request at all. In a Codex
session those three therefore refuse when they are running inside the
sandbox, with a message saying to ask for escalated permissions. That
request then shows the user a dialog. It guards against a slip, not against
a session determined to get round it.

Say this plainly in the docs: an approved toolbox command runs **outside
Codex's sandbox**, in the repo's container. `go test` runs whatever is in
the tree, with the container's network and mounts. Claude sessions already
work this way, but on Codex it gives up a protection Codex has by default.

### Skills

Codex gets every `/coop:*` skill except `commander`, which depends on Claude
Code's `/loop`.

- They are named `coop-brainstorm`, `coop-plan` and so on, because Codex has
  no plugin prefix and a bare `plan` would collide with anyone else's.
- They come from the same embedded files, rewritten as they are written out:
  the name, and each `/coop:<name>` becomes `$coop-<name>`. There is no
  second copy of a skill to maintain.
- coop writes them under its state directory and links each into
  `~/.agents/skills/`. It replaces only links that point into its own
  directory; anything else with that name is left alone and reported.
- This happens at hub start and in `coop work launch`, only when Codex is
  available, and not under `-plugin=false`.
- A card's step starts with `$coop-<step> <slug>` as the first prompt.
- Skills that use subagents use Codex's when it has them, which 0.175 does
  by default, and otherwise do the work in the session. The skills should
  say so. A whole `sdd` run on Codex is untested; it is in the hand check.

### Arbiter

Nothing to do. The arbiter is being removed first
(`2026-12-09-remove-arbiter`), and this card waits on that one.

### Commander

The commander runs on Claude and can start cards on Codex.

- `coop work launch <slug>` takes an option naming the provider. Without it:
  Claude, or Codex if that is the only one installed. Naming one that isn't
  installed is an error, not a fallback.
- A line in `round.md` may name a provider after the step:
  `2026-01-01-some-card sdd codex`. Lines without one mean the default, so
  existing files still read.
- `coop work status` shows the provider where a line names one, so the
  commander knows what to pass.
- The commander's skill says: propose Claude unless told otherwise, and use
  what the round says.

`launch` runs unprompted from inside sessions, and the rule stays that
nothing a session controls may choose what it starts. The provider is one of
two fixed words that map to the plain commands `claude` and `codex`.

### Moving a half-finished card

No new machinery. Close the Claude session, press `enter` on the card,
choose Codex. `sdd` already resumes from its progress file. coop keeps
refusing a second session on a card that has one open.

## Accepted gaps

- A Codex session sitting on the folder-trust or hook-review screen reads
  idle, because hooks haven't started. A card the commander launches into an
  untrusted folder waits there until someone looks.
- Until the hooks are trusted, rows run on the title alone.
- `d` on a Codex session that has had no prompt yet is refused: there is no
  session id until the first one.
- With login shells off, anything the user's shell startup files add is not
  there for the model's commands in a Codex session, beyond what coop's own
  environment already carries.
- The skills show up in Codex sessions started outside coop. They work
  there, with prompts.
- An OpenAI change to `-c`, the title or the transcript degrades a row or a
  column. It should never stop a session starting.

## How we'll know it works

- Unit tests follow the repo's rules: no real tmux, no real Codex, no paths
  from a real machine.
- The command check in "Pre-approved commands" is tested hardest, including
  a table of commands that must not be approved.
- `scripts/e2e-smoke.sh` still passes, with and without Codex installed.
- By hand, once: start a Codex session with `n`; see working, waiting, idle;
  answer a dialog with a digit; run a toolbox command without a prompt; take
  a card to Codex from the board; resume a half-finished `sdd` run there.
- `CLAUDE.md`, `README.md`, `docs/work.md` and `docs/toolbox.md` cover it.

## Left to the builder

Package and type names, how the launcher is split between providers, pane
option names, the shape of the launch-time list on disk, flag spellings, how
`status` prints a provider, and where the tag sits on the row.
