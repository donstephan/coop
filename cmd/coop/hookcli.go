package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"coop/internal/agent"
	"coop/internal/hub"
	"coop/internal/toolbox"
	"coop/internal/work"
)

// isHookCmd reports whether argv selects the hook subcommand — the
// status publisher Claude Code invokes (via the injected settings file)
// on every hook event.
func isHookCmd(args []string) bool {
	return len(args) > 0 && args[0] == "hook"
}

// hookSocket resolves the socket for this hook invocation from $TMUX
// alone, deliberately ignoring $COOP_SOCKET. It runs inside the exact
// pane it's about to mark, so the only socket that can be right is
// the one that pane actually lives on. Honoring an exported COOP_SOCKET here
// would have the hook write status onto a different tmux server — pane
// ids are per-server, so the write would silently mark nothing, or
// worse, some unrelated pane that happens to share the id.
func hookSocket(tmuxEnv string) string {
	if path, _, ok := strings.Cut(tmuxEnv, ","); ok && path != "" {
		return filepath.Base(path)
	}
	return "coop"
}

// runHookCLI publishes one hook event onto this pane's user options.
// It always returns 0, and prints nothing except the one thing below:
// hook stdout is parsed by Claude Code as JSON and stderr lands in the
// session's transcript, so every failure here is a silent no-op — the
// pane just stays on the title fallback until the next event. args is
// os.Args[1:]; "hook codex" means Codex is calling.
func runHookCLI(args []string, stdin io.Reader, stdout io.Writer, getenv func(string) string) int {
	p, ok := hub.ParseHookPayload(stdin)
	if !ok {
		return 0
	}
	// Before the pane gate, because it is not about the pane: a session's
	// toolbox is a property of its PATH, not of tmux.
	emitSessionNote(stdout, p, getenv, len(args) > 1 && args[1] == "codex")
	// Before the pane gate too, and before ApplyHook: an approved request
	// is answered at once, so the row must never be marked waiting for it.
	if len(args) > 1 && args[1] == "codex" && codexApproves(p, getenv) {
		stdout.Write([]byte(codexAllow)) // best-effort, like the note
		return 0
	}
	pane := getenv("TMUX_PANE")
	tmuxEnv := getenv("TMUX")
	if pane == "" || tmuxEnv == "" {
		return 0 // not in a tmux pane coop could mark
	}
	tm := hookTmux(hookSocket(tmuxEnv))
	apply := hub.ApplyHook
	if len(args) > 1 && args[1] == "codex" {
		apply = hub.ApplyCodexHook
	}
	// Best-effort: a failed write is one stale status; the next event
	// or the SessionEnd unset corrects it.
	_ = apply(tm, pane, p, time.Now())
	return 0
}

// hookTmux is the tmux the hook writes through, a var so a test can watch
// what the hook does to the row without a server.
var hookTmux = func(socket string) hub.Tmux { return &hub.ExecTmux{Socket: socket} }

// sessionNote resolves what this session should be told about its own
// toolbox. A var because what is worth testing here is the wiring — which event prints, in what
// envelope — and doing that against the real one would mean standing up a
// state tree under the developer's own home. What the note *says* is
// toolbox's to test, where the state root is redirectable.
var sessionNote = func(getenv func(string) string) string {
	return toolbox.SessionNote(toolbox.ShimDirOn(getenv("PATH")))
}

// workNote resolves what this session should be told about the work open
// in its repo. A var for the reason sessionNote is. Empty when the payload
// has no cwd or the cwd is in no repo.
var workNote = func(cwd string) string {
	if cwd == "" {
		return ""
	}
	root, err := work.RepoRoot(cwd)
	if err != nil {
		return ""
	}
	return work.SessionNote(root)
}

