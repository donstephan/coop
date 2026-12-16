package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"coop/internal/agent"
	"coop/internal/hub"
	"coop/internal/toolbox"
	"coop/internal/work"
)

// Outside a tmux pane (or with garbage stdin) the hook is a silent
// no-op that still exits 0 — a hook must never disturb its session.
// Silent is asserted on stdout too: Claude Code parses it as JSON, and a
// stray byte from an event with nothing to say would land in the
// session's context.
func TestRunHookCLINoOps(t *testing.T) {
	cases := []struct {
		name  string
		stdin string
		vars  map[string]string
	}{
		{"no env", `{"hook_event_name":"Stop"}`, nil},
		{"bad stdin", "not json", map[string]string{
			"TMUX_PANE": "%1", "TMUX": "/tmp/tmux-1000/coop,1,0"}},
		// $TMUX set but no pane id: e.g. a hook fired from a script run
		// by hand in a tmux window rather than from Claude Code itself.
		{"tmux set, no pane", `{"hook_event_name":"Stop"}`, map[string]string{
			"TMUX": "/tmp/tmux-1000/coop,1,0"}},
		// A SessionStart on an unshimmed session: the note is the one
		// thing this command prints, and a repo with no toolbox says
		// nothing at all.
		{"session start, no toolbox", `{"hook_event_name":"SessionStart"}`,
			map[string]string{"PATH": "/usr/bin:/bin"}},
	}
	// A cwd in no repo: the real workNote must say nothing.
	cases = append(cases, struct {
		name  string
		stdin string
		vars  map[string]string
	}{"session start, cwd in no repo",
		`{"hook_event_name":"SessionStart","cwd":` + strconv.Quote(t.TempDir()) + `}`,
		map[string]string{"PATH": "/usr/bin:/bin"}})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A nil map still answers every lookup with "", same as a
			// genuinely unset env var — no need for a separate branch.
			getenv := func(k string) string { return tc.vars[k] }
			var out bytes.Buffer
			if code := runHookCLI([]string{"hook"}, strings.NewReader(tc.stdin), &out, getenv); code != 0 {
				t.Errorf("exit = %d, want 0", code)
			}
			if out.Len() != 0 {
				t.Errorf("stdout = %q, want empty", out.String())
			}
		})
	}
}

// The session note rides out on SessionStart as additionalContext, and
// only on SessionStart: every other event's stdout is parsed for a
// decision this command never makes.
func TestRunHookCLIEmitsSessionNote(t *testing.T) {
	old := sessionNote
	sessionNote = func(func(string) string) string { return "shimmed: go python3" }
	t.Cleanup(func() { sessionNote = old })

	// Every SessionStart source, compact emphatically included: a note
	// read once at launch is gone the first time the window is squeezed,
	// which is exactly when the session has stopped knowing this.
	for _, source := range []string{"startup", "resume", "clear", "compact", "fork"} {
		var out bytes.Buffer
		in := `{"hook_event_name":"SessionStart","source":"` + source + `"}`
		runHookCLI([]string{"hook"}, strings.NewReader(in), &out, func(string) string { return "" })
		var got hookOutput
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("%s: stdout is not the documented hook JSON: %v (%q)",
				source, err, out.String())
		}
		if got.HookSpecificOutput.HookEventName != "SessionStart" {
			t.Errorf("%s: hookEventName = %q", source, got.HookSpecificOutput.HookEventName)
		}
		if got.HookSpecificOutput.AdditionalContext != "shimmed: go python3" {
			t.Errorf("%s: additionalContext = %q", source, got.HookSpecificOutput.AdditionalContext)
		}
	}

	// And nothing else prints, however much there is to say: Claude Code
	// parses these events' stdout for decisions coop never makes.
	for _, event := range []string{"Stop", "PostToolUse", "PermissionRequest", "SessionEnd"} {
		var out bytes.Buffer
		in := `{"hook_event_name":"` + event + `"}`
		runHookCLI([]string{"hook"}, strings.NewReader(in), &out, func(string) string { return "" })
		if out.Len() != 0 {
			t.Errorf("%s printed %q, want empty", event, out.String())
		}
	}
}

func TestIsHookCmd(t *testing.T) {
	if !isHookCmd([]string{"hook"}) || isHookCmd([]string{"work"}) || isHookCmd(nil) {
		t.Error("isHookCmd misdetects")
	}
}

