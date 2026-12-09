package hub

import (
	"strings"
	"testing"
	"time"
)

func TestParseHookPayload(t *testing.T) {
	p, ok := ParseHookPayload(strings.NewReader(
		`{"hook_event_name":"Notification","session_id":"s1","cwd":"/home/user/alpha","notification_type":"idle_prompt"}`))
	if !ok || p.Event != "Notification" || p.SessionID != "s1" ||
		p.CWD != "/home/user/alpha" || p.NotificationType != "idle_prompt" {
		t.Fatalf("payload = %+v ok=%v", p, ok)
	}
	// A tool's input is its own business: any shape still carries the event.
	for _, in := range []string{`{"command":["ls"]}`, `"text"`, `[1]`, `null`, `7`} {
		p, ok := ParseHookPayload(strings.NewReader(
			`{"hook_event_name":"PostToolUse","tool_name":"mcp__x__y","tool_input":` + in + `}`))
		if !ok || p.Event != "PostToolUse" {
			t.Errorf("tool_input %s dropped the event", in)
		}
	}
	if _, ok := ParseHookPayload(strings.NewReader("not json")); ok {
		t.Error("garbage parsed as payload")
	}
	if _, ok := ParseHookPayload(strings.NewReader(`{"session_id":"s1"}`)); ok {
		t.Error("payload without hook_event_name accepted")
	}
}

func TestApplyHookStatusMapping(t *testing.T) {
	now := time.Unix(1753900200, 0)
	cases := []struct {
		name    string
		payload HookPayload
		status  string // "" = no status write expected
	}{
		{"prompt", HookPayload{Event: "UserPromptSubmit"}, "busy"},
		{"post tool", HookPayload{Event: "PostToolUse"}, "busy"},
		{"denied", HookPayload{Event: "PermissionDenied"}, "busy"},
		{"permission", HookPayload{Event: "PermissionRequest"}, "waiting"},
		{"notify permission", HookPayload{Event: "Notification", NotificationType: "permission_prompt"}, "waiting"},
		{"notify question", HookPayload{Event: "Notification", NotificationType: "elicitation_dialog"}, "waiting"},
		{"notify agent", HookPayload{Event: "Notification", NotificationType: "agent_needs_input"}, "waiting"},
		{"notify idle", HookPayload{Event: "Notification", NotificationType: "idle_prompt"}, "idle"},
		{"notify other", HookPayload{Event: "Notification", NotificationType: "auth_success"}, ""},
		{"stop", HookPayload{Event: "Stop"}, "idle"},
		{"start fresh", HookPayload{Event: "SessionStart", Source: "startup"}, "idle"},
		{"start resume", HookPayload{Event: "SessionStart", Source: "resume"}, "idle"},
		{"start clear", HookPayload{Event: "SessionStart", Source: "clear"}, "idle"},
		{"start compact", HookPayload{Event: "SessionStart", Source: "compact"}, ""},
		{"start fork", HookPayload{Event: "SessionStart", Source: "fork"}, ""},
		{"unknown event", HookPayload{Event: "SubagentStop"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTmux{}
			if err := ApplyHook(f, "%1", tc.payload, now); err != nil {
				t.Fatal(err)
			}
			if got := f.paneOpts["%1/"+ClaudeStatusMarker]; got != tc.status {
				t.Errorf("status = %q, want %q", got, tc.status)
			}
			wantSince := ""
			if tc.status != "" {
				wantSince = "1753900200"
			}
			if got := f.paneOpts["%1/"+ClaudeSinceMarker]; got != wantSince {
				t.Errorf("since = %q, want %q", got, wantSince)
			}
		})
	}
}

