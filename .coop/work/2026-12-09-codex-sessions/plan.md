# Codex Sessions Implementation Plan

> **For agentic workers:** execute this plan with `/coop:sdd 2026-12-09-codex-sessions`. No git write commands — the human does all git. Every task declares `**Files:**` and `**Covering tests:**`; touch nothing else. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let coop start, watch and hand cards to OpenAI Codex sessions as well as Claude Code ones.

**Architecture:** A leaf package, `internal/agent`, names the two providers and holds the string rules they differ by. Codex sessions are launched with their hooks as `-c` flags calling `coop hook codex`, which writes the same pane options Claude's hooks do, so everything that reads a pane works unchanged. The skills are rewritten from the embedded Claude ones and linked into `~/.agents/skills`.

**Tech Stack:** Go, Bubble Tea, tmux, Codex CLI 0.175.

**Spec:** `.coop/work/2026-12-09-codex-sessions/spec.md`. Its "What we know about Codex 0.175" section is the reference for payloads, titles and file formats.

**Before starting:** this plan is written against the tree *after* `2026-12-09-remove-arbiter`. If `internal/hub/arbiter.go` still exists, stop: that card is not finished.

## Global Constraints

- coop never edits `~/.codex/config.toml`, never passes `--dangerously-bypass-hook-trust`, and never writes a hook trust hash.
- Every Codex command carries `--no-daemon` and `-c allow_login_shell=false`.
- The hook flags are identical on every launch of one binary: nothing per-repo or per-session goes in them.
- A Claude session's command, row and behaviour are byte-for-byte what they were. With only Claude installed, nothing new appears on screen.
- `coop hook` always exits 0 and prints nothing on any failure.
- Paths coop writes for Codex come from the password database's home (`passwdHome()`, `toolbox.StateRoot()`), never `$HOME` or `$XDG_STATE_HOME`.
- A command is approved only when every check passes. When in doubt, print nothing.
- Tests: no real tmux, docker, Claude or Codex. Invented repo names (`sprocket-v2`, `alpha`), generic paths (`/home/user/…`), writes under `t.TempDir()`.
- Match the surrounding code's comment style: say why, not what.

## Review Focus

1. A topic that merely mentions "Action Required" must not read as waiting; only Codex's own prefix does. → Task 1
2. A coop binary at a path with a space or an apostrophe must still yield working hook flags. → Task 2
3. `coop work add "don't lose this"` is an ordinary capture and must be approved, apostrophe and all. → Task 3
4. `coop work sessions` run inside Codex's sandbox can't reach tmux; it must fail, not report that no sessions exist. → Task 5
5. With the provider line showing, a click in the picker must still select the row under the mouse. → Task 8

---

### Task 1: Providers, and which one a row runs

**Files:**
- Create: `internal/agent/agent.go`
- Modify: `internal/hub/tmux.go`
- Modify: `internal/hub/status.go`
- Modify: `internal/tui/model.go`
- Test: `internal/agent/agent_test.go`
- Test: `internal/hub/tmux_test.go`
- Test: `internal/hub/status_test.go`
- Test: `internal/tui/model_test.go`

**Covering tests:** `go test ./internal/agent ./internal/hub ./internal/tui`

**Interfaces:**
- Produces, in package `agent` (imports only the standard library):
  - `type Kind string`; `const Claude Kind = "claude"`, `Codex Kind = "codex"`
  - `const Env = "COOP_AGENT"` — set to `codex` in a Codex session's environment
  - `func Parse(s string) (Kind, bool)` — case-insensitive; false for anything else
  - `type Set struct{ Claude, Codex string }` — the command that starts each, `""` when not installed
  - `func Detect(claudeCmd, codexCmd string, look func(string) (string, error)) Set` — blanks a command whose first word `look` can't find
  - `func (s Set) Kinds() []Kind` — installed ones, Claude first
  - `func (s Set) Command(k Kind) string`
  - `func (s Set) Default() Kind` — Codex only when it is the only one; otherwise Claude, also when neither is installed
  - `func CodexSkillNames(s string) string` — `/coop:<name>` → `$coop-<name>`
- Produces, in `hub`: `const AgentMarker = "@coop_agent"`; `Pane.Agent agent.Kind`, set to `agent.Codex` or left zero, which means Claude.

- [ ] **Step 1: Write `internal/agent/agent_test.go`**

```go
func TestDetect(t *testing.T) {
	look := func(name string) (string, error) {
		if name == "claude" || name == "codex" { return "/bin/" + name, nil }
		return "", errors.New("not found")
	}
	for _, c := range []struct{ claude, codex string; want Set }{
		{"claude --continue", "codex", Set{"claude --continue", "codex"}},
		{"claude", "off", Set{Claude: "claude"}},
		{"claude", "", Set{Claude: "claude"}},
		{"nope", "codex", Set{Codex: "codex"}},
		{"nope", "off", Set{}},
	} {
		if got := Detect(c.claude, c.codex, look); got != c.want { t.Errorf("Detect(%q,%q) = %+v, want %+v", c.claude, c.codex, got, c.want) }
	}
}
```

