// coop: a tmux-native TUI for Claude Code sessions.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"coop/internal/agent"
	"coop/internal/config"
	"coop/internal/hub"
	"coop/internal/skills"
	"coop/internal/toolbox"
	"coop/internal/tui"
	"coop/internal/work"
)

// hubBase seeds hub session names: "roost", then "roost-2", "roost-3",
// … so several hub instances (one per monitor, say) can share one socket.
const hubBase = "roost"

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// splitCmds splits a comma-separated list of pane_current_command values,
// trimming whitespace and dropping empty entries.
func splitCmds(s string) []string {
	var out []string
	for _, c := range strings.Split(s, ",") {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// loadTmuxOverrides reads config.json's "tmux" list, split into argv
// words. A missing config is fine (no overrides); a malformed config or
// command is an error — silently dropping an override the user wrote
// would be worse than refusing to start.
func loadTmuxOverrides(cfgPath string) ([][]string, error) {
	c, err := config.Load(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var overrides [][]string
	for i, line := range c.Tmux {
		words, err := config.SplitCommand(line)
		if err != nil {
			return nil, fmt.Errorf("%s: tmux[%d]: %w", cfgPath, i, err)
		}
		overrides = append(overrides, words)
	}
	return overrides, nil
}

// tmuxDefaults is the server setup once kept in a tmux.conf, as chained
// commands: hub plumbing (monitor-bell latches needs-input, status off
// keeps the live pane clean) plus terminal QoL (true color, snappy ESC,
// mouse, titles, clipboard).
// Every command must be idempotent — the chain re-runs whenever a hub
// launches against an already-running server (so plain "set", never
// "set -a": appending flags would accumulate per launch).
func tmuxDefaults() [][]string {
	return [][]string{
		{"set", "-g", "default-terminal", "tmux-256color"},
		{"set", "-g", "terminal-overrides", ",xterm-ghostty:RGB,*:RGB"},
		{"set", "-s", "escape-time", "10"},
		{"set", "-g", "mouse", "on"},
		{"set", "-g", "history-limit", "50000"},
		{"set", "-g", "allow-passthrough", "on"},
		{"set", "-g", "set-titles", "on"},
		{"set", "-g", "set-titles-string", "#S — #T"},
		{"set", "-g", "set-clipboard", "on"},
		{"set", "-g", "focus-events", "on"},
		{"set", "-wg", "monitor-bell", "on"},
		{"set", "-g", "status", "off"},
		{"bind", "-n", "S-Left", "select-pane", "-L"},
		{"bind", "-n", "S-Right", "select-pane", "-R"},
	}
}

// createArgv builds the tmux argv creating a detached session named
// name hosting a fresh coop, marked @coop in the same invocation so
// no other hub's poll ever sees it unmarked. tmuxDefaults and then
// overrides (config.json "tmux", split into words — last wins) are
// chained before new-session so the hub pane itself is born under them;
// -f /dev/null keeps the user's personal tmux.conf off this socket.
func createArgv(self, socket, cmds, cfgPath, claudeCmd, codexCmd, doneTTL string, hooks, plugin bool, overrides [][]string, name string) []string {
	argv := []string{"tmux", "-L", socket, "-f", os.DevNull, "start-server"}
	for _, c := range tmuxDefaults() {
		argv = append(append(argv, ";"), c...)
	}
	for _, c := range overrides {
		argv = append(append(argv, ";"), c...)
	}
	return append(argv, ";", "new-session", "-d", "-s", name,
		self, "-socket", socket, "-allowed-cmds", cmds,
		"-config", cfgPath, "-claude-cmd", claudeCmd,
		"-codex-cmd", codexCmd, "-done-ttl", doneTTL,
		"-hooks="+strconv.FormatBool(hooks),
		"-plugin="+strconv.FormatBool(plugin),
		";", "set-option", "-t", name+":", hub.HubMarker, "1")
}

// attachArgv builds the tmux argv attaching this terminal to an
// existing hub session ("=" — exact name match).
func attachArgv(socket, name string) []string {
	return []string{"tmux", "-L", socket, "attach-session", "-t", "=" + name}
}

// pickDetachedHub returns a hub session with no client attached — an
// orphan whose terminal closed — or "" if every hub is in use.
func pickDetachedHub(sessions []hub.SessionInfo) string {
	for _, s := range sessions {
		if s.Hub && !s.Attached {
			return s.Name
		}
	}
	return ""
}

// nextHubName picks the first free hub-N name. Every session name
// counts as taken, hub or not — a repo directory named "roost-2" claims
// that session name the same way another hub instance does.
func nextHubName(sessions []hub.SessionInfo) string {
	var names []string
	for _, s := range sessions {
		names = append(names, s.Name)
	}
	return hub.NextSessionName(names, hubBase)
}

// launchIntoTmux puts this terminal into a hub session and never
// returns on success: reattach a detached hub if one exists, else
// create a fresh one (retrying past name races) and attach to it.
func launchIntoTmux(tm *hub.ExecTmux, socket, cmds, cfgPath, claudeCmd, codexCmd, doneTTL string, hooks, plugin bool, overrides [][]string) error {
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		return fmt.Errorf("tmux not found in PATH: %w", err)
	}
	sessions, err := tm.Sessions()
	if err != nil {
		return err
	}
	name := pickDetachedHub(sessions)
	if name == "" {
		self, err := os.Executable()
		if err != nil {
			return err
		}
		// Two launches can race for the same name; the loser's
		// new-session fails with "duplicate session" — re-list and retry.
		for tries := 0; ; tries++ {
			name = nextHubName(sessions)
			argv := createArgv(self, socket, cmds, cfgPath, claudeCmd, codexCmd,
				doneTTL, hooks, plugin, overrides, name)
			out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
			if err == nil {
				break
			}
			if tries >= 5 || !strings.Contains(string(out), "duplicate session") {
				return fmt.Errorf("tmux new-session: %w: %s", err,
					strings.TrimSpace(string(out)))
			}
			if sessions, err = tm.Sessions(); err != nil {
				return err
			}
		}
	}
	return syscall.Exec(tmuxBin, attachArgv(socket, name), os.Environ())
}

func main() {
	// The hook subcommand is Claude Code calling home on every event;
	// it must stay silent and fast, so it bypasses everything.
	if isHookCmd(os.Args[1:]) {
		os.Exit(runHookCLI(os.Args[1:], os.Stdin, os.Stdout, os.Getenv))
	}

	// The shim's target, called once per shimmed command. Dispatched
	// before flags for the same reason coop hook is: it must be cheap.
	if isToolsCmd(os.Args[1:]) {
		os.Exit(runToolsCLI(os.Args[1:], os.Stdout, os.Stderr))
	}

	// The board preview's renderer, run inside the live pane once per
	// card shown, so it is dispatched before flags like the rest.
	if isViewCmd(os.Args[1:]) {
		os.Exit(runViewCLI(os.Args[1:], paneWidth(), os.Stdout, os.Stderr))
	}

	// Capture is called from inside sessions and must not pay for a TUI.
	if isWorkCmd(os.Args[1:]) {
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "coop work: %v\n", err)
			os.Exit(1)
		}
		os.Exit(runWorkCLI(os.Args[1:], cwd, time.Now, os.Stdout, os.Stderr))
	}

	socket := flag.String("socket", envOr("COOP_SOCKET", "coop"),
		"tmux socket name (tmux -L)")
	cmds := flag.String("allowed-cmds", envOr("COOP_ALLOWED_CMDS", hub.DefaultAllowedCmds),
		"comma-separated pane_current_command values digit answers may target")
	configPath := flag.String("config", envOr("COOP_CONFIG", config.DefaultPath()),
		"config.json listing repos for the new-session picker")
	claudeCmd := flag.String("claude-cmd", envOr("COOP_CLAUDE_CMD", "claude"),
		"command run in sessions created from the picker")
	codexCmd := flag.String("codex-cmd", envOr("COOP_CODEX_CMD", "codex"),
		"command run in Codex sessions created from the picker (off disables Codex)")
	doneTTL := flag.String("done-ttl", envOr("COOP_DONE_TTL", "5m"),
		"how long a finished session shows done before decaying to idle (0 disables)")
	hooksEnv := envOr("COOP_HOOKS", "1")
	hooks := flag.Bool("hooks", hooksEnv != "0" && hooksEnv != "false",
		"inject status-publishing hooks into sessions created from the picker (COOP_HOOKS=0 or false disables)")
	// Separate from -hooks on purpose: both flags happen to require a
	// real claude that accepts flags, but they inject different things
	// for different reasons, and one switch named after the other would
	// mean the e2e's fake claude turns off the status tier to
	// say something about a skill.
	pluginEnv := envOr("COOP_PLUGIN", "1")
	plugin := flag.Bool("plugin", pluginEnv != "0" && pluginEnv != "false",
		"inject the coop plugin (the /coop:init skill) into sessions created from the picker (COOP_PLUGIN=0 or false disables)")
	flag.Parse()

	ttl, err := time.ParseDuration(*doneTTL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "coop: -done-ttl:", err)
		os.Exit(1)
	}

	tm := &hub.ExecTmux{Socket: *socket}
	if os.Getenv("TMUX") == "" {
		overrides, err := loadTmuxOverrides(*configPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "coop:", err)
			os.Exit(1)
		}
		// launchIntoTmux ends in exec on success — reaching here is failure.
		err = launchIntoTmux(tm, *socket, *cmds, *configPath, *claudeCmd, *codexCmd,
			*doneTTL, *hooks, *plugin, overrides)
		fmt.Fprintln(os.Stderr, "coop:", err)
		os.Exit(1)
	}

	// Which hub session is ours — "roost", "roost-2", … depending on launch.
	hubSession, err := tm.SessionForPane(os.Getenv("TMUX_PANE"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "coop: own session:", err)
		os.Exit(1)
	}
	// Idempotent re-mark: creation chains it, but a hand-started coop
	// inside a plain tmux session on this socket must mark itself too.
	if err := tm.SetSessionOption(hubSession, hub.HubMarker, "1"); err != nil {
		fmt.Fprintln(os.Stderr, "coop: mark:", err)
	}
	// Cosmetic only — a failed style setup must not stop the hub.
	if err := hub.ApplyHubStyle(tm, hubSession, os.Getenv("TMUX_PANE")); err != nil {
		fmt.Fprintln(os.Stderr, "coop: style:", err)
	}
	// The pieces of a session's command are resolved here; the command
	// itself is assembled per session, in sessionCmd below. It has to be:
	// the --settings file is per-repo because it carries that repo's
	// Bash(<tool> *) grants.
	//
	// exe names the running binary for both the hooks it registers and the
	// shims it writes. Without it there is no hook settings file to write.
	exe, exeErr := os.Executable()
	if exeErr != nil {
		fmt.Fprintln(os.Stderr, "coop: own path:", exeErr)
	}
	// The coop plugin, carrying the /coop:init skill. Best-effort for the
	// same reason: a failed write costs new sessions one skill, and claude
	// starts normally on a --plugin-dir that isn't there, so a half-done
	// state can't wedge a launch. Resolved before the settings files,
	// which carry the rule letting a session read this directory.
	pluginDir := ""
	if *plugin {
		if d := skills.DefaultPluginDir(); d != "" {
			if werr := skills.WritePlugin(d); werr == nil {
				pluginDir = d
			} else {
				fmt.Fprintln(os.Stderr, "coop: plugin:", werr)
			}
		}
	}
	// The fallback settings file: coop hook on every event plus the coop
	// work capture grants, and nothing repo-specific, for a session whose
	// repo has no toolbox to derive tool grants from. The work grants need
	// no shim behind them, so every session coop launches gets them
	// whichever file it is handed. Written once here, as before.
	// Best-effort — a failed write just means new sessions run on the
	// title fallback, same as before the upgrade.
	globalSettings := ""
	if *hooks && exeErr == nil {
		if p := hub.DefaultHookSettingsPath(); p != "" {
			if werr := hub.WriteSessionSettings(p, exe, pluginDir, work.Grants(), work.BareGrants()...); werr == nil {
				globalSettings = p
			} else {
				fmt.Fprintln(os.Stderr, "coop: hook settings:", werr)
			}
		}
	}
	// A missing config is not an error the picker should refuse to open
	// on — its add row is how the first repo gets written. A malformed
	// one is, since adding to it would mean rewriting it.
	loadRepos := func() ([]string, error) {
		c, err := config.Load(*configPath)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return c.Repos, nil
	}
	addRepo := func(repo string) (string, error) {
		return config.AddRepo(*configPath, repo)
	}
	// The toolbox: the shim directory goes on the new session's PATH
	// immediately, while the image build and shim generation run in the
	// background. A PATH entry naming a briefly empty directory is
	// harmless — a command in that window finds the host's tool, as it
	// would today.
	var toolboxCmd func(dir, cmd string) string
	if tc, err := newToolboxCmd(passwdHome(), *configPath); err != nil {
		fmt.Fprintln(os.Stderr, "coop: toolbox:", err)
	} else if tc != nil {
		toolboxCmd = tc
	}
	launch := launcher{
		hooks:          *hooks && exeErr == nil,
		exe:            exe,
		globalSettings: globalSettings,
		pluginDir:      pluginDir,
		toolboxCmd:     toolboxCmd,
		codexGrants: func(repo string) string {
			return toolbox.CodexGrantsEnv(passwdHome(), repo)
		},
		settingsFor: func(repo, exe string) string {
			return sessionSettingsPath(passwdHome(), repo, exe, pluginDir)
		},
	}
	agents := agent.Detect(*claudeCmd, *codexCmd, exec.LookPath)
	if agents.Codex != "" && *plugin {
		skipped, werr := skills.WriteCodexSkills(passwdHome())
		for _, p := range skipped {
			fmt.Fprintf(os.Stderr, "coop: codex skills: %s is not coop's, left alone\n", p)
		}
		if werr != nil {
			fmt.Fprintln(os.Stderr, "coop: codex skills:", werr)
		}
	}
	m := tui.New(tm, splitCmds(*cmds), hubSession, *socket,
		os.Getenv("TMUX_PANE"), *claudeCmd, launch.command, loadRepos, addRepo, ttl).
		WithAgents(agents, launch.codex).
		WithWork(&tui.WorkStore{
			Boards: work.Boards,
			Add: func(repo, text string) error {
				_, err := work.Add(repo, text, work.AddOptions{}, time.Now())
				return err
			},
			Done: func(repo, slug, reason string) error {
				return work.Done(repo, []string{slug}, reason, time.Now())
			},
			Remove: func(repo, slug string, force bool) error {
				_, err := work.Remove(repo, slug, force)
				return err
			},
			Park: func(repo, slug string) error {
				return work.Park(repo, slug, "parked in coop", time.Now())
			},
			Unpark:   work.Unpark,
			Priority: work.SetPriority,
			Title:    work.SetTitle,
			Coop:     exe, // "" when unresolved: the preview pages raw text
		})
	final, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithReportFocus(),
		tea.WithMouseCellMotion()).Run()
	if fm, ok := final.(tui.Model); ok {
		id := fm.LivePane()
		if id == "" {
			// A split may have been in flight when the TUI exited, so
			// livePane never made it into the final model. Fall back to
			// looking up the marked pane directly; best-effort either way.
			id, _ = tm.FindMarkedPane(hubSession, hub.LiveMarker)
		}
		if id != "" {
			tm.KillPane(id) // best-effort; pane may already be gone
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "coop:", err)
		os.Exit(1)
	}
}