func TestApplyHookSessionStartIdentity(t *testing.T) {
	f := &fakeTmux{}
	// compact: identity still refreshes, status untouched
	err := ApplyHook(f, "%1", HookPayload{Event: "SessionStart", Source: "compact",
		SessionID: "s2", CWD: "/home/user/alpha"}, time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	if f.paneOpts["%1/"+ClaudeSessionMarker] != "s2" ||
		f.paneOpts["%1/"+ClaudeCWDMarker] != "/home/user/alpha" {
		t.Errorf("identity not written: %v", f.paneOpts)
	}
	if _, ok := f.paneOpts["%1/"+ClaudeStatusMarker]; ok {
		t.Error("compact wrote a status")
	}
}

func TestApplyHookSinceOnlyOnChange(t *testing.T) {
	f := &fakeTmux{}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(ApplyHook(f, "%1", HookPayload{Event: "UserPromptSubmit"}, time.Unix(100, 0)))
	must(ApplyHook(f, "%1", HookPayload{Event: "PostToolUse"}, time.Unix(200, 0)))
	if got := f.paneOpts["%1/"+ClaudeSinceMarker]; got != "100" {
		t.Errorf("busy→busy reset since to %q, want 100", got)
	}
	must(ApplyHook(f, "%1", HookPayload{Event: "Stop"}, time.Unix(300, 0)))
	if got := f.paneOpts["%1/"+ClaudeSinceMarker]; got != "300" {
		t.Errorf("busy→idle since = %q, want 300", got)
	}
}

// Identity isn't only a SessionStart write: every payload carries
// session_id/cwd, so a status change on a pane that never got a
// SessionStart (or whose one write failed) still heals it.
func TestApplyHookIdentityHealsOnStatusChange(t *testing.T) {
	f := &fakeTmux{}
	err := ApplyHook(f, "%1", HookPayload{Event: "UserPromptSubmit",
		SessionID: "s3", CWD: "/home/user/alpha"}, time.Unix(10, 0))
	if err != nil {
		t.Fatal(err)
	}
	if f.paneOpts["%1/"+ClaudeSessionMarker] != "s3" ||
		f.paneOpts["%1/"+ClaudeCWDMarker] != "/home/user/alpha" {
		t.Errorf("identity not healed on status change: %v", f.paneOpts)
	}
	// busy→busy: PaneOption reads the status unchanged, so the whole
	// branch — since AND identity — is skipped, not just since.
	f.paneOpts["%1/"+ClaudeSessionMarker] = "stale"
	if err := ApplyHook(f, "%1", HookPayload{Event: "PostToolUse",
		SessionID: "s3", CWD: "/home/user/alpha"}, time.Unix(20, 0)); err != nil {
		t.Fatal(err)
	}
	if f.paneOpts["%1/"+ClaudeSessionMarker] != "stale" {
		t.Error("busy→busy repeat rewrote identity")
	}
}

func TestApplyHookSessionEndClears(t *testing.T) {
	f := &fakeTmux{}
	if err := ApplyHook(f, "%1", HookPayload{Event: "SessionStart", Source: "startup",
		SessionID: "s1", CWD: "/home/user/alpha"}, time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if err := ApplyHook(f, "%1", HookPayload{Event: "SessionEnd"}, time.Unix(2, 0)); err != nil {
		t.Fatal(err)
	}
	if len(f.paneOpts) != 0 {
		t.Errorf("options left after SessionEnd: %v", f.paneOpts)
	}
}

// The finished mark is set by a skill's last tool call, so the PostToolUse
// that call itself fires must leave it; only the human coming back (a new
// prompt, or the conversation started over) clears it.
func TestApplyHookFinishedMark(t *testing.T) {
	cases := []struct {
		name    string
		payload HookPayload
		cleared bool
	}{
		{"prompt", HookPayload{Event: "UserPromptSubmit"}, true},
		{"start fresh", HookPayload{Event: "SessionStart", Source: "startup"}, true},
		{"start resume", HookPayload{Event: "SessionStart", Source: "resume"}, true},
		{"start clear", HookPayload{Event: "SessionStart", Source: "clear"}, true},
		{"session end", HookPayload{Event: "SessionEnd"}, true},
		{"post tool", HookPayload{Event: "PostToolUse"}, false},
		{"stop", HookPayload{Event: "Stop"}, false},
		{"start compact", HookPayload{Event: "SessionStart", Source: "compact"}, false},
		{"permission", HookPayload{Event: "PermissionRequest"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTmux{}
			// Already busy, so a prompt is not a status change: the
			// clear must not hide behind the no-change early return.
			f.SetPaneOption("%1", ClaudeStatusMarker, "busy")
			f.SetPaneOption("%1", FinishedMarker, "1")
			if err := ApplyHook(f, "%1", tc.payload, time.Unix(5, 0)); err != nil {
				t.Fatal(err)
			}
			_, kept := f.paneOpts["%1/"+FinishedMarker]
			if kept == tc.cleared {
				t.Errorf("finished kept = %v, want cleared = %v", kept, tc.cleared)
			}
		})
	}
}

// TestHookEventsCoverage binds hookEvents (hooksettings.go — what coop
// registers in the injected settings file) to hookAction (what ApplyHook
// actually does with each event). Nothing else enforces that pairing: an
// event added to one list and not the other would either register a
// hook Claude Code fires and coop silently ignores, or leave hookAction
// with a case that never runs because nothing invokes it.
func TestHookEventsCoverage(t *testing.T) {
	// One representative payload per event, shaped to take the branch
	// that actually produces a write (SessionStart needs a "startup"
	// source, Notification a needs-input type — see hookAction).
	samples := map[string]HookPayload{
		"SessionStart":      {Event: "SessionStart", Source: "startup", SessionID: "s1", CWD: "/home/user/alpha"},
		"UserPromptSubmit":  {Event: "UserPromptSubmit"},
		"PostToolUse":       {Event: "PostToolUse"},
		"PermissionRequest": {Event: "PermissionRequest"},
		"PermissionDenied":  {Event: "PermissionDenied"},
		"Notification":      {Event: "Notification", NotificationType: "permission_prompt"},
		"Stop":              {Event: "Stop"},
		"SessionEnd":        {Event: "SessionEnd"},
	}

	got := map[string]bool{}
	for _, ev := range hookEvents {
		got[ev] = true
	}
	if len(got) != len(hookEvents) {
		t.Fatalf("hookEvents has duplicate entries: %v", hookEvents)
	}
	if len(got) != len(samples) {
		t.Fatalf("hookEvents has %d events, sample map has %d — keep them in step",
			len(got), len(samples))
	}
	for ev := range samples {
		if !got[ev] {
			t.Errorf("sample event %q is not in hookEvents", ev)
		}
	}

	// Every registered event must produce a non-no-op action for its
	// sample shape — a status write, an identity refresh, or a clear.
	for ev, p := range samples {
		status, identity, clear := hookAction(p)
		if status == "" && !identity && !clear {
			t.Errorf("%s: hookAction is a no-op for %+v", ev, p)
		}
	}

	// And the reverse: hookAction must not react to an event name
	// hookEvents never registers — that would be a case nothing can
	// ever reach, the same drift from the other direction.
	for _, ev := range []string{"SubagentStop", "PreCompact", "PreToolUse"} {
		if got[ev] {
			t.Fatalf("test fixture %q collides with a real hookEvents entry", ev)
		}
		status, identity, clear := hookAction(HookPayload{Event: ev,
			Source: "startup", NotificationType: "permission_prompt"})
		if status != "" || identity || clear {
			t.Errorf("hookAction handles unregistered event %q", ev)
		}
	}
}

func TestApplyHookInterrupt(t *testing.T) {
	tm := &fakeTmux{}
	now := time.Unix(1753900200, 0)
	ApplyHook(tm, "%1", HookPayload{Event: "UserPromptSubmit", SessionID: "s"}, now)
	ApplyHook(tm, "%1", HookPayload{Event: "Interrupt", SessionID: "s"}, now)
	if got := tm.paneOpts["%1/"+ClaudeStatusMarker]; got != "idle" {
		t.Errorf("status after Interrupt = %q, want idle", got)
	}
}

func TestSkipCodexSubagent(t *testing.T) {
	cases := []struct {
		event, status string
		agent         string
		want          bool
	}{
		{"PermissionRequest", "busy", "a1", false},
		{"PostToolUse", "waiting", "a1", false},
		{"PostToolUse", "idle", "a1", true},
		{"PostToolUse", "busy", "a1", true},
		{"UserPromptSubmit", "idle", "a1", true},
		{"PostToolUse", "idle", "", false},
		{"UserPromptSubmit", "idle", "", false},
	}
	for _, tc := range cases {
		tm := &fakeTmux{paneOpts: map[string]string{"%1/" + ClaudeStatusMarker: tc.status}}
		got := SkipCodexSubagent(tm, "%1", HookPayload{Event: tc.event, AgentID: tc.agent})
		if got != tc.want {
			t.Errorf("%s/%s agent=%q: skip = %v, want %v", tc.event, tc.status, tc.agent, got, tc.want)
		}
	}
}

// A subagent's dialog borrows the row: answered, the row goes back to what
// it was before, since the parent may have stopped and will not say so
// again.
func TestApplyCodexHookRestoresAfterSubagentDialog(t *testing.T) {
	type ev struct{ event, agent string }
	ask, used := ev{"PermissionRequest", "a1"}, ev{"PostToolUse", "a1"}
	cases := []struct {
		name string
		evs  []ev
		want string
		// open is set where a dialog is still open after the events, so the
		// row must read needs input from Codex's title.
		open bool
	}{
		{"parent stopped", []ev{{"Stop", ""}, ask, used}, "idle", false},
		{"asking", []ev{{"Stop", ""}, ask}, "waiting", false},
		{"parent busy", []ev{{"UserPromptSubmit", ""}, ask, used}, "busy", false},
		// a1's answer publishes idle, but a2's dialog is still open and the
		// title says so.
		{"second dialog while waiting", []ev{{"Stop", ""}, ask, {"PermissionRequest", "a2"}, used}, "idle", true},
		{"both answered", []ev{{"Stop", ""}, ask, {"PermissionRequest", "a2"}, used, {"PostToolUse", "a2"}}, "idle", false},
		{"two in turn", []ev{{"Stop", ""}, ask, used, {"UserPromptSubmit", ""}, ask, used}, "busy", false},
		{"stale under the parent's own dialog",
			[]ev{{"Stop", ""}, ask, used, {"UserPromptSubmit", ""}, {"PermissionRequest", ""}, used}, "busy", false},
	}
	for _, tc := range cases {
		tm := &fakeTmux{}
		for i, e := range tc.evs {
			p := HookPayload{Event: e.event, AgentID: e.agent, SessionID: "s"}
			if err := ApplyCodexHook(tm, "%1", p, time.Unix(int64(100+i), 0)); err != nil {
				t.Fatal(err)
			}
		}
		if got := tm.paneOpts["%1/"+ClaudeStatusMarker]; got != tc.want {
			t.Errorf("%s: status = %q, want %q", tc.name, got, tc.want)
		}
		if tc.open {
			pane := Pane{Title: "[ ! ] Action Required | fix valve", Claude: &ClaudeState{Status: tm.paneOpts["%1/"+ClaudeStatusMarker]}}
			if got := StatusFor(pane); got != StatusNeedsInput {
				t.Errorf("%s: row = %v, want needs input", tc.name, got)
			}
		}
		if err := ApplyCodexHook(tm, "%1", HookPayload{Event: "SessionEnd"}, time.Unix(900, 0)); err != nil {
			t.Fatal(err)
		}
		if len(tm.paneOpts) != 0 {
			t.Errorf("%s: options left after SessionEnd: %v", tc.name, tm.paneOpts)
		}
	}
}
