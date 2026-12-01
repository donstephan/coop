package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	"github.com/charmbracelet/glamour"
	"github.com/muesli/termenv"
	"golang.org/x/term"
)

// isViewCmd reports whether argv selects the view subcommand — the
// markdown renderer the work board's preview pane pipes into less.
func isViewCmd(args []string) bool {
	return len(args) > 0 && args[0] == "view"
}

// runViewCLI renders one markdown file to stdout at width cells. It runs
// inside the hub's live pane, behind hub.ViewFileCmd, with stdout piped
// into less -R; stderr is still the pane, so a failure shows there.
func runViewCLI(args []string, width int, stdout, stderr io.Writer) int {
	rest := args[1:]
	if len(rest) > 0 && rest[0] == "--" {
		rest = rest[1:]
	}
	if len(rest) != 1 {
		fmt.Fprintln(stderr, "usage: coop view [--] <file.md>")
		return 2
	}
	raw, err := os.ReadFile(rest[0])
	if err != nil {
		fmt.Fprintf(stderr, "coop view: %v\n", err)
		return 1
	}
	out, err := renderMarkdown(raw, width)
	if err != nil {
		fmt.Fprintf(stderr, "coop view: %v\n", err)
		return 1
	}
	io.WriteString(stdout, out)
	return 0
}

// paneWidth is the width to render at: the controlling terminal's, read
// from /dev/tty because stdout and stderr are both the pipe into less.
// 80 when there is no terminal to ask.
func paneWidth() int {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return 80
	}
	defer tty.Close()
	w, _, err := term.GetSize(int(tty.Fd()))
	if err != nil || w <= 0 {
		return 80
	}
	return w
}

// renderMarkdown styles md for a terminal width cells wide.
//
// Card files come from the repo, so every control rune but newline and
// tab is stripped before rendering: the only escapes in the output are
// then glamour's own SGR colours, which is all less -R passes through.
// The style and colour profile are fixed rather than detected — stdout
// is a pipe into less, so detection would find no terminal and render
// plain, and asking the terminal its background from inside a nested
// tmux client is a round trip that can hang or garble.
func renderMarkdown(md []byte, width int) (string, error) {
	clean := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, string(md))
	r, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle("dark"),
		glamour.WithColorProfile(termenv.ANSI256),
		glamour.WithWordWrap(width),
	)
	if err != nil {
		return "", err
	}
	return r.Render(clean)
}
