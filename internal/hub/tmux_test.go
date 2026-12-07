package hub

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// Real output shape: fields joined by \x1f (unit separator — pane titles
// can contain spaces and even tabs, but never \x1f). Everything after
// session_path is a user option (@coop, @coop_working, @coop_done_since,
// @coop_notified, the arbiter episode markers, the hook-published Claude
// state), empty when unset — paneFields of them in all.
func TestParsePanes(t *testing.T) {
	out := "roost\x1f%0\x1f795186\x1f✻ coop\x1f0\x1fcoop\x1f1753279140\x1f/home/user/coop\x1f1\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\n" +
		"sprocket-v2\x1f%8\x1f920957\x1f⠂ Simplify tmux session management\x1f1\x1fclaude\x1f1753286474\x1f/home/user/sprocket-v2\x1f\x1f1\x1f\x1f1\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\n"
	panes := parsePanes(out)
	if len(panes) != 2 {
		t.Fatalf("got %d panes, want 2", len(panes))
	}
	want := Pane{
		Session: "sprocket-v2", ID: "%8", PID: 920957,
		Title: "⠂ Simplify tmux session management",
		Bell:  true, Cmd: "claude",
		Path:         "/home/user/sprocket-v2",
		Created:      time.Unix(1753286474, 0),
		WorkingMark:  true,
		NotifiedMark: true,
	}
	if panes[1] != want {
		t.Fatalf("got %+v\nwant %+v", panes[1], want)
	}
	if panes[0].Bell {
		t.Fatal("pane 0 should not have bell set")
	}
	if !panes[0].Hub || panes[1].Hub {
		t.Fatalf("only pane 0 is a hub: got %v, %v", panes[0].Hub, panes[1].Hub)
	}
}

func TestParsePanesDoneSince(t *testing.T) {
	panes := parsePanes("s\x1f%1\x1f4242\x1ftitle\x1f0\x1fclaude\x1f100\x1f/tmp/s\x1f\x1f\x1f1753286000\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\n")
	if len(panes) != 1 || !panes[0].DoneSince.Equal(time.Unix(1753286000, 0)) {
		t.Fatalf("done-since should parse as unix time, got %+v", panes)
	}
	// Unset and garbage both read as zero — badge simply not armed.
	for _, raw := range []string{"", "notanumber"} {
		panes = parsePanes("s\x1f%1\x1f4242\x1ftitle\x1f0\x1fclaude\x1f100\x1f/tmp/s\x1f\x1f\x1f" + raw + "\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\n")
		if len(panes) != 1 || !panes[0].DoneSince.IsZero() {
			t.Fatalf("done-since %q should yield zero time, got %+v", raw, panes)
		}
	}
}

func TestParsePanesSkipsMalformed(t *testing.T) {
	out := "garbage line with no separators\n" +
		"ok\x1f%1\x1f4242\x1ftitle\x1f0\x1fclaude\x1f100\x1f/tmp/ok\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\n" +
		"\n"
	panes := parsePanes(out)
	if len(panes) != 1 || panes[0].Session != "ok" {
		t.Fatalf("got %+v, want just the ok pane", panes)
	}
}

func TestParsePanesBadTimestamp(t *testing.T) {
	panes := parsePanes("s\x1f%1\x1f4242\x1ftitle\x1f0\x1fclaude\x1fnotanumber\x1f/tmp/s\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\n")
	if len(panes) != 1 || !panes[0].Created.IsZero() {
		t.Fatalf("bad timestamp should yield zero time, got %+v", panes)
	}
}

// An unreadable pid reads as 0 — pane_pid isn't joined on for status
// anymore, so this is just a parse-safety check, not a fallback trigger.
func TestParsePanesBadPID(t *testing.T) {
	panes := parsePanes("s\x1f%1\x1f\x1ftitle\x1f0\x1fclaude\x1f100\x1f/tmp/s\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\n")
	if len(panes) != 1 || panes[0].PID != 0 {
		t.Fatalf("bad pid should yield 0, got %+v", panes)
	}
}