Also `TestSetKindsAndDefault` (both → `[Claude Codex]`, Claude; Codex only → `[Codex]`, Codex; neither → empty, Claude), `TestParse` (`codex`, `Codex` → Codex; `claude` → Claude; `extra`, `""` → false), `TestCodexSkillNames` (`"then /coop:plan <slug>, or /coop:*"` → `"then $coop-plan <slug>, or /coop:*"`).

- [ ] **Step 2: Run, see it fail to compile, implement `agent.go`, run to green**

Run: `go test ./internal/agent`

- [ ] **Step 3: Failing hub tests**

In `tmux_test.go`, `TestParsePanesAgent`: a line whose last field (`@coop_agent`) is `codex` → `Pane.Agent == agent.Codex`; an empty field with `pane_current_command` `codex` → `agent.Codex`; an empty field with `claude`, and the field `bogus` with `claude` → zero. Append one empty field to the existing parse fixtures.

In `status_test.go`, `TestStatusForCodexTitle`, panes with no `Claude` state:

| Title | Status |
|---|---|
| `[ ! ] Action Required \| fix valve \| sprocket-v2` | needs input |
| `[ . ] Action Required \| fix valve \| sprocket-v2` | needs input |
| `Action Required emails \| sprocket-v2` | idle |
| `⠋ Action Required emails \| sprocket-v2` | working |
| `fix valve \| sprocket-v2` | idle |

- [ ] **Step 4: Implement in hub**

`AgentMarker` goes last in `paneFormat`; bump `paneFields` by one. `hasBell` also returns true for a title starting `[ ! ] Action Required` or `[ . ] Action Required`.

- [ ] **Step 5: Failing tui tests**

`TestCodexRowTag`: at width `navWidth`, a Codex pane's row contains `codex` and its status glyph, and is no wider than a Claude pane's; a Claude pane's row equals what it rendered before (no `codex`); at width `navWidth-10` the Codex row has no tag. `TestCleanTitleCodex`: `[ ! ] Action Required | fix valve | sprocket-v2` → `fix valve | sprocket-v2`.

- [ ] **Step 6: Implement the tag and `cleanTitle`**

The tag is `footStyle` text at the right end of the title column, the title truncated to make room; drop it when `m.width < navWidth`.

- [ ] **Step 7: Run the covering tests to green**

---

### Task 2: Status from Codex's hooks

**Files:**
- Create: `internal/hub/codexhooks.go`
- Modify: `internal/hub/hook.go`
- Modify: `cmd/coop/hookcli.go`
- Modify: `cmd/coop/main.go`
- Test: `internal/hub/codexhooks_test.go`
- Test: `internal/hub/hook_test.go`
- Test: `cmd/coop/hookcli_test.go`

**Covering tests:** `go test ./internal/hub ./cmd/coop -run 'Hook|Codex'`

**Interfaces:**
- Produces:
  - `func CodexHookFlags(exe string) string` — leading space included, ready to append to a command
  - `func SkipCodexSubagent(tm Tmux, pane string, p HookPayload) bool`
  - `HookPayload` gains `ToolName` (`tool_name`), `ToolInput.Command` (`tool_input.command`) and `AgentID` (`agent_id`)
  - `func runHookCLI(args []string, stdin io.Reader, stdout io.Writer, getenv func(string) string) int` — `args` is `os.Args[1:]`; `args[1] == "codex"` means Codex is calling

- [ ] **Step 1: Failing test for the flags**

```go
func TestCodexHookFlags(t *testing.T) {
	got := CodexHookFlags("/home/user/bin/coop")
	want := ` -c 'hooks.SessionStart=[{hooks=[{type="command",command="'\''/home/user/bin/coop'\'' hook codex",timeout=5}]}]'`
	if !strings.HasPrefix(got, want) { t.Fatalf("got %s", got) }
	for _, ev := range []string{"SessionStart", "UserPromptSubmit", "PostToolUse", "PermissionRequest", "Stop", "Interrupt", "SessionEnd"} {
		if strings.Count(got, "hooks."+ev+"=") != 1 { t.Errorf("%s not registered once", ev) }
	}
	if strings.Count(got, "timeout=3") != 2 { t.Error("Interrupt and SessionEnd must use Codex's 3s maximum") }
	if got != CodexHookFlags("/home/user/bin/coop") { t.Error("flags must be identical every time") }
}
```

`TestCodexHookFlagsQuoting`, for `/home/user/my "bin"/co'op`: run `sh -c 'printf "%s\n" '+flags` and assert the second argument printed is the `-c` value whose TOML string decodes (undo `\"` and `\\`) to `hub.shellQuote(exe) + " hook codex"`.

- [ ] **Step 2: Implement `CodexHookFlags`**

