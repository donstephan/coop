// cmd/coop/workfleet.go
package main

import (
	"os"
	"os/user"
	"path/filepath"
	"syscall"

	"coop/internal/fleet"
	"coop/internal/hub"
)

// The seams the fleet verbs run through; tests replace them.
var (
	// fleetTmux is the tmux behind `coop work next|take|finished`. The socket
	// comes from $TMUX as coop hook's does: it picks which server, not what runs.
	fleetTmux = func() fleet.Tmux { return &hub.ExecTmux{Socket: hookSocket(os.Getenv("TMUX"))} }
	fleetHome = passwdHome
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

// lockTake serialises takes across sessions: a blocking flock on
// take.lock under home's coop state directory (~/.local/state/coop),
// which is outside every repo so an approved Codex take writes nothing a
// session could have symlinked.
func lockTake(home string) (release func(), err error) {
	dir := filepath.Join(home, ".local", "state", "coop")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "take.lock"), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}