// tmux ≤ 3.4 renders the \x1f separator as the four characters \037 in
// -F output (Ubuntu 24.04 ships 3.4), so the same line has to parse both
// ways or every pane is dropped and the nav shows nothing.
func TestParsePanesEscapedSeparator(t *testing.T) {
	// Field order is paneFormat's; the trailing user options are unset.
	line := func(f ...string) string {
		return strings.Join(append(f, make([]string, paneFields-len(f))...), `\037`)
	}
	out := line("roost", "%0", "795186", "✻ coop", "0", "coop",
		"1753279140", "/home/user/coop", "1") + "\n" +
		line("sprocket-v2", "%8", "920957", "⠂ Simplify tmux session management",
			"1", "claude", "1753286474", "/home/user/sprocket-v2", "", "1", "", "1") + "\n"
	panes := parsePanes(out)
	if len(panes) != 2 {
		t.Fatalf("got %d panes, want 2", len(panes))
	}
	want := Pane{
		Session: "sprocket-v2", ID: "%8", PID: 920957,
		Title: "⠂ Simplify tmux session management",
		Bell:  true, Cmd: "claude",
		Path:         "/home/user/sprocket-v2",
		Created:      time.Unix(1753286474, 0),
		WorkingMark:  true,
		NotifiedMark: true,
	}
	if panes[1] != want {
		t.Fatalf("got %+v\nwant %+v", panes[1], want)
	}
	if !panes[0].Hub {
		t.Fatal("pane 0 is the hub")
	}
}