Events in the order above, fixed slice. The command is `shellQuote(exe) + " hook codex"` escaped as a TOML basic string (`\` and `"`), then the whole `hooks.X=…` argument through `shellQuote`.

- [ ] **Step 3: Failing hook tests**

`TestApplyHookInterrupt`: busy → `Interrupt` → idle. `TestSkipCodexSubagent`, with `AgentID: "a1"`:

| Event | Pane status | Skip |
|---|---|---|
| `PermissionRequest` | busy | false |
| `PostToolUse` | waiting | false |
| `PostToolUse` | idle | true |
| `PostToolUse` | busy | true |
| `UserPromptSubmit` | idle | true |

and any event with `AgentID: ""` → false. `TestHookEventsCoverage` keeps passing: `Interrupt` is not added to Claude's `hookEvents`.

- [ ] **Step 4: Implement; wire `coop hook codex`**

In `runHookCLI`, after the pane gate, a Codex event that `SkipCodexSubagent` accepts skips `ApplyHook`. Claude's path never calls it. Update `main.go`'s call and the existing tests' calls (`[]string{"hook"}`). `isHookCmd` is unchanged.

- [ ] **Step 5: Run the covering tests to green**

---

### Task 3: Approving a command without a prompt

**Files:**
- Create: `internal/agent/command.go`
- Create: `internal/toolbox/codexgrants.go`
- Modify: `cmd/coop/hookcli.go`
- Test: `internal/agent/command_test.go`
- Test: `internal/toolbox/codexgrants_test.go`
- Test: `cmd/coop/hookcli_test.go`

**Covering tests:** `go test ./internal/agent ./internal/toolbox ./cmd/coop -run 'SimpleCommand|Granted|CodexGrants|ResolvesTo|HookCLI|Approv'`

**Interfaces:**
- Consumes: `HookPayload.ToolName`, `.ToolInput.Command`; `runHookCLI(args, …)` (Task 2); `work.Grants()`; `toolbox.GrantsIn(home, repo)`, `ShimDirIn`, `ShimDirOn`.
- Produces:
  - `func agent.SimpleCommand(s string) (words []string, ok bool)`
  - `func agent.Granted(words, grants []string) bool` — some grant's space-separated words are a prefix of `words`
  - `func toolbox.WriteCodexGrants(home, repo string) error` — writes `GrantsIn(home, repo)` as a JSON array to `codex-grants.json` beside the repo's `bin` directory; removes the file if it can't be written
  - `func toolbox.CodexGrants(shimDir string) []string` — reads it back; nil on any failure
  - `func toolbox.ResolvesToShim(path, shimDir, tool string) bool` — the first executable `tool` along `path` is `shimDir/tool`

- [ ] **Step 1: Failing test for the command check — the one this task is for**

```go
func TestSimpleCommand(t *testing.T) {
	ok := map[string][]string{
		"go test ./...":                       {"go", "test", "./..."},
		"go test -run=TestX -count=1 ./a/b":   {"go", "test", "-run=TestX", "-count=1", "./a/b"},
		`coop work add "don't lose this"`:     {"coop", "work", "add", "don't lose this"},
		`coop work add 'costs $5; (really)'`:  {"coop", "work", "add", "costs $5; (really)"},
		`go test -run 'Test[AB]'`:             {"go", "test", "-run", "Test[AB]"},
		"  go   vet  ":                        {"go", "vet"},
	}
	for in, want := range ok {
		if got, good := SimpleCommand(in); !good || !slices.Equal(got, want) { t.Errorf("%q = %q, %v", in, got, good) }
	}
	for _, in := range []string{
		"", "   ", "go test; rm -rf x", "go test && rm x", "go test || rm x", "go test & rm x",
		"go test | tee x", "go test > x", "go test < x", "go test 2>&1", "go test $(rm x)",
		"go test `rm x`", "go test $X", "go test ${X}", `go test "$X"`, `go test "$(rm x)"`,
		"go test \"`rm x`\"", `go test "a\"b"`, `go test a\ b`, "go test\nrm x", "go test 'a\nb'",
		"go\ttest", "go test *.go", "go test a?", "go test [ab]", "go test {a,b}", "go test ~/x",
		"go test !x", "go test #x", "go test (x)", "X=1 go test", "/usr/bin/go test", "./go test",
		`"go" test`, "'go' test", "go test 'x", `go test "x`, "go test\x00x", "gо test", // Cyrillic о
	} {
		if got, good := SimpleCommand(in); good { t.Errorf("%q must not be simple, got %q", in, got) }
	}
}
```

`TestGranted`: grants `{"go test", "gofmt", "coop work add"}` accept `go test ./...`, `gofmt -l .`, `coop work add x`; refuse `go install x`, `go`, `gofmtx`, `coop work done x`, `coop work`.

- [ ] **Step 2: Implement `command.go`**

An allowlist, never a denylist. Outside quotes a word may hold only ASCII letters, digits and `_@%+=:,./-`; spaces separate. Inside single quotes: anything but a control character. Inside double quotes: anything but a control character, `$`, `` ` ``, `\` or `!`. The first word is unquoted and holds no `/` or `=`. An unclosed quote, or anything else, is not simple.

- [ ] **Step 3: Failing toolbox tests, then implement**

`TestCodexGrantsRoundTrip`: under a temp home with a repo whose `.coop/toolbox.json` allows `go` as `["build","test"]` and a `go` shim on disk, write then read gives `["go build", "go test"]`; editing `toolbox.json` afterwards does not change what is read; a missing file reads nil. `TestResolvesToShim`: shim first → true; another directory holding the tool ahead of it → false; no shim → false; a non-executable file ahead is passed over.

- [ ] **Step 4: Failing hook tests**

`TestCodexHookApproves` drives `runHookCLI([]string{"hook", "codex"}, …)` with a `PermissionRequest`. Two package vars are the seams: `codexGrants func(shimDir string) []string` and `codexResolves func(path, shimDir, tool string) bool`.

| tool_name | command | grants on file | resolves | approved |
|---|---|---|---|---|
| Bash | `coop work finished` | – | – | yes |
| Bash | `go test ./...` | `go test` | yes | yes |
| Bash | `go test ./...` | `go test` | no | no |
| Bash | `go test ./...` | none | yes | no |
| Bash | `go test ./... && rm x` | `go test` | yes | no |
| Bash | `coop work done alpha` | – | – | no |
| apply_patch | `coop work finished` | – | – | no |

Approved means stdout is exactly `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`; not approved means empty stdout. Also: the same payload through `[]string{"hook"}` (Claude) prints nothing.

- [ ] **Step 5: Implement in `hookcli.go`**

Before the pane gate, so an approval never reaches `ApplyHook` and the row is never marked waiting. `work.Grants()` needs no shim; a toolbox grant needs `ShimDirOn(PATH)` non-empty and `codexResolves`.

- [ ] **Step 6: Run the covering tests to green**

---

### Task 4: What a Codex session is told

**Files:**
- Modify: `internal/toolbox/note.go`
- Modify: `cmd/coop/hookcli.go`
- Test: `cmd/coop/hookcli_test.go`

**Covering tests:** `go test ./internal/toolbox ./cmd/coop -run 'Note|HookCLI'`

**Interfaces:**
- Consumes: `runHookCLI(args, …)` (Task 2), `agent.CodexSkillNames` (Task 1).
- Produces: `func toolbox.ShimNames(dir string) []string` (today's `shimNames`, exported).

- [ ] **Step 1: Failing test**

`TestCodexSessionNote`: `SessionStart` through `hook codex`, with the existing `sessionNote` and `workNote` seams returning `"toolbox: see /coop:init"` and `"work"`, gives an `additionalContext` that contains `$coop-init`, not `/coop:init`, and ends with the paragraph below. The same event through `hook` contains `/coop:init` and no such paragraph. With both seams returning `""`, Codex still gets the paragraph.

- [ ] **Step 2: Implement**

The paragraph, with `<tools>` the shim names joined by `, ` and that first clause dropped when there are none:

> coop: this is a Codex session, and its sandbox blocks docker and tmux. Ask for escalated permissions on the first try for <tools>, and for `coop work` followed by finished, sessions, status, launch, watch, done, rm or park. Run each as one plain command, with no pipes, redirects or &&: coop approves the repo's allowed commands that way without asking. coop's skills are named $coop-brainstorm, $coop-plan, $coop-sdd, $coop-tdd, $coop-debug, $coop-ledger and $coop-init.

- [ ] **Step 3: Run the covering tests to green**

---

### Task 5: `coop work` inside Codex's sandbox

**Files:**
- Modify: `cmd/coop/workcli.go`
- Modify: `internal/hub/tmux.go`
- Test: `cmd/coop/workcli_test.go`
- Test: `internal/hub/tmux_test.go`

**Covering tests:** `go test ./cmd/coop ./internal/hub -run 'WorkCLI|NoServer'`

**Interfaces:**
- Consumes: `agent.Env` (Task 1).
- Produces: `var codexSandboxed func() bool` in `cmd/coop/workcli.go` — true when `$COOP_AGENT` is `codex`, `$TMUX_PANE` is set, and `(&hub.ExecTmux{Socket: hookSocket(os.Getenv("TMUX"))}).PaneCommand($TMUX_PANE)` errors.

- [ ] **Step 1: Failing tests**

`TestWorkCLISandboxedVerbsAsk`: with `codexSandboxed` stubbed true, `done`, `rm` and `park` on a real card each exit 1, change nothing on disk, and print `coop work: <verb> asks your partner first: run it again with escalated permissions` to stderr; `add` and `ls` still work. Stubbed false, all three work as before.

In `TestIsNoServer`'s table: `"tmux list-panes: exit status 1: error connecting to /tmp/tmux-1000/coop (Operation not permitted)"` → `false`.

- [ ] **Step 2: Implement and run to green**

The check comes before anything is written. Comment that it guards against a slip: these verbs only write files, so Codex's sandbox would let them run with no prompt.

---

### Task 6: The skills on Codex

**Files:**
- Create: `internal/skills/codex.go`
- Modify: `internal/skills/plugin/skills/sdd/SKILL.md`
- Test: `internal/skills/codex_test.go`

**Covering tests:** `go test ./internal/skills`

**Interfaces:**
- Consumes: `agent.CodexSkillNames` (Task 1).
- Produces: `func WriteCodexSkills(home string) (skipped []string, err error)` — skills go to `<home>/.local/state/coop/codex-skills/coop-<name>/`, links to `<home>/.agents/skills/coop-<name>`; `skipped` is the link paths left alone because something that isn't coop's is there.

- [ ] **Step 1: Failing tests**

- `TestWriteCodexSkills`: links exist for exactly `coop-brainstorm`, `coop-debug`, `coop-init`, `coop-ledger`, `coop-plan`, `coop-sdd`, `coop-tdd`; each `SKILL.md`, read through its link, has `name: coop-<name>` in its frontmatter; no `.md` file in the tree contains `/coop:` followed by a lowercase letter; `coop-brainstorm/builder-check-prompt.md` and `coop-init/references/toolbox.md` exist.
- `TestWriteCodexSkillsTwice`: a second call succeeds, skips nothing, and leaves no temp directory.
- `TestWriteCodexSkillsLeavesOthers`: a real directory at `.agents/skills/coop-plan` and a symlink elsewhere at `coop-sdd` are untouched and returned in `skipped`; the other five are linked.
- `TestWriteCodexSkillsDropsStaleLinks`: a link `coop-old` into coop's own tree is removed; an unrelated `other-skill` link stays.
- `TestWriteCodexSkillsUnwritable`: `.agents` being a regular file returns an error and does not panic.
- `TestSDDWithoutSubagents`: `sdd/SKILL.md` contains `No subagent tool?`.

- [ ] **Step 2: Implement `codex.go`**

Same build-in-a-sibling-and-rename as `WritePlugin`. Rewrite every `.md` with `CodexSkillNames`, and each `SKILL.md`'s frontmatter `name:`. A link is coop's when its target is inside the `codex-skills` directory.

- [ ] **Step 3: Add to `sdd/SKILL.md`, at the top of "## Per task"**

> **No subagent tool?** Do each task yourself, in plan order, under the same rules and gates, and do the final review yourself after re-reading the plan and the spec. Say in your closing report that no fresh reviewer read it.

- [ ] **Step 4: Run the covering tests to green**

---

### Task 7: The command a Codex session runs

**Files:**
- Modify: `cmd/coop/launch.go`
- Modify: `internal/hub/naming.go`
- Modify: `internal/fleet/fleet.go`
- Modify: `internal/fleet/launch.go`
- Modify: `internal/tui/model.go`
- Modify: `internal/tui/work.go`
- Test: `cmd/coop/launch_test.go`
- Test: `internal/hub/naming_test.go`
- Test: `internal/fleet/fleet_test.go`
- Test: `internal/fleet/launch_test.go`
- Test: `internal/tui/work_test.go`
- Test: `cmd/coop/workcli_test.go`
- Modify: `cmd/coop/workfleet.go`
- Test: `cmd/coop/workfleet_test.go`

**Covering tests:** `go test ./cmd/coop ./internal/hub ./internal/fleet ./internal/tui`

**Interfaces:**
- Consumes: `hub.CodexHookFlags` (Task 2), `agent.Kind`, `agent.Env`, `hub.AgentMarker` (Task 1).
- Produces:
  - `func (l launcher) codex(dir, base string) string`, and a `launcher.codexGrants func(repo string)` field, nil-safe
  - `func hub.CodexForkCommand(codexCmd, sessionID string) string`
  - `func fleet.Prompt(kind agent.Kind, stage work.Stage, slug string) string`
  - `func fleet.Start(tm Tmux, name, dir, cmd string, kind agent.Kind, card, step string, width, height int) (tagged bool, err error)`
  - `fleet.LaunchOptions{ Agent agent.Kind; Cmd string; Wrap func(dir, cmd string) string }` (`ClaudeCmd` renamed). `fleet.Launch`'s signature is unchanged: it takes the prompt and the tag from `opt()`.

- [ ] **Step 1: Failing tests**

```go
func TestLauncherCodex(t *testing.T) {
	var granted []string
	l := launcher{
		hooks: true, exe: "/home/user/bin/coop",
		globalSettings: "/state/hooks-settings.json", pluginDir: "/state/plugin",
		toolboxCmd:  func(_, cmd string) string { return "env PATH='/shims':\"$PATH\" " + cmd },
		codexGrants: func(repo string) { granted = append(granted, repo) },
	}
	got := l.codex("/home/user/sprocket-v2", "codex 'hi'")
	want := `env PATH='/shims':"$PATH" env COOP_AGENT=codex codex 'hi' --no-daemon -c allow_login_shell=false` + hub.CodexHookFlags("/home/user/bin/coop")
	if got != want { t.Errorf("got  %s\nwant %s", got, want) }
	if !slices.Equal(granted, []string{"/home/user/sprocket-v2"}) { t.Errorf("grants written for %v", granted) }
}
```

`TestLauncherCodexBare`: hooks off and no toolbox → `env COOP_AGENT=codex codex --no-daemon -c allow_login_shell=false`, and `codexGrants` not called. `TestCodexForkCommand`: `codex`, `a'b` → `codex fork 'a'\''b'`. `TestPrompt` gains Codex rows (`$coop-brainstorm alpha`, `$coop-plan alpha`, `$coop-sdd alpha`, and `""` for review and done). `TestStartTagsAgent`: Codex with no card sets only `@coop_agent=codex`; Codex with a card sets all three; Claude with no card makes no `ActivePane` call. `TestLaunchCodex`: `LaunchOptions{Agent: agent.Codex, Cmd: "codex"}` on a planned card creates `codex '$coop-sdd <slug>'` and tags the pane.

