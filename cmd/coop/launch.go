// cmd/coop/launch.go
package main

import (
	"strings"

	"coop/internal/agent"
	"coop/internal/hub"
	"coop/internal/skills"
)

// launcher assembles the command one session is launched with.
//
// It is assembled per session rather than once at hub launch because the
// --settings file is per repo: it carries that repo's Bash(<tool> *)
// grants, derived from the shims that exist for it. Before grants there
// was nothing repo-dependent to append, and the whole command could be
// built once.
type launcher struct {
	// hooks is the -hooks switch, already ANDed with "we know our own
	// path" — without that there are no hooks to register and no shims to
	// name, so there is no settings file to write at all. Off means no
	// --settings flag whatsoever, which is what keeps e2e-smoke.sh's fake
	// claude (which takes no flags) launchable.
	hooks bool
	exe   string
	// globalSettings is the hook-only file, used for a session whose repo
	// has no toolbox to derive grants from. "" if it could not be written.
	globalSettings string
	// pluginDir is the coop plugin carrying /coop:init. "" if off.
	pluginDir string
	// toolboxCmd prepends the repo's shim directory to PATH and kicks off
	// the background image build. nil when the toolbox is off or no
	// engine is installed, which is also what says grants must not be
	// derived: shims outlive a config change, so a stale shim directory
	// with nothing putting it on PATH would yield a grant with no shim
	// behind it.
	toolboxCmd func(dir, cmd string) string
	// settingsFor writes the per-repo settings file and returns its path,
	// "" to fall back to globalSettings. Indirected for tests.
	settingsFor func(repo, exe string) string
	// codexGrants is the agent.GrantsEnv value for a Codex session on
	// repo, "" for none to carry. nil is fine: it launches without.
	codexGrants func(repo string) string
}

// command wraps base for a session on repo dir.
//
// Flags append after base, so a positional prompt or resume flags on it
// stay ahead of them. The toolbox prefixes (env PATH=…) rather than
// appends, so it cannot disturb the flags.
func (l launcher) command(dir, base string) string {
	cmd := base
	if l.hooks {
		settings := l.globalSettings
		if l.toolboxCmd != nil && l.settingsFor != nil {
			if p := l.settingsFor(dir, l.exe); p != "" {
				settings = p
			}
		}
		if settings != "" {
			cmd = hub.WithHookSettings(cmd, settings)
		}
	}
	if l.pluginDir != "" {
		cmd = skills.WithPlugin(cmd, l.pluginDir)
	}
	if l.toolboxCmd != nil {
		cmd = l.toolboxCmd(dir, cmd)
	}
	return cmd
}

// maxGrantsEnv caps the quoted COOP_CODEX_GRANTS value in a launch command.
const maxGrantsEnv = 8 << 10

// codex wraps base, a Codex command, for a session on repo dir.
//
// Like command, flags append after base. No flag is per repo or per
// session: the hook flags name only the binary, so every launch of one
// coop carries the same ones and Codex's hook trust is asked once. What is
// per repo, the pre-approved commands, rides in the environment instead,
// and only where a toolbox gives them shims. The toolbox prefixes last so
// its PATH reaches the whole command, env included.
func (l launcher) codex(dir, base string) string {
	cmd := base + " --no-daemon -c allow_login_shell=false"
	env := "env " + agent.Env + "=" + string(agent.Codex) + " "
	if l.hooks && l.exe != "" {
		cmd += hub.CodexHookFlags(l.exe)
		if l.toolboxCmd != nil && l.codexGrants != nil {
			// tmux rejects a command of around 16 KB, so a huge list is
			// left out and those commands ask instead.
			if g := l.codexGrants(dir); g != "" && len(shellQuote(g)) <= maxGrantsEnv {
				env += agent.GrantsEnv + "=" + shellQuote(g) + " "
			}
		}
	}
	cmd = env + cmd
	if l.toolboxCmd != nil {
		cmd = l.toolboxCmd(dir, cmd)
	}
	return cmd
}

// shellQuote wraps s in single quotes for the shell tmux runs the command
// under.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
