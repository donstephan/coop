package hub

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestCodexHookFlags(t *testing.T) {
	got := CodexHookFlags("/home/user/bin/coop")
	want := ` -c 'hooks.SessionStart=[{hooks=[{type="command",command="'\''/home/user/bin/coop'\'' hook codex",timeout=5}]}]'`
	if !strings.HasPrefix(got, want) {
		t.Fatalf("got %s", got)
	}
	for _, ev := range []string{"SessionStart", "UserPromptSubmit", "PostToolUse", "PermissionRequest", "Stop", "Interrupt", "SessionEnd"} {
		if strings.Count(got, "hooks."+ev+"=") != 1 {
			t.Errorf("%s not registered once", ev)
		}
	}
	if strings.Count(got, "timeout=3") != 2 {
		t.Error("Interrupt and SessionEnd must use Codex's 3s maximum")
	}
	if got != CodexHookFlags("/home/user/bin/coop") {
		t.Error("flags must be identical every time")
	}
}

func TestCodexHookFlagsQuoting(t *testing.T) {
	exe := `/home/user/my "bin"/co'op`
	out, err := exec.Command("sh", "-c", `printf '%s\n' `+CodexHookFlags(exe)).Output()
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(lines) != 2*len(codexHookEvents) {
		t.Fatalf("shell saw %d words, want %d", len(lines), 2*len(codexHookEvents))
	}
	_, rest, _ := strings.Cut(lines[1], `command="`)
	enc, _, _ := strings.Cut(rest, `",timeout=`)
	dec := strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(enc)
	if want := shellQuote(exe) + " hook codex"; dec != want {
		t.Errorf("decoded command = %s, want %s", dec, want)
	}
}

// A subagent fires no Stop, so its PostToolUse on a settled row would pin it
// busy for good; ApplyCodexHook must leave the row alone.
func TestApplyCodexHookIgnoresSubagentTraffic(t *testing.T) {
	for _, status := range []string{"idle", "busy"} {
		for _, event := range []string{"PostToolUse", "UserPromptSubmit", "SessionStart"} {
			tm := &fakeTmux{paneOpts: map[string]string{"%1/" + ClaudeStatusMarker: status}}
			p := HookPayload{Event: event, AgentID: "a1", SessionID: "s", Source: "startup"}
			if err := ApplyCodexHook(tm, "%1", p, time.Unix(100, 0)); err != nil {
				t.Fatal(err)
			}
			if got := tm.paneOpts["%1/"+ClaudeStatusMarker]; got != status {
				t.Errorf("%s from a subagent on a %s row left %q", event, status, got)
			}
		}
	}
}