- [ ] **Step 2: Implement**

Existing callers pass `agent.Claude`; their tests change only in argument lists. No behaviour changes for Claude.

- [ ] **Step 3: Run the covering tests to green**

---

### Task 8: Choosing in the `n` picker, and duplicating

**Files:**
- Modify: `internal/tui/model.go`
- Modify: `internal/tui/work.go`
- Test: `internal/tui/model_test.go`

**Covering tests:** `go test ./internal/tui`

**Interfaces:**
- Consumes: `agent.Set` (Task 1), `fleet.Start` with a kind, `hub.CodexForkCommand` (Task 7).
- Produces:
  - `func (m Model) WithAgents(set agent.Set, wrapCodex func(dir, cmd string) string) Model` — nil wrap means identity
  - `Model.agents agent.Set`, replacing `claudeCmd`; `Model.agent agent.Kind`, the remembered choice
  - `func (m Model) newSessionCmd(kind agent.Kind, name, dir, cmd, card, step string) tea.Cmd` — wraps with the kind's wrapper
- `New`'s signature is unchanged: it sets `agents` to Claude alone with `claudeCmd`, so every existing test keeps passing.

- [ ] **Step 1: Failing tests**

- `TestPickerOneAgent`: with Claude alone, the picker's view is unchanged, `tab` does nothing, and the session starts with `claude`. With Codex alone, no provider line, and `enter` starts `codex`.
- `TestPickerChoosesAgent`: with both, the view has `[claude]  codex`; after `tab`, `claude  [codex]`; `enter` creates a session running `codex`, tagged `@coop_agent`; reopening the picker still shows `[codex]`.
- `TestPickerAgentAfterAddRepo`: `tab`, then add a repo → the session runs `codex`.
- `TestPickerClickWithAgentLine`: with both, and a list long enough to scroll, clicking the row each repo name is drawn on selects that repo, and clicking the add row selects it.
- `TestNewNoAgent`: with neither, `n` leaves the picker closed and sets `actionErr` to `neither claude nor codex is on PATH`.
- `TestDuplicateCodex`: `d` on a Codex pane with session id `s1` runs `codex fork 's1'` and tags the pane. With Codex not installed: `actionErr` is `codex is not on PATH` and nothing is created.

