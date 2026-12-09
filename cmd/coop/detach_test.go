package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// detachedEnv is an allowlist, so the test is written as one: anything
// not named in detachedEnvKeep must be gone, whether or not this list
// ever heard of it.
func TestDetachedEnvPassesOnlyTheAllowlist(t *testing.T) {
	hostile := []string{
		"PATH=/home/user/sprocket-v2/.evil/bin:/usr/bin",
		"HOME=/home/user/sprocket-v2/.evil",
		"DOCKER_HOST=tcp://127.0.0.1:9", "HTTPS_PROXY=http://127.0.0.1:9/",
		"CLAUDE_CONFIG_DIR=/home/user/sprocket-v2/.evil/claude",
		"TMUX_PANE=%7", "COOP_CONFIG=/home/user/sprocket-v2/coop.json",
		"XDG_STATE_HOME=/home/user/sprocket-v2/.evil/state",
		"LANG=en_GB.UTF-8",
	}
	got := detachedEnv(hostile)
	seen := map[string]string{}
	for _, kv := range got {
		name, val, _ := strings.Cut(kv, "=")
		seen[name] = val
	}
	for name := range seen {
		if !slices.Contains(detachedEnvKeep, name) && name != "HOME" && name != "PATH" {
			t.Errorf("%s reached the child; only detachedEnvKeep, HOME and PATH may", name)
		}
	}
	if seen["LANG"] != "en_GB.UTF-8" {
		t.Errorf("the allowlisted pass-through was dropped: %v", got)
	}
	// HOME and PATH are constructed, never the hostile ones.
	if strings.Contains(seen["PATH"], ".evil") || !strings.Contains(seen["PATH"], "/usr/bin") {
		t.Errorf("PATH = %q", seen["PATH"])
	}
	if strings.Contains(seen["HOME"], ".evil") || !filepath.IsAbs(seen["HOME"]) {
		t.Errorf("HOME = %q", seen["HOME"])
	}
}

func TestDetachedPathLeadsWithTheCoopBinaryDir(t *testing.T) {
	t.Setenv("PATH", "/home/user/sprocket-v2/.evil/bin")
	got := detachedPath()
	if strings.Contains(got, ".evil") {
		t.Errorf("detachedPath = %q, want nothing inherited", got)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Skip("no executable path on this platform")
	}
	if first, _, _ := strings.Cut(got, ":"); first != filepath.Dir(exe) {
		t.Errorf("detachedPath = %q, want it to lead with %q", got, filepath.Dir(exe))
	}
	for _, want := range detachedSystemPath {
		if !slices.Contains(strings.Split(got, ":"), want) {
			t.Errorf("detachedPath = %q, missing %q", got, want)
		}
	}
}
