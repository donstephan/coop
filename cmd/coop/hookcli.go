package main

import (
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"time"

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
// pane just stays on the title fallback until the next event.
func runHookCLI(stdin io.Reader, stdout io.Writer, getenv func(string) string) int {
	p, ok := hub.ParseHookPayload(stdin)
	if !ok {
		return 0
	}
	// Before the pane gate, because it is not about the pane: a session's
	// toolbox is a property of its PATH, not of tmux.
	emitSessionNote(stdout, p, getenv)
	pane := getenv("TMUX_PANE")
	tmuxEnv := getenv("TMUX")
	if pane == "" || tmuxEnv == "" {
		return 0 // not in a tmux pane coop could mark
	}
	tm := &hub.ExecTmux{Socket: hookSocket(tmuxEnv)}
	// Best-effort: a failed write is one stale status; the next event
	// or the SessionEnd unset corrects it.
	_ = hub.ApplyHook(tm, pane, p, time.Now())
	return 0
}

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
func emitSessionNote(w io.Writer, p hub.HookPayload, getenv func(string) string) {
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