- [ ] **Step 2: Implement**

The line is the first of the picker's body: `with [claude]  codex   tab switches`, chosen one bold, the rest `footStyle`. `pickerHeadLines` becomes a method returning 2, or 3 with both installed, so drawing, scrolling and clicks stay on the one layout.

- [ ] **Step 3: Run the covering tests to green**

---

### Task 9: Choosing on the board

**Files:**
- Modify: `internal/tui/work.go`
- Modify: `internal/tui/model.go`
- Test: `internal/tui/work_test.go`

**Covering tests:** `go test ./internal/tui`

**Interfaces:**
- Consumes: `Model.agents`, `Model.agent`, `newSessionCmd(kind, …)` (Task 8); `fleet.Prompt(kind, …)` (Task 7).
- Produces: `func (m Model) launchCard(c work.Card, repo string, confirmed bool, kind agent.Kind) (Model, tea.Cmd)` — `kind` `""` means not chosen yet; `Model.confirmAgent`, `confirmAgentRepo`.

- [ ] **Step 1: Failing tests**

- `TestLaunchCardAsksAgent`: with both, `enter` on a specced card creates nothing and the footer reads `start with claude or codex?` with `c claude`, `x codex`, `enter claude`, `esc cancel`. `x` then runs `codex '$coop-plan <slug>'` and the session is tagged; `c` runs Claude; `enter` runs the remembered one; any other key disarms and creates nothing.
- `TestLaunchCardAgentAfterConfirm`: a parked card asks to unpark first, then for the provider; it is unparked only once a provider is chosen.
- `TestLaunchCardOneAgent`: with one installed, `enter` starts it at once.
- `TestLaunchCardJumpNeverAsks`: a card with an open session jumps to it.
- `TestLaunchCardRemembers`: after choosing `x`, the next card's question offers `enter codex`.
- `TestLaunchCardNoAgent`: with neither, `actionErr` as in Task 8.
- A click while the question is up does nothing.