func TestRunHookCLIComposesNotes(t *testing.T) {
	oldS, oldW := sessionNote, workNote
	t.Cleanup(func() { sessionNote, workNote = oldS, oldW })
	var gotCWD string
	cases := []struct{ tb, wk, want string }{
		{"T", "W", "T\n\nW"},
		{"T", "", "T"},
		{"", "W", "W"},
		{"", "", ""},
	}
	for _, tc := range cases {
		sessionNote = func(func(string) string) string { return tc.tb }
		workNote = func(cwd string) string { gotCWD = cwd; return tc.wk }
		var out bytes.Buffer
		in := `{"hook_event_name":"SessionStart","cwd":"/home/user/sprocket-v2"}`
		runHookCLI([]string{"hook"}, strings.NewReader(in), &out, func(string) string { return "" })
		if gotCWD != "/home/user/sprocket-v2" {
			t.Errorf("workNote cwd = %q", gotCWD)
		}
		if tc.want == "" {
			if out.Len() != 0 {
				t.Errorf("(%q,%q) printed %q, want empty", tc.tb, tc.wk, out.String())
			}
			continue
		}
		var got hookOutput
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("(%q,%q): %v (%q)", tc.tb, tc.wk, err, out.String())
		}
		if got.HookSpecificOutput.AdditionalContext != tc.want {
			t.Errorf("(%q,%q): additionalContext = %q, want %q",
				tc.tb, tc.wk, got.HookSpecificOutput.AdditionalContext, tc.want)
		}
	}
}

func TestWorkNoteFromPayloadCWD(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git", "HEAD"), 0o755); err != nil {
		t.Fatal(err)
	}
	card, err := work.Add(repo, "fix the sprocket", work.AddOptions{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "pkg", "deep")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := workNote(sub); !strings.Contains(got, card.Slug) {
		t.Errorf("workNote(%q) = %q, want it to contain %q", sub, got, card.Slug)
	}
}

func TestCodexHookApproves(t *testing.T) {
	root := toolbox.StateRoot()
	if root == "" {
		t.Skip("no state root")
	}
	shimDir := filepath.Join(root, "sprocket-v2-0123456789ab", "bin")
	env := map[string]string{"PATH": shimDir + ":/usr/bin", agent.GrantsEnv: "launch list"}

	var resolves bool
	var grants []string
	oldG, oldR, oldT, oldC := codexGrants, codexResolves, codexToolboxOn, codexCoopIsSelf
	var toolboxErr error
	var coopSelf = true
	codexToolboxOn = func() error { return toolboxErr }
	codexCoopIsSelf = func(path string) bool {
		if path != env["PATH"] {
			t.Errorf("codexCoopIsSelf(%q), want the session's PATH", path)
		}
		return coopSelf
	}
	codexGrants = func(list, dir string) []string {
		if list != "launch list" || dir != shimDir {
			t.Errorf("codexGrants(%q, %q), want the session's own", list, dir)
		}
		return grants
	}
	codexResolves = func(string, string, string) bool { return resolves }
	t.Cleanup(func() { codexGrants, codexResolves, codexToolboxOn, codexCoopIsSelf = oldG, oldR, oldT, oldC })

	cases := []struct {
		name, tool, cmd string
		grants          []string
		resolves, want  bool
	}{
		{"work finished", "Bash", "coop work finished", nil, false, true},
		{"work next", "Bash", "coop work next", nil, false, true},
		{"work take", "Bash", "coop work take 2026-01-02-alpha", nil, false, true},
		{"work sessions asks", "Bash", "coop work sessions", nil, false, false},
		{"work status asks", "Bash", "coop work status", nil, false, false},
		{"operand", "Bash", "coop work next x", nil, false, false},
		{"quoted into one word", "Bash", "coop 'work next'", nil, false, false},
		{"add asks", "Bash", "coop work add x", nil, false, false},
		{"ledger add asks", "Bash", "coop work ledger add --files a.go x", nil, false, false},
		{"approve asks", "Bash", "coop work approve alpha", nil, false, false},
		{"launch asks", "Bash", "coop work launch alpha", nil, false, false},
		{"watch asks", "Bash", "coop work watch", nil, false, false},
		{"toolbox grant", "Bash", "go test ./...", []string{"go test"}, true, true},
		{"not resolving to shim", "Bash", "go test ./...", []string{"go test"}, false, false},
		{"no grants", "Bash", "go test ./...", nil, true, false},
		{"chained", "Bash", "go test ./... && rm x", []string{"go test"}, true, false},
		{"done asks", "Bash", "coop work done alpha", nil, false, false},
		{"other tool", "apply_patch", "coop work finished", nil, false, false},
	}
	const allow = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
	run := func(tool string, input any) string {
		in, _ := json.Marshal(map[string]any{
			"hook_event_name": "PermissionRequest", "tool_name": tool, "tool_input": input,
		})
		var out bytes.Buffer
		runHookCLI([]string{"hook", "codex"}, bytes.NewReader(in), &out, func(k string) string { return env[k] })
		return out.String()
	}
	for _, input := range []any{nil, "coop work next", 7, []string{"coop work next"},
		map[string]any{"command": []string{"coop", "work", "status"}},
		map[string]any{"Command": "coop work next"}} {
		if got := run("Bash", input); got != "" {
			t.Errorf("input %v: stdout = %q, want empty", input, got)
		}
	}
	for _, c := range cases {
		grants, resolves = c.grants, c.resolves
		toolboxErr, coopSelf = nil, true
		in, _ := json.Marshal(map[string]any{
			"hook_event_name": "PermissionRequest", "tool_name": c.tool,
			"tool_input": map[string]string{"command": c.cmd},
		})
		var out bytes.Buffer
		runHookCLI([]string{"hook", "codex"}, bytes.NewReader(in), &out, func(k string) string { return env[k] })
		want := ""
		if c.want {
			want = allow
		}
		if out.String() != want {
			t.Errorf("%s: stdout = %q, want %q", c.name, out.String(), want)
		}
		// The same payload from Claude prints nothing.
		out.Reset()
		runHookCLI([]string{"hook"}, bytes.NewReader(in), &out, func(k string) string { return env[k] })
		if out.Len() != 0 {
			t.Errorf("%s (claude): stdout = %q, want empty", c.name, out.String())
		}
	}
}

