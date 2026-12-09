package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// detachedEnvKeep is the *only* environment a detached child inherits. An
// allowlist rather than a denylist because `coop work launch` runs in a
// session's pane, so the environment on offer is that session's own, and
// a list of variables worth refusing only ever grows. What is left
// carries no authority: text decoding and timestamps.
var detachedEnvKeep = []string{"LANG", "LC_ALL", "LC_CTYPE", "TZ"}

// detachedSystemPath is the constructed PATH's fixed tail: the standard
// system directories, in the order a login shell would search them.
var detachedSystemPath = []string{"/usr/local/bin", "/usr/bin", "/bin"}

// detachedEnv is the environment a detached child runs under:
// detachedEnvKeep's pass-throughs from env, plus a HOME from the password
// database and a PATH constructed here rather than inherited.
func detachedEnv(env []string) []string {
	var out []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if slices.Contains(detachedEnvKeep, name) {
			out = append(out, kv)
		}
	}
	if home := passwdHome(); home != "" {
		out = append(out, "HOME="+home)
	}
	return append(out, "PATH="+detachedPath())
}

// detachedPath is the PATH a detached child resolves binaries through:
// the directory coop itself was installed to, then ~/.local/bin, then the
// system directories. Inheriting it would let one prepended directory in
// a session's environment choose which container engine runs.
func detachedPath() string {
	var dirs []string
	add := func(d string) {
		if d != "" && !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	if exe, err := os.Executable(); err == nil {
		add(filepath.Dir(exe))
	}
	if home := passwdHome(); home != "" {
		add(filepath.Join(home, ".local", "bin"))
	}
	for _, d := range detachedSystemPath {
		add(d)
	}
	return strings.Join(dirs, ":")
}

// startDetached runs argv detached with exactly env. The child is
// setsid'd so it outlives the short-lived process, and the process group,
// that started it.
func startDetached(argv, env []string) error {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	// Never waited on, so it is reparented to init when this process exits.
	return cmd.Process.Release()
}
