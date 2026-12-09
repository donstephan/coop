package hub

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// NextSessionName derives a tmux session name for a new session in dir:
// the directory basename, made unique against existing.
func NextSessionName(existing []string, dir string) string {
	return UniqueSessionName(existing, filepath.Base(dir))
}

// UniqueSessionName maps '.' and ':' (which tmux forbids) to '-' in base,
// then returns the first of name, name-2, name-3, … not in existing.
func UniqueSessionName(existing []string, base string) string {
	base = strings.Map(func(r rune) rune {
		if r == '.' || r == ':' {
			return '-'
		}
		return r
	}, base)
	name := base
	for n := 2; slices.Contains(existing, name); n++ {
		name = base + "-" + strconv.Itoa(n)
	}
	return name
}

// PromptCommand is claudeCmd with prompt as its positional argument. It
// goes on the base command, ahead of the flags the launcher appends.
func PromptCommand(claudeCmd, prompt string) string {
	return claudeCmd + " " + shellQuote(prompt)
}

// ForkCommand is claudeCmd resuming sessionID as a new conversation:
// --fork-session gives the copy its own id, so the two diverge without
// writing into each other's transcript. The id is read back from a pane
// option any process on the socket can set, so it is quoted.
func ForkCommand(claudeCmd, sessionID string) string {
	return claudeCmd + " --resume " + shellQuote(sessionID) + " --fork-session"
}

// CodexForkCommand is codexCmd forking sessionID into a new conversation.
// The id is read back from a pane option any process on the socket can
// set, so it is quoted.
func CodexForkCommand(codexCmd, sessionID string) string {
	return codexCmd + " fork " + shellQuote(sessionID)
}

// shellQuote single-quotes s for the shell tmux new-session hands the
// command to, embedded quotes handled by closing the quote, emitting
// an escaped quote, and reopening.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