func TestCodexSessionNote(t *testing.T) {
	oldS, oldW := sessionNote, workNote
	t.Cleanup(func() { sessionNote, workNote = oldS, oldW })
	const tail = "coop's skills are named $coop-brainstorm, $coop-plan, $coop-sdd, $coop-tdd, $coop-debug, $coop-ledger, $coop-work and $coop-init."
	context := func(args []string) string {
		var out bytes.Buffer
		in := `{"hook_event_name":"SessionStart","source":"startup"}`
		runHookCLI(args, strings.NewReader(in), &out, func(string) string { return "" })
		if out.Len() == 0 {
			return ""
		}
		var got hookOutput
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("stdout is not hook JSON: %v (%q)", err, out.String())
		}
		return got.HookSpecificOutput.AdditionalContext
	}

	sessionNote = func(func(string) string) string { return "toolbox: see /coop:init" }
	workNote = func(string) string { return "work" }
	got := context([]string{"hook", "codex"})
	if !strings.Contains(got, "$coop-init") || strings.Contains(got, "/coop:init") {
		t.Errorf("codex note = %q, want $coop-init and no /coop:init", got)
	}
	if !strings.HasSuffix(got, tail) || !strings.Contains(got, "this is a Codex session") {
		t.Errorf("codex note = %q, want it to end with the codex paragraph", got)
	}
	got = context([]string{"hook"})
	if !strings.Contains(got, "/coop:init") || strings.Contains(got, "Codex session") {
		t.Errorf("claude note = %q, want /coop:init and no codex paragraph", got)
	}

	sessionNote = func(func(string) string) string { return "" }
	workNote = func(string) string { return "" }
	if got := context([]string{"hook", "codex"}); !strings.HasSuffix(got, tail) {
		t.Errorf("codex note with empty seams = %q, want the paragraph alone", got)
	}
}