// hookOutput is Claude Code's SessionStart hook response: the string in
// additionalContext is appended to the session's context.
type hookOutput struct {
	HookSpecificOutput struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

// emitSessionNote is the one thing coop hook prints, and the exception to
// the silence the rest of this file keeps (up to two paragraphs: see below). It tells a session that its
// commands are containerized — which nothing else does, because a shim is
// deliberately invisible: claude types "go build" and the permission
// layer sees exactly that. Transparency is right for the common path and
// wrong at the moment something fails, where docker's bare "executable
// file not found" reads as a coop bug and a `go install` disappears into
// a $HOME nobody looks in.
//
// SessionStart rather than a CLAUDE.md, and the difference is the point.
// The only files Claude Code discovers are the repo's (committed, so it
// reaches sessions coop did not launch, where no shim is on PATH and the
// note is a lie — the same leak that put the toolbox grants in the
// injected --settings rather than in .claude/settings.json) and the
// user's global one (every project on the machine). This reaches exactly
// the sessions coop launched, carries nothing on disk, and is rebuilt
// from the running binary every time.
//
// Every source, deliberately including compact: that event is why this
// beats both a CLAUDE.md and --append-system-prompt, which are read once
// at launch. The failure being guarded is a model that has forgotten the
// toolchain is containerized 200k tokens in, so coming back after each
// compaction is the mechanism rather than a bonus.
//
// Stdout carries up to two paragraphs here — the toolbox note, then the
// work note — joined by a blank line, and nothing when both are empty.
//
// Silent on every failure path, like everything else here: a session
// missing this note behaves exactly as every session did before it
// existed.
func emitSessionNote(w io.Writer, p hub.HookPayload, getenv func(string) string, codex bool) {
	if w == nil || p.Event != "SessionStart" {
		return
	}
	var parts []string
	if n := sessionNote(getenv); n != "" {
		parts = append(parts, n)
	}
	if n := workNote(p.CWD); n != "" {
		parts = append(parts, n)
	}
	if codex {
		for i, part := range parts {
			parts[i] = agent.CodexSkillNames(part)
		}
		parts = append(parts, codexNote(toolbox.ShimNames(toolbox.ShimDirOn(getenv("PATH")))))
	}
	if len(parts) == 0 {
		return
	}
	note := strings.Join(parts, "\n\n")
	var out hookOutput
	out.HookSpecificOutput.HookEventName = p.Event
	out.HookSpecificOutput.AdditionalContext = note
	b, err := json.Marshal(out)
	if err != nil {
		return
	}
	w.Write(b) // best-effort: unreadable stdout is not worth a word anywhere
}

// codexAllow is Codex's PermissionRequest answer for "run it".
const codexAllow = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`

// codexGrants and codexResolves are vars for the reason sessionNote is: the
// wiring is what is worth testing here, and the real ones read the state
// tree under the developer's own home.
var (
	codexGrants   = toolbox.CodexGrantsFrom
	codexResolves = toolbox.ResolvesToShim
	// codexToolboxOn is nil while the toolbox is on and config.json parses.
	// Off, or unparseable, `coop tools exec` falls back to the host's copy of
	// the tool, so approving the shim would run that copy unsandboxed.
	codexToolboxOn = func() error { _, _, err := toolsSettings(); return err }
	// codexCoopIsSelf reports whether a bare `coop` on path runs this binary.
	codexCoopIsSelf = coopOnPathIsSelf
)

// coopOnPathIsSelf reports whether the first executable file named coop
// along path is the running binary. A directory on PATH the session can
// write ahead of the real one would otherwise run a planted coop outside
// the sandbox. A relative or empty entry that holds one is whatever the cwd
// says, so it fails; any error does too.
func coopOnPathIsSelf(path string) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	self, err := os.Stat(exe)
	if err != nil {
		return false
	}
	for _, dir := range filepath.SplitList(path) {
		st, err := os.Stat(filepath.Join(dir, "coop"))
		if err != nil || !st.Mode().IsRegular() || st.Mode()&0o111 == 0 {
			continue
		}
		return filepath.IsAbs(dir) && os.SameFile(st, self)
	}
	return false
}

// codexWorkVerbs is the `coop work` calls approved on Codex: the ones that
// need tmux and write nothing under .coop: finished and next, plus take,
// which is matched separately because it carries a slug. It is not
// work.Grants(), because approval takes the call out of the sandbox. The
// verbs that write under .coop would follow a symlink the session put
// there to anywhere on the host, and work inside the sandbox unasked
// anyway. take's one lock file lives in coop's own state directory.
var codexWorkVerbs = []string{"coop work finished", "coop work next"}

// codexApproves reports whether a Codex PermissionRequest is for a command
// the repo already allows. An approved command runs outside Codex's
// sandbox, so every check must pass and anything doubtful falls through to
// Codex's own prompt: one plain command (no shell syntax) that either is
// one of codexWorkVerbs or has leading words matching a grant the session
// was launched with and a name that really resolves to this repo's shim on
// the session's PATH. Neither passes when the coop or the shim it names is
// not the one this setup would run: a `coop` that is not this binary, or a
// toolbox switched off, which makes the shim run the host's tool.
func codexApproves(p hub.HookPayload, getenv func(string) string) bool {
	if p.Event != "PermissionRequest" || p.ToolName != "Bash" {
		return false
	}
	// A map, so that only a key spelt exactly "command" counts.
	var input map[string]any
	if json.Unmarshal(p.ToolInput, &input) != nil {
		return false
	}
	command, _ := input["command"].(string)
	words, ok := agent.SimpleCommand(command)
	if !ok {
		return false
	}
	path := getenv("PATH")
	if len(words) == 3 && agent.Granted(words, codexWorkVerbs) {
		return codexCoopIsSelf(path)
	}
	if len(words) == 4 && words[0] == "coop" && words[1] == "work" && words[2] == "take" && work.ValidSlug(words[3]) {
		return codexCoopIsSelf(path)
	}
	if codexToolboxOn() != nil {
		return false
	}
	shimDir := toolbox.ShimDirOn(path)
	if shimDir == "" || !agent.Granted(words, codexGrants(getenv(agent.GrantsEnv), shimDir)) {
		return false
	}
	return codexResolves(path, shimDir, words[0])
}

// codexNote is what only a Codex session needs told: its sandbox blocks
// docker and tmux, so shimmed tools and the granted coop work verbs must be
// asked for escalated on the first try, as one plain command so the
// PermissionRequest hook can approve it.
func codexNote(tools []string) string {
	var b strings.Builder
	b.WriteString("coop: this is a Codex session, and its sandbox blocks docker and tmux. ")
	b.WriteString("Ask for escalated permissions on the first try for ")
	if len(tools) > 0 {
		b.WriteString(strings.Join(tools, ", ") + ", and for ")
	}
	b.WriteString("`coop work` followed by finished, next, take, done, rm, park or priority. ")
	b.WriteString("Run each as one plain command, with no pipes, redirects or &&: coop approves the repo's allowed commands that way without asking. ")
	b.WriteString("coop's skills are named $coop-brainstorm, $coop-plan, $coop-sdd, $coop-tdd, $coop-debug, $coop-ledger, $coop-work and $coop-init.")
	return b.String()
}