- [ ] **Step 2: Implement, beside `confirmLaunch` everywhere it appears** (click guard, `handleKey`, `viewFooter`)

- [ ] **Step 3: Run the covering tests to green**

---

### Task 10: Finding the providers at startup

**Files:**
- Modify: `cmd/coop/main.go`
- Modify: `internal/hub/tmux.go`
- Modify: `scripts/e2e-smoke.sh`
- Test: `cmd/coop/main_test.go`

**Covering tests:** `go test ./cmd/coop && go vet ./...`

**Interfaces:**
- Consumes: `agent.Detect` (Task 1), `toolbox.WriteCodexGrants` (Task 3), `skills.WriteCodexSkills` (Task 6), `launcher.codex` (Task 7), `Model.WithAgents` (Task 8).
- Produces: flag `-codex-cmd`, env `COOP_CODEX_CMD`, default `codex`; `createArgv` gains `codexCmd string` straight after `claudeCmd`.

- [ ] **Step 1: Failing test**

`TestCreateArgvChainsDefaults` expects `"-codex-cmd", "codex"` after the `-claude-cmd` pair (update the other `createArgv` calls). `TestDefaultAllowedCmds`: `hub.DefaultAllowedCmds == "claude,node,codex"`.

- [ ] **Step 2: Implement**