func TestParseSessions(t *testing.T) {
	out := "roost\x1f1\x1f1\n" +
		"roost-2\x1f0\x1f1\n" +
		"sprocket-v2\x1f0\x1f\n" +
		"garbage\n" +
		"\n"
	got := parseSessions(out)
	want := []SessionInfo{
		{Name: "roost", Attached: true, Hub: true},
		{Name: "roost-2", Attached: false, Hub: true},
		{Name: "sprocket-v2", Attached: false, Hub: false},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// Same escaped separator as TestParsePanesEscapedSeparator: on tmux ≤ 3.4
// the launcher sees no sessions at all, so it can neither reuse a
// detached hub nor pick a free name.
func TestParseSessionsEscapedSeparator(t *testing.T) {
	got := parseSessions(`roost\0371\0371` + "\n" + `sprocket-v2\0370\037` + "\n")
	want := []SessionInfo{
		{Name: "roost", Attached: true, Hub: true},
		{Name: "sprocket-v2", Attached: false, Hub: false},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// Integration: ResizeWindow's exact tmux argv against a real server —
// the "=session" vs "=session:" target distinction is invisible to fakes
// and set-option -w rejects the former with "no such window".
func TestExecResizeWindowAgainstRealTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	tm := &ExecTmux{Socket: fmt.Sprintf("coop-test-%d", os.Getpid())}
	if _, err := tm.run("new-session", "-d", "-s", "coop-3",
		"-x", "80", "-y", "24", "sleep 60"); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	t.Cleanup(func() { tm.run("kill-server") })

	if err := tm.ResizeWindow("coop-3", 100, 30); err != nil {
		t.Fatalf("ResizeWindow: %v", err)
	}
	size, err := tm.run("display-message", "-p", "-t", "coop-3",
		"#{window_width}x#{window_height}")
	if err != nil {
		t.Fatalf("display-message: %v", err)
	}
	if got := strings.TrimSpace(size); got != "100x30" {
		t.Errorf("window size = %q, want 100x30", got)
	}
	// resize-window flips window-size to manual; ResizeWindow must have
	// restored latest or a later primary client attach won't resize.
	opt, err := tm.run("show-options", "-w", "-t", "coop-3:", "window-size")
	if err != nil {
		t.Fatalf("show-options: %v", err)
	}
	if got := strings.TrimSpace(opt); got != "window-size latest" {
		t.Errorf("window-size option = %q, want %q", got, "window-size latest")
	}
}

func TestIsNoServer(t *testing.T) {
	cases := []struct {
		msg  string
		want bool
	}{
		{"tmux list-panes: exit status 1: no server running on /tmp/tmux-1000/cc", true},
		{"tmux list-panes: exit status 1: error connecting to /tmp/tmux-1000/cc (No such file or directory)", true},
		{"tmux list-panes: exit status 1: unknown option", false},
	}
	for _, c := range cases {
		if got := isNoServer(errors.New(c.msg)); got != c.want {
			t.Errorf("isNoServer(%q) = %v, want %v", c.msg, got, c.want)
		}
	}
	if isNoServer(nil) {
		t.Error("isNoServer(nil) should be false")
	}
}

func TestParsePanesClaudeOptions(t *testing.T) {
	base := []string{
		"alpha", "%1", "42", "✳ Claude Code", "0", "claude",
		"1753900000", "/home/user/alpha",
		"", "", "", "", "", "",
	}
	published := strings.Join(append(append([]string{}, base...),
		"waiting", "1753900100", "sess-1", "/home/user/alpha", "", "", ""), "\x1f")
	unpublished := strings.Join(append(append([]string{}, base...),
		"", "", "", "", "", "", ""), "\x1f")

	panes := parsePanes(published + "\n" + unpublished)
	if len(panes) != 2 {
		t.Fatalf("panes = %d, want 2", len(panes))
	}
	c := panes[0].Claude
	if c == nil {
		t.Fatal("published pane: Claude = nil")
	}
	if c.Status != "waiting" || c.SessionID != "sess-1" || c.CWD != "/home/user/alpha" {
		t.Errorf("Claude = %+v", c)
	}
	if got := c.StatusSince.Unix(); got != 1753900100 {
		t.Errorf("StatusSince = %d, want 1753900100", got)
	}
	if panes[1].Claude != nil {
		t.Errorf("unpublished pane: Claude = %+v, want nil", panes[1].Claude)
	}
}

func TestParsePanesClaudeOptionsEscaped(t *testing.T) {
	fields := []string{
		"alpha", "%1", "42", "t", "0", "claude", "1753900000", "/home/user/alpha",
		"", "", "", "", "", "",
		"busy", "1753900100", "sess-1", "/home/user/alpha", "", "", "",
	}
	panes := parsePanes(strings.Join(fields, `\037`)) // tmux ≤ 3.4 vis(3) form
	if len(panes) != 1 || panes[0].Claude == nil || panes[0].Claude.Status != "busy" {
		t.Fatalf("escaped form not parsed: %+v", panes)
	}
}

// The episode markers are the only arbiter state on a pane: the mode is
// a global option read with an explicit show -gv, never through this
// format.
func TestParsePanesArbiterFields(t *testing.T) {
	line := "alpha\x1f%9\x1f42\x1ftitle\x1f0\x1fclaude\x1f1700000000\x1f/home/user/alpha\x1f\x1f\x1f\x1f" +
		"\x1fasking to run tests\x1f1\x1f\x1f\x1f\x1f\x1f\x1f\x1f"
	panes := parsePanes(line)
	if len(panes) != 1 {
		t.Fatalf("got %d panes, want 1", len(panes))
	}
	p := panes[0]
	if p.ArbiterNote != "asking to run tests" || p.ArbiterSuggest != "1" {
		t.Errorf("note = %q, suggest = %q", p.ArbiterNote, p.ArbiterSuggest)
	}
}

func TestParsePanesClaudeFieldsShiftDown(t *testing.T) {
	// Removing @coop_arbiter_last shifts the claude-state fields down
	// one. A wrong index here misparses status into the wrong column
	// rather than erroring, so assert each one by name.
	f := []string{"alpha", "%1", "1234", "title", "0", "claude",
		"1700000000", "/home/user/sprocket-v2", "0", "0", "", "0",
		"note text", "2", "busy", "1700000100", "sess-id",
		"/home/user/sprocket-v2", "", "", ""}
	if len(f) != paneFields {
		t.Fatalf("fixture has %d fields, paneFields is %d", len(f), paneFields)
	}
	panes := parsePanes(strings.Join(f, `\037`) + "\n")
	if len(panes) != 1 {
		t.Fatalf("parsePanes returned %d panes, want 1", len(panes))
	}
	p := panes[0]
	if p.ArbiterNote != "note text" || p.ArbiterSuggest != "2" {
		t.Fatalf("arbiter fields = %q/%q", p.ArbiterNote, p.ArbiterSuggest)
	}
	if p.Claude == nil {
		t.Fatal("claude state is nil — the status field index is wrong")
	}
	if p.Claude.Status != "busy" || p.Claude.SessionID != "sess-id" ||
		p.Claude.CWD != "/home/user/sprocket-v2" {
		t.Fatalf("claude state = %+v", p.Claude)
	}
	if !p.Claude.StatusSince.Equal(time.Unix(1700000100, 0)) {
		t.Fatalf("status since = %v", p.Claude.StatusSince)
	}
}

func TestFakeTmuxGlobalOptions(t *testing.T) {
	f := &fakeTmux{}

	// Set and read back
	if err := f.SetGlobalOption("test_key", "test_value"); err != nil {
		t.Fatalf("SetGlobalOption: %v", err)
	}
	got, err := f.GlobalOption("test_key")
	if err != nil {
		t.Fatalf("GlobalOption: %v", err)
	}
	if got != "test_value" {
		t.Errorf("GlobalOption got %q, want %q", got, "test_value")
	}

	// Unset
	if err := f.UnsetGlobalOption("test_key"); err != nil {
		t.Fatalf("UnsetGlobalOption: %v", err)
	}
	got, err = f.GlobalOption("test_key")
	if err != nil {
		t.Fatalf("GlobalOption after unset: %v", err)
	}
	if got != "" {
		t.Errorf("GlobalOption after unset got %q, want empty string", got)
	}

	// Error handling
	f.err = errors.New("test error")
	if err := f.SetGlobalOption("key", "val"); err == nil {
		t.Error("SetGlobalOption should return error when f.err is set")
	}
	if err := f.UnsetGlobalOption("key"); err == nil {
		t.Error("UnsetGlobalOption should return error when f.err is set")
	}
	_, err = f.GlobalOption("key")
	if err == nil {
		t.Error("GlobalOption should return error when f.err is set")
	}
}

func TestParsePanesCard(t *testing.T) {
	line := "alpha\x1f%1\x1f42\x1ftitle\x1f0\x1fclaude\x1f1753900000\x1f/home/user/alpha" +
		"\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f\x1f2026-12-01-work-board\x1f\x1f"
	panes := parsePanes(line + "\n")
	if len(panes) != 1 || panes[0].Card != "2026-12-01-work-board" {
		t.Fatalf("Card = %+v, want 2026-12-01-work-board", panes)
	}
}

func TestParsePanesCardEscaped(t *testing.T) {
	fields := []string{"alpha", "%1", "42", "t", "0", "claude", "1753900000", "/home/user/alpha",
		"", "", "", "", "", "", "", "", "", "", "2026-12-01-work-board", "", ""}
	panes := parsePanes(strings.Join(fields, `\037`) + "\n") // tmux ≤ 3.4 vis(3) form
	if len(panes) != 1 || panes[0].Card != "2026-12-01-work-board" {
		t.Fatalf("escaped Card = %+v, want 2026-12-01-work-board", panes)
	}
}

func TestParsePanesCardInvalid(t *testing.T) {
	fields := []string{"alpha", "%1", "42", "t", "0", "claude", "1753900000", "/home/user/alpha",
		"", "", "", "", "", "", "", "", "", "", "../x", "", ""}
	panes := parsePanes(strings.Join(fields, "\x1f") + "\n")
	if len(panes) != 1 || panes[0].Card != "" {
		t.Fatalf("invalid card should read as empty and keep the pane, got %+v", panes)
	}
}

func TestParsePanesDropsShortLine(t *testing.T) {
	fields := []string{"alpha", "%1", "42", "t", "0", "claude", "1753900000", "/home/user/alpha",
		"", "", "", "", "", "", "", "", "", "", "", ""}
	if len(fields) != paneFields-1 {
		t.Fatalf("fixture has %d fields", len(fields))
	}
	if panes := parsePanes(strings.Join(fields, "\x1f") + "\n"); len(panes) != 0 {
		t.Fatalf("%d-field line should be dropped, got %+v", len(fields), panes)
	}
}

func TestParsePanesFinished(t *testing.T) {
	fields := []string{"alpha", "%1", "42", "t", "0", "claude", "1753900000", "/home/user/alpha",
		"", "", "", "", "", "", "", "", "", "", "2026-12-01-work-board", "1", ""}
	for _, sep := range []string{"\x1f", `\037`} {
		panes := parsePanes(strings.Join(fields, sep) + "\n")
		if len(panes) != 1 || !panes[0].Finished || panes[0].Card != "2026-12-01-work-board" {
			t.Fatalf("sep %q: got %+v, want Finished on the card pane", sep, panes)
		}
	}
	fields[19] = ""
	if panes := parsePanes(strings.Join(fields, "\x1f") + "\n"); len(panes) != 1 || panes[0].Finished {
		t.Fatalf("unset marker should read as not finished, got %+v", panes)
	}
}

func TestParsePanesStep(t *testing.T) {
	for in, want := range map[string]string{"plan": "plan", "sdd": "sdd", "brainstorm": "brainstorm", "": "", "deploy": "", "plan;x": ""} {
		f := make([]string, paneFields)
		f[0], f[1], f[2] = "alpha", "%1", "42"
		f[20] = in
		panes := parsePanes(strings.Join(f, "\x1f") + "\n")
		if len(panes) != 1 || panes[0].Step != want {
			t.Errorf("step %q: got %+v, want Step %q", in, panes, want)
		}
	}
}

func TestPaneFormatMatchesPaneFields(t *testing.T) {
	if n := strings.Count(paneFormat, "#{"); n != paneFields {
		t.Fatalf("paneFormat has %d fields, paneFields is %d", n, paneFields)
	}
}
