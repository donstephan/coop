// Package agent names the coding agents coop can run in a session and
// which of them this machine has. It imports only the standard library
// so hub, tui and the CLI can all share it.
package agent

import (
	"regexp"
	"strings"
)

// Kind is one supported agent. The zero value is not a Kind; a Pane with
// no Kind set runs Claude.
type Kind string

const (
	Claude Kind = "claude"
	Codex  Kind = "codex"
)

// Env is set to "codex" in a Codex session's environment, so a `coop work`
// verb that must ask first can tell it may be inside Codex's sandbox.
// `coop hook` does not read it: its own codex argument says who called.
const Env = "COOP_AGENT"

// GrantsEnv carries a Codex session's pre-approved toolbox commands, fixed
// in its launch command; see toolbox.CodexGrantsEnv.
const GrantsEnv = "COOP_CODEX_GRANTS"

// Parse reads a provider name, case-insensitively.
func Parse(s string) (Kind, bool) {
	switch Kind(strings.ToLower(s)) {
	case Claude:
		return Claude, true
	case Codex:
		return Codex, true
	}
	return "", false
}

// Set is the command that starts each installed agent, "" when absent.
type Set struct{ Claude, Codex string }

// Detect blanks the command of an agent that is not installed, so it never
// reaches a picker: one whose first word look cannot find. A Claude command
// is looked up only when that word is plain "claude". The shell tmux hands
// it to runs forms a lookup would miss (FOO=x claude, ~/bin/claude), so
// anything else is taken at its word.
func Detect(claudeCmd, codexCmd string, look func(string) (string, error)) Set {
	has := func(cmd string, trust bool) string {
		f := strings.Fields(cmd)
		if len(f) == 0 {
			return ""
		}
		if trust && f[0] != string(Claude) {
			return cmd
		}
		if _, err := look(f[0]); err != nil {
			return ""
		}
		return cmd
	}
	return Set{Claude: has(claudeCmd, true), Codex: has(codexCmd, false)}
}

// Kinds lists the installed agents, Claude first.
func (s Set) Kinds() []Kind {
	var ks []Kind
	if s.Claude != "" {
		ks = append(ks, Claude)
	}
	if s.Codex != "" {
		ks = append(ks, Codex)
	}
	return ks
}

// Command is the command that starts k.
func (s Set) Command(k Kind) string {
	if k == Codex {
		return s.Codex
	}
	return s.Claude
}

// Default is Codex only when it is the only agent installed, so a
// machine with Claude keeps launching Claude.
func (s Set) Default() Kind {
	if s.Claude == "" && s.Codex != "" {
		return Codex
	}
	return Claude
}

var skillRef = regexp.MustCompile(`/coop:([a-z][a-z-]*)`)

// CodexSkillNames rewrites /coop:<name> to Codex's $coop-<name>. A glob
// like /coop:* has no name after the colon and is left alone.
func CodexSkillNames(s string) string {
	return skillRef.ReplaceAllString(s, "$$coop-$1")
}
