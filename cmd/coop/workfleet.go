// cmd/coop/workfleet.go
package main

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"syscall"
	"time"

	"coop/internal/fleet"
	"coop/internal/hub"
	"coop/internal/skills"
	"coop/internal/work"
)

// cliLauncher is the launcher for `coop work launch`, which runs inside a
// session's pane. Its paths come from home, the password database's, and
// nothing here reads the environment — the per-repo settings file and
// the toolbox's shim directory included: the pane's environment is the
// session's to set (an env block in a repo's .claude/settings.json is
// enough), and a launch that honoured XDG_STATE_HOME would let a repo
// point the next session's plugin and settings at files of its own.
func cliLauncher(home, exe string, toolboxCmd func(dir, cmd string) string) launcher {
	state := filepath.Join(home, ".local", "state", "coop")
	pluginDir := filepath.Join(state, "plugin")
	if err := skills.WritePlugin(pluginDir); err != nil {
		pluginDir = ""
	}
	global := filepath.Join(state, "hooks-settings.json")
	if exe == "" {
		global = ""
	} else if err := hub.WriteSessionSettings(global, exe, pluginDir, work.Grants(), work.BareGrants()...); err != nil {
		global = ""
	}
	return launcher{
		hooks:          exe != "",
		exe:            exe,
		globalSettings: global,
		pluginDir:      pluginDir,
		toolboxCmd:     toolboxCmd,
		settingsFor: func(repo, exe string) string {
			return sessionSettingsPath(home, repo, exe, pluginDir)
		},
	}
}

// cliConfigPath is config.json under home, the password database's.
func cliConfigPath(home string) string {
	return filepath.Join(home, ".config", "coop", "config.json")
}

// The seams `coop work launch|sessions|watch` run through; tests replace them.
var (
	fleetTmux          = func() fleet.Tmux { return &hub.ExecTmux{Socket: hookSocket(os.Getenv("TMUX"))} }
	fleetLaunchOptions = realFleetLaunchOptions
	fleetHome          = passwdHome
	fleetSleep         = time.Sleep
)

// passwdHome is the password database's home, falling back to $HOME only
// when there is no entry: the resolution toolbox and hub use for the
// paths a monitored session must not be able to move.
func passwdHome() string {
	if u, err := user.Current(); err == nil && u.HomeDir != "" {
		return u.HomeDir
	}
	home, _ := os.UserHomeDir()
	return home
}

// realFleetLaunchOptions resolves home through fleetHome and the
// claude command to plain "claude": nothing the calling session's
// environment says may choose what a launch runs. It writes the plugin and
// settings files, so only fleet.Launch calls it, and only once a launch has
// passed every refusal. Of the other fleet verbs, round and watch create
// .coop/commander/ (with its .gitignore, and a commander/ line in
// .coop/.dockerignore) and watch its lock in it; sessions and a refused
// launch write nothing.
func realFleetLaunchOptions() fleet.LaunchOptions {
	home := fleetHome()
	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	tb, err := newToolboxCmd(home, cliConfigPath(home), true)
	if err != nil {
		tb = nil
	}
	return fleet.LaunchOptions{ClaudeCmd: "claude", Wrap: cliLauncher(home, exe, tb).command}
}

// errWatchRunning says another `coop work watch` holds the repo's lock.
var errWatchRunning = errors.New("watch already running")

// lockWatch takes the repo's watch lock without waiting, so one watch runs
// per repo however many wakes arm one: the lock is held until release (or
// the process exits) and a second taker gets errWatchRunning.
func lockWatch(repo string) (release func(), err error) {
	dir, err := work.RoundDir(repo)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, ".watch.lock"), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errWatchRunning
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}