`agent.Detect(*claudeCmd, *codexCmd, exec.LookPath)` once, in the hub. When Codex is found and `-plugin` is on, `skills.WriteCodexSkills(passwdHome())`, printing `coop: codex skills: <path> is not coop's, left alone` per skipped link and any error to stderr, never fatal. Pass `launch.codex` to `WithAgents`, with `codexGrants` calling `toolbox.WriteCodexGrants(passwdHome(), repo)` best-effort.

- [ ] **Step 3: Make the e2e deterministic**

Add `-codex-cmd off` to the hub's command line in `scripts/e2e-smoke.sh`, with a line of comment: a machine with Codex installed would otherwise get the picker's extra line.

- [ ] **Step 4: Run the covering tests, then `scripts/e2e-smoke.sh` on the host**

---

### Task 11: The commander and `coop work launch`

**Files:**
- Modify: `internal/fleet/round.go`
- Modify: `internal/fleet/status.go`
- Modify: `cmd/coop/workcli.go`
- Modify: `cmd/coop/workfleet.go`
- Modify: `internal/skills/plugin/skills/commander/SKILL.md`
- Test: `internal/fleet/round_test.go`
- Test: `internal/fleet/status_test.go`
- Test: `cmd/coop/workcli_test.go`
- Test: `cmd/coop/workfleet_test.go`
- Test: `internal/skills/commander_test.go`

**Covering tests:** `go test ./internal/fleet ./internal/skills ./cmd/coop`

**Interfaces:**
- Consumes: `agent.Parse`, `agent.Detect` (Task 1), `WriteCodexGrants` (Task 3), `WriteCodexSkills` (Task 6), `launcher.codex`, `fleet.LaunchOptions` (Task 7).
- Produces: `fleet.Entry{ Slug, Step string; Agent agent.Kind }` (`""` when the line names none); `coop work launch <slug> [--agent claude|codex]`; `fleetLaunchOptions func(agent.Kind) fleet.LaunchOptions`; seam `fleetAgents = func() agent.Set { return agent.Detect("claude", "codex", exec.LookPath) }`.

- [ ] **Step 1: Failing tests**

- `TestParseRoundAgent`: `alpha sdd codex`, `beta plan Codex` → `agent.Codex`; `gamma plan claude` → `agent.Claude`; `delta plan` → `""`. `beta sdd extra` stays unreadable. Give the existing unkeyed `Entry` literals field names.
- `TestFormatStatusAgent`: an entry naming Codex prints its step column as `sdd codex`; one naming none prints `sdd`, so existing output is unchanged.
- `TestWorkCLILaunchAgent`: `--agent codex` calls `fleetLaunchOptions` with `agent.Codex`; no flag with both or neither installed → `agent.Claude`; no flag with Codex alone → `agent.Codex`; `--agent codex` with Claude alone → exit 1, `codex is not on PATH`, nothing created; `--agent gemini` → exit 2, usage.
- `TestFleetLaunchOptionsIgnoreEnv` gains a Codex case: `realFleetLaunchOptions(agent.Codex)` with the same decoys plus `COOP_CODEX_CMD=/tmp/not-codex` gives `Cmd == "codex"`, skills linked under the temp home, and nothing under either decoy.
- `TestCommanderSkill` expects `--agent codex` and `sdd codex`.

- [ ] **Step 2: Implement**

