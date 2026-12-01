package hub

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAttachCmdShape(t *testing.T) {
	cmd := AttachCmd("cc", "sprocket-v2")
	for _, want := range []string{
		"TMUX=",                    // clear TMUX or tmux refuses to nest
		"tmux -L 'cc'",             // same socket
		"attach -t '=sprocket-v2'", // exact-match target, no prefix surprises
		"-f ignore-size",           // never fight the Ghostty client for size
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("AttachCmd missing %q: %s", want, cmd)
		}
	}
}

func TestAttachCmdQuotesSingleQuotes(t *testing.T) {
	cmd := AttachCmd("cc", "don's-run")
	if !strings.Contains(cmd, `'=don'\''s-run'`) {
		t.Errorf("session name not shell-quoted: %s", cmd)
	}
}

func TestPlaceholderCmdNeverExits(t *testing.T) {
	cmd := PlaceholderCmd()
	if !strings.Contains(cmd, "no session selected") {
		t.Errorf("placeholder missing message: %s", cmd)
	}
	if !strings.Contains(cmd, "sleep infinity") {
		// It must stay alive: remain-on-exit is set after split, so an
		// instantly-exiting command could die before the option lands.
		t.Errorf("placeholder must block forever: %s", cmd)
	}
}

func TestParseClientFlags(t *testing.T) {
	cases := []struct {
		out  string
		want bool
	}{
		{"", false},   // no clients at all
		{"\n", false}, // blank line from trailing newline
		{"attached,focused,ignore-size,UTF-8\n", false},        // preview client only
		{"attached,focused,UTF-8\n", true},                     // real client
		{"attached,ignore-size,UTF-8\nattached,UTF-8\n", true}, // one of each
	}
	for _, c := range cases {
		if got := parseClientFlags(c.out); got != c.want {
			t.Errorf("parseClientFlags(%q) = %v, want %v", c.out, got, c.want)
		}
	}
}

func TestParseMarkedPane(t *testing.T) {
	out := "%1\x1f\n%5\x1f1\n%9\x1f\n"
	if got := parseMarkedPane(out); got != "%5" {
		t.Errorf("want %%5, got %q", got)
	}
	if got := parseMarkedPane("%1\x1f\n"); got != "" {
		t.Errorf("no marked pane should give empty, got %q", got)
	}
}

// tmux ≤ 3.4 octal-escapes the separator (see splitFields). Missing the
// marked pane there is what made the TUI split a fresh live pane every
// poll tick instead of adopting the one it already had.
func TestParseMarkedPaneEscapedSeparator(t *testing.T) {
	out := `%1\037` + "\n" + `%5\0371` + "\n" + `%9\037` + "\n"
	if got := parseMarkedPane(out); got != "%5" {
		t.Errorf("want %%5, got %q", got)
	}
}

func TestViewFileCmdQuotesPath(t *testing.T) {
	path := "/home/user/it's/plan.md"
	cmd := ViewFileCmd("", path)
	if !strings.Contains(cmd, shq(path)) {
		t.Fatalf("path not in quoted form: %s", cmd)
	}
	if strings.Contains(strings.ReplaceAll(cmd, shq(path), ""), "it's") {
		t.Errorf("path appears unquoted: %s", cmd)
	}
}

func TestViewFileCmdLoopSleeps(t *testing.T) {
	cmd := ViewFileCmd("/home/user/bin/coop", "/home/user/sprocket-v2/plan.md")
	start := strings.Index(cmd, "while")
	end := strings.Index(cmd, "done")
	if start < 0 || end < start {
		t.Fatalf("no while loop: %s", cmd)
	}
	body := cmd[start:end]
	for _, want := range []string{"sleep 1", "LESSSECURE=1"} {
		if !strings.Contains(body, want) {
			t.Errorf("loop body missing %q: %s", want, body)
		}
	}
}

// less repaints by scrolling up from the bottom unless told otherwise, so
// a file shorter than the pane — most cards — lands at the bottom of a
// freshly respawned, empty preview. -c paints from the top line down.
func TestViewFileCmdPaintsFromTop(t *testing.T) {
	cmd := ViewFileCmd("", "/home/user/sprocket-v2/task.md")
	if !strings.Contains(cmd, "less -c -- ") {
		t.Errorf("less must run with -c: %s", cmd)
	}
}

// With coop's own path the loop renders through coop view into less -R
// (colours only); stderr joins the pipe so a render error is read in the
// pager rather than wiped by it, and a vanished binary drops to plain less.
func TestViewFileCmdRendersWithCoop(t *testing.T) {
	coop, path := "/home/user/bin/it's/coop", "/home/user/sprocket-v2/task.md"
	cmd := ViewFileCmd(coop, path)
	for _, want := range []string{
		"[ -x " + shq(coop) + " ]",
		shq(coop) + " view -- " + shq(path) + " 2>&1 | LESS= LESSSECURE=1 less -R -c",
		"LESS= LESSSECURE=1 less -c -- " + shq(path),
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("missing %q in: %s", want, cmd)
		}
	}
}

// No coop path: plain less, as before the renderer existed.
func TestViewFileCmdWithoutCoopIsPlainLess(t *testing.T) {
	cmd := ViewFileCmd("", "/home/user/sprocket-v2/task.md")
	if strings.Contains(cmd, " view ") || strings.Contains(cmd, "-R") {
		t.Errorf("no renderer expected: %s", cmd)
	}
}

// Run for real: a stand-in coop and the host's less. With stdout not a
// terminal less copies its input through, which is enough to see the
// renderer's output arrive.
func TestViewFileCmdRunsRenderer(t *testing.T) {
	if _, err := exec.LookPath("less"); err != nil {
		t.Skip("no less on this host")
	}
	dir := t.TempDir()
	coop := filepath.Join(dir, "coop")
	script := "#!/bin/sh\necho \"rendered $3\"\n"
	if err := os.WriteFile(coop, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", ViewFileCmd(coop, "/home/user/sprocket-v2/task.md"))
	cmd.WaitDelay = time.Second
	out, _ := cmd.Output()
	if !strings.Contains(string(out), "rendered /home/user/sprocket-v2/task.md") {
		t.Errorf("renderer output not shown: %q", out)
	}
}

func TestViewFileCmdWithoutLess(t *testing.T) {
	bin := t.TempDir()
	for _, tool := range []string{"cat", "sleep"} {
		p, err := exec.LookPath(tool)
		if err != nil {
			t.Skipf("no %s on this host", tool)
		}
		if err := os.Symlink(p, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(t.TempDir(), "plan.md")
	if err := os.WriteFile(file, []byte("hello from the card\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", ViewFileCmd("/home/user/bin/coop", file))
	cmd.Env = []string{"PATH=" + bin}
	out, _ := cmd.Output()
	if !strings.Contains(string(out), "hello from the card") {
		t.Errorf("file text not shown: %q", out)
	}
}
