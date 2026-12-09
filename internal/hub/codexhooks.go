package hub

import (
	"strconv"
	"strings"
	"time"
)

// codexHookEvents is every event coop registers with Codex, with the
// timeout it asks for. Interrupt and SessionEnd are capped at 3s by Codex.
var codexHookEvents = []struct {
	name    string
	timeout int
}{
	{"SessionStart", 5},
	{"UserPromptSubmit", 5},
	{"PostToolUse", 5},
	{"PermissionRequest", 5},
	{"Stop", 5},
	{"Interrupt", 3},
	{"SessionEnd", 3},
}

// tomlString escapes s as the inside of a TOML basic string.
func tomlString(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// CodexHookFlags is the -c arguments that register coop hook codex on every
// event coop cares about, leading space included. Identical on every launch
// of one binary: Codex stores hook trust as a hash of the definition, so
// anything per-repo or per-session in here would ask for review each time.
func CodexHookFlags(exe string) string {
	cmd := tomlString(shellQuote(exe) + " hook codex")
	var b strings.Builder
	for _, ev := range codexHookEvents {
		arg := "hooks." + ev.name + `=[{hooks=[{type="command",command="` + cmd +
			`",timeout=` + strconv.Itoa(ev.timeout) + `}]}]`
		b.WriteString(" -c " + shellQuote(arg))
	}
	return b.String()
}

// SkipCodexSubagent is whether a hook event is a subagent's and so must
// not touch the row. Subagents share the parent's pane and session id but
// fire no Stop, so their PostToolUse would pin the row busy for good.
// Their permission dialogs are real, though, and a tool finishing on a
// waiting row is the dialog being answered.
func SkipCodexSubagent(tm Tmux, pane string, p HookPayload) bool {
	if p.AgentID == "" || p.Event == "PermissionRequest" {
		return false
	}
	if p.Event == "PostToolUse" {
		cur, err := tm.PaneOption(pane, ClaudeStatusMarker)
		return err != nil || cur != "waiting"
	}
	return true
}

// ApplyCodexHook is ApplyHook for a Codex session, where a subagent's
// events are mostly skipped and its dialog only borrows the row: once the
// dialog is answered the row goes back to what it was. A parent that had
// already stopped says nothing more, so calling it busy would be for good.
func ApplyCodexHook(tm Tmux, pane string, p HookPayload, now time.Time) error {
	if SkipCodexSubagent(tm, pane, p) {
		return nil
	}
	switch {
	case p.Event == "PermissionRequest":
		// Only the dialog that turns the row waiting decides what it goes
		// back to; the parent's own leaves nothing to go back to.
		// Best-effort: a missed write makes the row busy instead.
		cur, err := tm.PaneOption(pane, ClaudeStatusMarker)
		if err != nil || cur == "waiting" {
			break
		}
		if p.AgentID == "" {
			tm.UnsetPaneOption(pane, SubagentPriorMarker)
		} else {
			tm.SetPaneOption(pane, SubagentPriorMarker, cur)
		}
	case p.Event == "PostToolUse" && p.AgentID != "":
		if prior, err := tm.PaneOption(pane, SubagentPriorMarker); err == nil && prior == "idle" {
			p.Event = "Stop" // the event that means idle; busy is PostToolUse's own
		}
	}
	return ApplyHook(tm, pane, p, now)
}