// Two more reasons to ask: with the toolbox off or config.json unparseable
// the shim runs the host's copy of the tool, and a `coop` on PATH that is not
// this binary may be a planted one.
func TestCodexHookAsksWhenSetupCannotBeTrusted(t *testing.T) {
	root := toolbox.StateRoot()
	if root == "" {
		t.Skip("no state root")
	}
	shimDir := filepath.Join(root, "sprocket-v2-0123456789ab", "bin")
	env := map[string]string{"PATH": shimDir + ":/usr/bin"}
	oldG, oldR, oldT, oldC := codexGrants, codexResolves, codexToolboxOn, codexCoopIsSelf
	t.Cleanup(func() { codexGrants, codexResolves, codexToolboxOn, codexCoopIsSelf = oldG, oldR, oldT, oldC })
	codexGrants = func(string, string) []string { return []string{"go test"} }
	codexResolves = func(string, string, string) bool { return true }
	var toolboxErr error
	coopSelf := true
	codexToolboxOn = func() error { return toolboxErr }
	codexCoopIsSelf = func(string) bool { return coopSelf }

	run := func(event, cmd string) string {
		in, _ := json.Marshal(map[string]any{
			"hook_event_name": event, "tool_name": "Bash",
			"tool_input": map[string]string{"command": cmd},
		})
		var out bytes.Buffer
		runHookCLI([]string{"hook", "codex"}, bytes.NewReader(in), &out, func(k string) string { return env[k] })
		return out.String()
	}
	if got := run("PermissionRequest", "go test ./..."); got == "" {
		t.Fatalf("baseline: go test should be approved")
	}
	if got := run("PermissionRequest", "coop work next"); got == "" {
		t.Fatalf("baseline: coop work next should be approved")
	}
	for _, event := range []string{"PreToolUse", "PostToolUse", "UserPromptSubmit", "Stop", ""} {
		if got := run(event, "go test ./..."); got != "" {
			t.Errorf("%q event: stdout = %q, want empty", event, got)
		}
		if got := run(event, "coop work next"); got != "" {
			t.Errorf("%q event (work verb): stdout = %q, want empty", event, got)
		}
	}
	toolboxErr = errors.New("toolbox is disabled in config.json")
	if got := run("PermissionRequest", "go test ./..."); got != "" {
		t.Errorf("toolbox off: stdout = %q, want empty", got)
	}
	if got := run("PermissionRequest", "coop work next"); got == "" {
		t.Errorf("toolbox off: a coop work verb does not depend on it, want approved")
	}
	toolboxErr = nil
	coopSelf = false
	if got := run("PermissionRequest", "coop work next"); got != "" {
		t.Errorf("coop is not this binary: stdout = %q, want empty", got)
	}
	if got := run("PermissionRequest", "go test ./..."); got == "" {
		t.Errorf("coop is not this binary: a toolbox command never runs coop, want approved")
	}
}