`realFleetLaunchOptions(agent.Codex)` writes the Codex skills and uses `cliLauncher(…).codex`. Comment on `fleetAgents`: the caller's `PATH` can only choose between two fixed commands.

- [ ] **Step 3: Edit the commander skill**

In "The round": a line may end in `codex` or `claude`; propose Claude unless your partner says otherwise. For `status`: a step column reading `sdd codex` names the provider. For `launch`: pass `--agent codex` exactly when `status` shows it; if it refuses because Codex isn't installed, report that and don't launch the card on Claude instead.

- [ ] **Step 4: Run the covering tests to green**

---

### Task 12: The `s` column for Codex

**Files:**
- Create: `internal/hub/codextranscript.go`
- Modify: `internal/hub/transcript.go`
- Modify: `internal/tui/model.go`
- Test: `internal/hub/codextranscript_test.go`
- Test: `internal/hub/transcript_test.go`
- Test: `internal/tui/model_test.go`

**Covering tests:** `go test ./internal/hub ./internal/tui`

**Interfaces:**
- Produces:
  - `type CodexTranscripts struct{ Dir string … }`, `func DefaultCodexTranscripts() *CodexTranscripts` (`$CODEX_HOME/sessions`, else `~/.codex/sessions`), `func (t *CodexTranscripts) Stats(sessionID, cwd string) (TranscriptStats, bool)`
  - `func AttachTranscriptStats(panes []Pane, claude, codex func(sessionID, cwd string) (TranscriptStats, bool))` — either may be nil; picks by `Pane.Agent`

- [ ] **Step 1: Failing tests**

Fixture: `<dir>/2026/12/09/rollout-2026-12-09T11-04-41-01a25bc3-b224-7f43-83e5-92c2ad9ef37b.jsonl` holding

```json
{"type":"turn_context","payload":{"model":"gpt-6-luna"}}
{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":100}}}}
{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":13940,"cached_input_tokens":13568}}}}
```

→ `Context: 13940`, `Model: "gpt-6-luna"`. Also: `"info":null` on the last count falls back to the one before; no `token_count` at all → false; the file changing is picked up, an unchanged one is not re-read; ids `*`, `../x`, `""` and one that is not a UUID → false without touching the disk. `TestAttachTranscriptStats` gains a Codex pane read by the Codex reader only. `TestModelBadge`: `gpt-6-luna` → `g6`, `gpt-5.6-terra` → `g5.6`; Claude ids unchanged. The existing "column off reads nothing" test covers both readers.

- [ ] **Step 2: Implement**

Share `tailLines` and the mtime+size cache with `Transcripts` rather than copying them.

- [ ] **Step 3: Run the covering tests to green**

---

### Task 13: Documentation

**Files:**
- Modify: `README.md`
- Modify: `CLAUDE.md`
- Modify: `docs/work.md`
- Modify: `docs/toolbox.md`
- Test: `internal/skills/skills_test.go`

**Covering tests:** `go test ./internal/skills && go vet ./...`

- [ ] **Step 1: `README.md`** — a short "Codex" section after Quick start: what you get, the two trust prompts on first use, `tab` in the picker. `-codex-cmd` / `COOP_CODEX_CMD` in the Config table (`off` disables), and the new `-allowed-cmds` default.
- [ ] **Step 2: `docs/work.md`** — choosing a provider from the board; moving a half-finished card (close its session, `enter`, pick the other); `launch --agent` and the round's third word; the `$coop-*` names and that they appear in every Codex session; `done`, `rm` and `park` asking on Codex; correct the "fixed command — `claude`" sentence under Permissions.
- [ ] **Step 3: `docs/toolbox.md`** — under Permissions, how Codex sessions get their approvals, with this stated plainly: **an approved command runs outside Codex's sandbox, in the repo's container. `go test` runs whatever is in the tree, with the container's network and mounts. On Codex that gives up a protection it has by default.** Plus the plain-command rule, and that a project's or your own Codex config changing `PATH` for commands would defeat the check.
- [ ] **Step 4: `CLAUDE.md`** — an `internal/agent` bullet and a "Codex sessions" section: why `--no-daemon` and `allow_login_shell=false`, why the hook flags must not vary, why the grants are a launch-time file and not `toolbox.json`, the subagent rule, and the spec's accepted gaps. Update the package count, the launcher paragraph and the pane-option list.
- [ ] **Step 5: Run the covering tests** (`docs/toolbox.md` is embedded in a skill, so `internal/skills` reads it)

---

## By hand, after the run

1. With both installed: `n`, `tab`, `enter`. Accept Codex's folder and hook prompts. See working, waiting, idle; answer a dialog with a digit; `d`; `s`.
2. In that session ask for `go test ./internal/agent`: it runs with no prompt. Ask for `go test ./internal/agent | tail -1`: it asks.
3. Ask it to run `coop work done` on a throwaway card: it asks.
4. Take a planned card to Codex from the board and let `sdd` run. Interrupt it, close the session, and resume it on Claude.
