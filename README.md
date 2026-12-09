# coop

**TL;DR** — Running several Claude Code sessions at once and losing track of
which one is waiting on you? `coop` is a tmux TUI that shows all of
them in one place: a status list (needs input / done / working / idle), a
live preview of the selected session, and one-key jumps in and out.

```bash
go build -o ~/.local/bin/coop ./cmd/coop
coop
```

## Why

Each Claude Code session sits in its own terminal, and the one that needs
your attention is never the one you're looking at. coop gives you a single
screen where:

- every session's state is visible at a glance — and a session that just
  finished shows `done` until you've looked at it, so fresh answers stand
  out from long-idle sessions
- the session list sits on the left; the right half is a **live view** of
  the selected session — real, scrollable, clickable
- `Tab` jumps straight to the next session that needs input, `Enter` puts
  your keyboard in the live view, `Shift+←/→` hops between list and view
- you can answer a numbered dialog (`❯ 1. Yes`) without leaving the
  dashboard — just press the digit

Two things run alongside that: the **[toolbox](#toolbox)**, which gives
each repo its command-line tooling out of a container so sessions stop
reaching for — and installing things on — your host, and the
**[work store](#work-store)**, which keeps the units of work themselves —
ideas, specs, plans, follow-ups — in the repo, with the skills that move
them along shipped in every session coop launches.

## Quick start

1. Build and run (needs Go and tmux ≥ 3.2):

   ```bash
   go build -o ~/.local/bin/coop ./cmd/coop
   coop
   ```

   Run it from any terminal — coop starts its own tmux server and lands you
   in the dashboard (the `roost` session). Your personal tmux.conf is left
   untouched; coop uses a dedicated socket with its own settings.

2. Press `n` to create a session: pick a repo, and a fresh `claude` starts
   in its own tmux session.

3. Watch the list. When a session shows `input`, hit `Tab` to select it and
   answer a dialog with a digit right from the list — or `Enter` to put
   your keyboard in the live view and type freely. `Shift+←` brings focus
   back to the list.

Tip: the `n` picker's last row is `+ add new repo` — pick it, type a path,
and the repo is written to `~/.config/coop/config.json` before the session
starts. You can also fill the list in by hand:

```json
{
  "repos": ["~/proj/foo", "~/proj/bar"]
}
```

## Codex

If `codex` (OpenAI's Codex CLI) is on your `PATH` beside `claude`, a session can
be either. The `n` picker shows `[claude]  codex` above the repos; `tab`
switches, and `enter` starts the highlighted one. The choice starts on Claude
and is kept until the hub exits. The board's `enter` asks `c` or `x` when it
would start a session. With only one of them installed nothing asks, and with
only Claude nothing changes on screen.

A Codex row carries a dim `codex` tag and shows working, waiting, done and
idle like any other. Digit answers, `d`, `s` and the live view work too.

Codex asks you twice the first time. Once to trust the folder, and once to
review coop's hooks ("Hooks need review"). Say yes to both: coop never edits
`~/.codex/config.toml` and never skips either prompt. Until the hooks are
trusted a row runs on the pane title alone. Commands the repo's toolbox
allowed at launch run without a prompt, until `.coop/toolbox.json` or
`.coop/tools.Dockerfile` is edited; see
[docs/toolbox.md](docs/toolbox.md#codex-sessions).
The `/coop:*` skills are there as `$coop-brainstorm`, `$coop-plan` and so on
([docs/work.md](docs/work.md)), linked into `~/.agents/skills`.

## Keys

| Key | Action |
|-----|--------|
| `↑/↓` or `k/j` | select session |
| `Tab` | jump to the next session needing input (cycles) |
| `Enter` | focus the live view of the selected session |
| `Shift+←/→` | switch between the session list and the live view |
| `0-9` | pass the digit to the selected session (answers dialogs; otherwise lands in the input box) |
| `Backspace` | pass backspace to the selected session (erase a stray digit) |
| `/` | start a slash command in the selected session (types `/` there, then focuses the live view) |
| `n` | create a new session (repo picker; its last row adds a repo to the config) |
| `d` | duplicate the selected session: a new session resuming its conversation as a fork (`claude --resume <id> --fork-session`), so the two continue independently. Needs the hook-published session id. |
| `w` | work board: every repo's open cards; `enter` on one starts a session on its next step (see [docs/work.md](docs/work.md)) |
| `s` | cycle the right-hand stat column: off → context → model |
| `pgup`/`pgdn` | scroll the footer message box when a message overflows it |
| `x` | kill the selected session (`y` confirms, `esc` cancels) |
| `q` | quit (`y` quits, `k` kills all sessions & quits, `esc` cancels; `ctrl+c` quits immediately). `k` asks again if sessions are still working. |
| `?` | toggle the full key list in the footer |

Every key coop sends on your behalf — the digits, backspace, and
the `/` that starts a slash command — refuses unless the pane is running
an allowed command (`-allowed-cmds`, default `claude,node,codex`), so a dead
claude's shell never receives stray keystrokes.

## Toolbox

Sessions run commands. Left to itself, a Claude Code session runs them
against whatever happens to be on your host — the Go you installed two
years ago, a `python3` missing the library the repo needs, a
`terraform` a minor version off. And when something *is* missing, the
obliging thing for a session to do is install it, on your machine,
where it stays.

The toolbox moves that side of the work into a container the repo
declares for itself. **One container per repo**, holding that repo's
tooling; the session calls those tools by their plain names and never
knows the difference.

### What it looks like from inside a session

Nothing. That's the design. Claude types

```
go build ./cmd/coop
```

and that is the exact string that runs, the exact string the permission
prompt shows you, and the exact string in the transcript. What's
different is that `go` was found in a directory coop put first on the
session's `PATH`, holding a small script — a *shim* — that hands the
command to the repo's container.

The repo is mounted in that container **at its own host path**, not at
some `/workspace`, and the container runs as your uid. So a path is a
path: a stack trace, an absolute path in a config file, and the file
claude then opens with `Read` all name the same thing, and files the
container writes belong to you.

### What happens, in order

1. **You start a session** (`n` in the TUI). coop works out which image
   this repo resolves to, reads the list of commands it should shim,
   writes one shim per command into a per-repo directory, and puts that
   directory first on the session's `PATH`. No container starts yet.
2. **The session runs a shimmed command.** *Now* a container starts —
   named `coop-tools-<repo>-<hash>`, so it's recognisable in
   `docker ps`. It's reused by every session on that repo.
3. **The container reaps itself.** It watches for work and exits once
   it's been idle (30 minutes by default), taking itself out of
   `docker ps` and out of your RAM. There is no daemon doing this and
   no state file tracking it — the container is its own PID 1.
4. **The next command brings it back**, about a second's hiccup on one
   command. Same path for a container you killed by hand, or a session
   older than the toolbox itself. You will never type a command to
   start or stop one.

### Zero config

Install docker, start a session, and you get `python3`, `pip3`, `jq`
and `curl` from a base image coop builds on your machine on first use
(nothing is pulled from a coop registry; there isn't one). `git`, `gh`
and `make` are *in* the image but deliberately not shimmed — a
container `gh` has none of your auth, and `make` would drive a build in
an image that ships no compilers.

The very first session on a machine has to build that base image, which
takes a few minutes and happens in the background while you're already
working — commands in that window still find the host's tools, and the
shims appear when the build finishes. If it fails, the reason is in
`~/.local/state/coop/toolbox/build.log` and the session carries on with
the host.

**With no docker installed, nothing about coop changes.** No shims are
written, `PATH` is untouched, and every command runs the way it did
before.

### Declaring a repo's own tooling

Two files, both in `.coop/` beside the code:

```dockerfile
# .coop/tools.Dockerfile — what's installed
FROM coop-tools:base
RUN pip install --no-cache-dir pymongo boto3
RUN apt-get update && apt-get install -y --no-install-recommends postgresql-client \
    && rm -rf /var/lib/apt/lists/*
```

```json
// .coop/toolbox.json — what's on PATH, and what stops prompting
{
  "commands": {
    "python3": { "allow": true },
    "psql":    {},
    "jq":      {}
  }
}
```

Installing a tool and shimming a tool are separate steps on purpose:
`pip install pymongo` makes it importable from a `python3` you already
declared, and you only add a `commands` entry for a new command a
session runs *by name*. The `commands` block is the **complete** list
for the repo — it replaces the image's own list rather than adding to
it, so one file tells you everything this repo shims. Leave it out and
you get the image's list, which is the zero-config path above.

The quick way to write both is to run **`/coop:init`** in any session
coop launched. It reads the repo's manifests, CI config and compose
file, asks you one question — all-in or tools-only — and writes the two
files, leaving `coop tools rebuild .` for you to run where you can see
the build output.

### Permissions: how the prompts stop

Because a shim doesn't change the command string, the way to stop being
prompted for a containerized tool is to allow the **bare name**. You
don't write that rule anywhere — mark the command and coop writes it:

```json
{ "commands": { "go": { "allow": ["build", "test", "vet"] },
                "gofmt": { "allow": true } } }
```

That becomes `Bash(go build *)`, `Bash(go test *)`, `Bash(go vet *)`,
`Bash(gofmt *)` in a settings file coop writes under its own state
directory and hands to the session with `--settings`. `allow` is
default-deny: anything declared without it is still shimmed and still
prompts.

**Nothing is written into your repo, and that's the point.** A rule in
a committed `.claude/settings.json` also reaches a `claude` somebody
starts outside coop — where there is no shim, and `Bash(go *)` now
means "run the host's Go, unattended, no prompt". The grant was made on
the assumption "bare name = container"; committing it carries the grant
somewhere the assumption doesn't hold. An injected file reaches exactly
the sessions coop launched, which are exactly the sessions that have
the shims.

coop goes one further and derives the rules from the shims that
actually **exist on disk**, not from what the file declares — so a
first session on a fresh clone, launched while the image is still
building, gets no grants rather than grants with the host's tools
behind them. A grant can't arrive before the tool it grants.

Both shims and grants are resolved when a session is created, so
**edits apply to your next session**, not the one you're in.
`coop tools grants` prints what a new session would get — the toolbox
rules, then the `coop work` ones every session gets — and says why
anything you marked `allow` is missing.

### Things that will surprise you once

- **`$HOME` in the container is not your home.** It's a coop-owned
  per-repo directory, so `go install`, `pip install --user`, `npm i -g`
  and `cargo install` all succeed and then can't be found from the
  host. `coop tools home` prints where they went, and a
  `README.coop-toolbox` sits in that directory explaining it. To make
  an install land on the host, mount the target: `{"mounts":
  ["~/.local/bin:rw"]}`.
- **All-in or all-out, per repo.** If the repo's compiler is in the
  container, its builds and tests belong there too. A split toolchain —
  `go test` inside, `go build` outside — is how you get a binary
  written somewhere you'll never look. (coop itself is all-in; see its
  `.coop/tools.Dockerfile`.)
- **Your shell's environment doesn't come along.** The container gets
  `TERM`, `LANG`, `LC_*` and `TZ` and nothing else. A variable a tool
  needs belongs in the overlay's `ENV`, where it travels with the repo.
- **The build context is `.coop/`, not the repo**, so `COPY` can only
  reach files next to the Dockerfile.
- **`tmux`, `docker`, `podman` and `coop` are never shimmed**, whatever
  a config says. coop runs those by bare name from inside monitored
  sessions, and a shim wouldn't fail loudly — it would quietly reroute
  coop's own plumbing.

Sessions coop launches are told the first two of these directly: on
every `SessionStart` — including after a compaction, 200k tokens in —
coop injects a short note listing the containerized commands and naming
the container `$HOME`. Nothing is written to your repo to make that
happen, and no session started outside coop sees it, since there the
note would be false.

### Commands

| Command | What it does |
|---|---|
| `coop tools ls` | Running toolbox containers |
| `coop tools up [repo]` | Start one now instead of on first use |
| `coop tools shell [repo]` | Interactive shell inside it |
| `coop tools stop [repo]` | Kill it (the next command restarts it) |
| `coop tools rebuild [repo]` | Rebuild the image with build output on your terminal |
| `coop tools prune` | Remove stopped containers and superseded images |
| `coop tools home [repo]` | Print the container's `$HOME` for that repo |
| `coop tools grants [repo]` | Print the permission rules a new session would get |

`[repo]` defaults to the working directory.

### Not a sandbox

The repo is mounted read-write, the container runs as your uid, `/tmp`
is shared, and a container joined to a compose network reaches whatever
that network reaches. Anything with code execution inside can rewrite
the repo. The docker socket is never mounted — that's the one line that
would make this much worse — but what you get is a **reproducible
toolchain and a clean host**, not isolation.

The full guide, including networks, extra mounts, going all-in and the
failure modes, is [docs/toolbox.md](docs/toolbox.md).

## Work store

Follow-ups get lost between sessions: "do this after that lands", the
review finding nobody fixed, the scope everyone agreed was for later.
coop keeps them as **cards** in `.coop/work/<slug>/`, one directory per
unit of work, and a card's stage is simply which files it has —
`task.md` (inbox), `spec.md`, `plan.md`, a run in progress, `done.md`.
There is no status field to fall out of date.

```bash
coop work add "footer goes stale on resize"
coop work add "revisit the gh shim" --after 2026-12-01-footer-goes-stale-on-resize
coop work ls
```

A card added `--after` another stays out of the way as *waiting* until
that one is done, then comes back by itself.

Cards resurface two ways: every session coop launches is told, at start and
after each compaction, how to capture a follow-up and what is open in its
repo, and `w` in the hub shows every repo's board.

Every session coop launches gets six skills that run the flow over the
store: `/coop:brainstorm` (what you actually want, and a card for it),
`/coop:plan` (a plan for a project), `/coop:sdd` (run the plan with a
subagent per task and one review at the end), `/coop:tdd` (a small
change, directly, test first), `/coop:debug` (root cause before any
fix, then the fix through `/coop:tdd`) and `/coop:ledger` (draft the commit
message and mark finished cards done). None of them ever runs a git
write command — you commit. Those sessions get a permission grant for
every `coop work` verb except `done`, which is there so capture runs
without a prompt; `done` asks. The verbs run with no arguments
(`coop work ls`, `claims`, `ledger`) get an exact-match rule beside the
wildcard one, so whether the wildcard covers a bare call never comes up —
though neither form has yet been exercised against a live `claude`.

The full guide — layout, stages, every verb, how a card moves through
the skills, and what to clean out of `~/.claude` if you used superpowers
or personal `sdd`/`ledger` skills before — is [docs/work.md](docs/work.md).

## Config

| Flag | Env | Default | Meaning |
|------|-----|---------|---------|
| `-socket` | `COOP_SOCKET` | `coop` | tmux socket name (`tmux -L`) |
| `-config` | `COOP_CONFIG` | `~/.config/coop/config.json` | the file below: repo list, tmux overrides, toolbox settings |
| `-claude-cmd` | `COOP_CLAUDE_CMD` | `claude` | the command a new session runs. Plain `claude` must be on `PATH` to be offered; anything else is taken at its word |
| `-codex-cmd` | `COOP_CODEX_CMD` | `codex` | the command a new Codex session runs. `off` disables Codex |
| `-hooks` | `COOP_HOOKS` | on | publish status through `coop hook` (see [How it works](#how-it-works)). `0` or `false` opts out, which drops those sessions to title-only status |
| `-plugin` | `COOP_PLUGIN` | on | inject coop's skills (`/coop:init` and the [work store](#work-store) skills) into new sessions. `0` or `false` opts out |
| `-allowed-cmds` | `COOP_ALLOWED_CMDS` | `claude,node,codex` | commands quick-send may target (`""` = never send) |
| `-done-ttl` | `COOP_DONE_TTL` | `5m` | how long a finished session shows `done` before decaying to idle (`0` disables) |
| `toolbox.enabled` (config.json) | — | on | `false` stops new sessions getting shims |
| `toolbox.engine` (config.json) | — | `docker` | container engine (`podman` works) |
| `toolbox.idle_timeout` (config.json) | — | `30m` | how long a toolbox container sits idle before exiting itself (`"0"` = never) |

`~/.config/coop/config.json` holds the repo list for the `n` picker and,
optionally, tmux overrides (see below). The picker's `+ add new repo` row
appends to `repos`; anything else in the file is left as you wrote it:

```json
{
  "repos": ["~/proj/foo"],
  "tmux": ["set -g history-limit 100000", "set -g mouse off"],
  "toolbox": {"enabled": true, "engine": "docker", "idle_timeout": "30m"}
}
```

### tmux setup

You don't need any tmux configuration — coop applies its own at launch:
dashboard plumbing (`monitor-bell` latches needs-input, `status off` keeps
the live pane clean) plus terminal QoL
(true color, snappy ESC, mouse, titles, OSC 52 clipboard). No tmux.conf is
read on the coop socket, including your personal one.

To override or extend any of it, add entries to the `tmux` list in
`config.json` — each entry is one tmux command, chained after the defaults
(last one wins) whenever coop is launched from outside tmux.

## How it works

- Each `claude` runs in its own tmux session on a dedicated socket
  (`tmux -L coop`); coop lives in a `roost` session on that socket.
- There's no daemon and no state file — coop polls `tmux list-panes` once
  a second and rebuilds its view from scratch. tmux *is* the database, and
  Claude Code's own state lands there too, as user options on the panes.
- Status comes from Claude Code's hooks. Every session coop launches runs
  with `--settings`, which registers `coop hook` on the events coop cares
  about; the hook writes `busy`/`waiting`/`idle` onto its own pane, so a
  status costs no tmux traffic beyond the `list-panes` already running.
- The pane title Claude Code sets (spinner = working, 🔔/bell = needs
  input) is the fallback, and the whole story for panes that publish
  nothing: sessions you started outside coop, and anything launched with
  `-hooks=false`. Those rows still read working and needs-input, but an
  attached session never latches the bell, so one sitting on an open
  dialog reads idle rather than waiting.
- The live preview is a real nested tmux client attached to the selected
  session, so scrolling and clicking just work.
- `done` is the one status with memory across polls: a session that
  finishes working shows `done` until you visit it (focus the preview on
  it, or attach directly) or `-done-ttl` elapses. It's stored as tmux user
  options on the panes themselves, so multiple coop instances share one
  view — but a full server restart forgets it.
- The list groups sessions by repo, alphabetically, and never reorders on
  status — rows stay where you left them.
- The toolbox has no state store either: `docker ps` is the query, and a
  container decides for itself when to exit. coop persists nothing about
  containers — no file, no refcount — so nothing has to be kept in sync
  and nothing is left behind when the TUI quits.

## Tests

```bash
go test ./...            # unit tests
scripts/e2e-smoke.sh     # end-to-end on a throwaway tmux socket
```

## License

MIT — see [LICENSE](LICENSE).

`/coop:brainstorm`, `/coop:plan`, `/coop:tdd` and `/coop:debug` are derived
from [superpowers](https://github.com/obra/superpowers) by Jesse Vincent, used
under the MIT License; the notice ships with the plugin
(`internal/skills/plugin/NOTICE`).