// The real toolbox check reads config.json: switched off, or unparseable,
// it must refuse.
func TestCodexToolboxOnReadsConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgDir := filepath.Join(home, ".config", "coop")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(cfgDir, "config.json")
	for _, c := range []struct {
		name, body string
		wantErr    bool
	}{
		{"on", `{}`, false},
		{"off", `{"toolbox":{"enabled":false}}`, true},
		{"unparseable", `{"toolbox":`, true},
	} {
		if err := os.WriteFile(cfg, []byte(c.body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := codexToolboxOn(); (err != nil) != c.wantErr {
			t.Errorf("%s: codexToolboxOn() = %v, want error %v", c.name, err, c.wantErr)
		}
	}
}

func TestCoopOnPathIsSelf(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	dirOf := func(link bool) string {
		d := t.TempDir()
		if link {
			if err := os.Symlink(exe, filepath.Join(d, "coop")); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(filepath.Join(d, "coop"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	real, planted := dirOf(true), dirOf(false)
	empty := t.TempDir()
	rel := dirOf(false)
	if err := os.Symlink(filepath.Join(rel, "coop"), filepath.Join(filepath.Dir(rel), "coop")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(rel))
	sep := string(os.PathListSeparator)
	for _, c := range []struct {
		name, path string
		want       bool
	}{
		{"the binary", real, true},
		{"after a dir without coop", empty + sep + real, true},
		{"planted first", planted + sep + real, false},
		{"planted only", planted, false},
		{"not on path", empty, false},
		{"relative entry holding one", "." + sep + real, false},
		{"empty entry holding one", sep + real, false},
		{"named relative entry holding one", filepath.Base(rel) + sep + real, false},
		{"empty path", "", false},
	} {
		if got := coopOnPathIsSelf(c.path); got != c.want {
			t.Errorf("%s: = %v, want %v", c.name, got, c.want)
		}
	}
}

// recTmux is the part of tmux the hook writes through, kept in a map.
type recTmux struct {
	hub.Tmux
	opts   map[string]string
	writes int
}

func (r *recTmux) PaneOption(pane, name string) (string, error) { return r.opts[pane+"/"+name], nil }
func (r *recTmux) SetPaneOption(pane, name, value string) error {
	r.writes++
	r.opts[pane+"/"+name] = value
	return nil
}
func (r *recTmux) UnsetPaneOption(pane, name string) error {
	r.writes++
	delete(r.opts, pane+"/"+name)
	return nil
}

func TestCodexHookRowHandling(t *testing.T) {
	tm := &recTmux{opts: map[string]string{}}
	oldTm, oldG, oldR, oldT, oldC := hookTmux, codexGrants, codexResolves, codexToolboxOn, codexCoopIsSelf
	t.Cleanup(func() {
		hookTmux, codexGrants, codexResolves, codexToolboxOn, codexCoopIsSelf = oldTm, oldG, oldR, oldT, oldC
	})
	hookTmux = func(string) hub.Tmux { return tm }
	codexGrants = func(string, string) []string { return []string{"go test"} }
	codexResolves = func(string, string, string) bool { return true }
	codexToolboxOn = func() error { return nil }
	codexCoopIsSelf = func(string) bool { return true }

	root := toolbox.StateRoot()
	if root == "" {
		t.Skip("no state root")
	}
	env := map[string]string{
		"PATH": filepath.Join(root, "sprocket-v2-0123456789ab", "bin") + ":/usr/bin",
		"TMUX": "/tmp/tmux-1000/coop,1,0", "TMUX_PANE": "%1",
	}
	send := func(args []string, payload map[string]any) string {
		in, _ := json.Marshal(payload)
		var out bytes.Buffer
		runHookCLI(args, bytes.NewReader(in), &out, func(k string) string { return env[k] })
		return out.String()
	}
	cdx := []string{"hook", "codex"}
	status := func() string { return tm.opts["%1/"+hub.ClaudeStatusMarker] }
	req := func(cmd string) map[string]any {
		return map[string]any{
			"hook_event_name": "PermissionRequest", "tool_name": "Bash", "session_id": "s",
			"tool_input": map[string]string{"command": cmd},
		}
	}

	// An approved request is answered at once: the row never reads waiting.
	if out := send(cdx, req("go test ./...")); out == "" {
		t.Fatal("go test should be approved")
	}
	if tm.writes != 0 || status() != "" {
		t.Errorf("an approved request wrote %d options, status %q; want none", tm.writes, status())
	}
	// A request that asks marks the row waiting.
	if out := send(cdx, req("rm -rf x")); out != "" || status() != "waiting" {
		t.Errorf("asked request: stdout %q, status %q, want empty and waiting", out, status())
	}

	// Subagent traffic stays off a Codex row, but not a Claude one.
	tm.opts = map[string]string{}
	send(cdx, map[string]any{"hook_event_name": "Stop", "session_id": "s"})
	sub := map[string]any{"hook_event_name": "PostToolUse", "session_id": "s", "agent_id": "a1", "tool_name": "Bash"}
	send(cdx, sub)
	if status() != "idle" {
		t.Errorf("codex subagent PostToolUse moved the row to %q, want idle", status())
	}
	send([]string{"hook"}, sub)
	if status() != "busy" {
		t.Errorf("claude PostToolUse left the row %q, want busy", status())
	}
}

func TestCodexApprovesWorkVerbs(t *testing.T) {
	oldC, oldT := codexCoopIsSelf, codexToolboxOn
	t.Cleanup(func() { codexCoopIsSelf, codexToolboxOn = oldC, oldT })
	codexCoopIsSelf = func(string) bool { return true }
	codexToolboxOn = func() error { return nil }
	cases := map[string]bool{
		"coop work finished":              true,
		"coop work next":                  true,
		"coop work take 2026-01-02-alpha": true,
		"coop work take":                  false,
		"coop work take a b":              false,
		"coop work take ../x":             false,
		"coop work sessions":              false,
		"coop work status":                false,
		"coop work priority a high":       false,
		"coop work title a b":             false,
	}
	for cmd, want := range cases {
		in, _ := json.Marshal(map[string]any{
			"hook_event_name": "PermissionRequest", "tool_name": "Bash",
			"tool_input": map[string]string{"command": cmd},
		})
		var p hub.HookPayload
		if err := json.Unmarshal(in, &p); err != nil {
			t.Fatal(err)
		}
		p.Event = "PermissionRequest"
		if got := codexApproves(p, func(string) string { return "/usr/bin" }); got != want {
			t.Errorf("%q approved = %v, want %v", cmd, got, want)
		}
	}
}
