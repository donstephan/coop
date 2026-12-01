package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestIsViewCmd(t *testing.T) {
	if !isViewCmd([]string{"view", "x.md"}) {
		t.Error("view not recognised")
	}
	if isViewCmd([]string{"work", "view"}) || isViewCmd(nil) {
		t.Error("only a leading view selects the subcommand")
	}
}

// Rendered, not echoed: plain markdown carries no escapes at all, so any
// SGR sequence and a missing "# " marker mean glamour styled the heading.
func TestRenderMarkdownStyles(t *testing.T) {
	out, err := renderMarkdown([]byte("# Fix login\n\nbody text\n"), 60)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\x1b[") {
		t.Errorf("no styling in output: %q", out)
	}
	// glamour styles word by word, so compare what a reader sees.
	if text := ansi.Strip(out); !strings.Contains(text, "Fix login") ||
		!strings.Contains(text, "body text") || strings.Contains(text, "# Fix login") {
		t.Errorf("heading not rendered: %q", text)
	}
}

// Card text comes from repo files. Whatever escapes it carries must not
// reach the pane; the only ones left are glamour's own SGR colours, which
// is what less -R lets through.
func TestRenderMarkdownStripsControlBytes(t *testing.T) {
	out, err := renderMarkdown([]byte("fix \x1b]2;pwn\x07login \x1b[31mred\x1b[0m\n"), 60)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(out, '\x07') {
		t.Errorf("BEL survived: %q", out)
	}
	for i := strings.IndexByte(out, '\x1b'); i >= 0; i = strings.IndexByte(out, '\x1b') {
		if i+1 >= len(out) || out[i+1] != '[' {
			t.Fatalf("non-CSI escape survived at %d: %q", i, out)
		}
		out = out[i+1:]
	}
}

func TestRenderMarkdownWrapsToWidth(t *testing.T) {
	para := strings.Repeat("word ", 60)
	out, err := renderMarkdown([]byte(para+"\n"), 40)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(out, "\n") {
		if w := ansi.StringWidth(line); w > 40 {
			t.Fatalf("line %d cells wide, want ≤ 40: %q", w, line)
		}
	}
}

func TestRunViewCLIRendersFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "task.md")
	if err := os.WriteFile(path, []byte("# Fix login\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := runViewCLI([]string{"view", "--", path}, 60, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(ansi.Strip(out.String()), "Fix login") {
		t.Errorf("stdout = %q", out.String())
	}
}

func TestRunViewCLIMissingFile(t *testing.T) {
	var out, errOut bytes.Buffer
	missing := filepath.Join(t.TempDir(), "gone.md")
	if code := runViewCLI([]string{"view", missing}, 60, &out, &errOut); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if out.Len() != 0 || !strings.Contains(errOut.String(), "gone.md") {
		t.Errorf("stdout %q, stderr %q", out.String(), errOut.String())
	}
}

func TestRunViewCLIUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runViewCLI([]string{"view"}, 60, &out, &errOut); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}
