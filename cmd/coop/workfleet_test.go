// cmd/coop/workfleet_test.go
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"coop/internal/agent"
)

func TestCLILauncherPaths(t *testing.T) {
	home := t.TempDir()
	l := cliLauncher(home, "/usr/local/bin/coop", nil)
	state := filepath.Join(home, ".local/state/coop")
	if l.pluginDir != filepath.Join(state, "plugin") {
		t.Fatalf("pluginDir = %q", l.pluginDir)
	}
	if l.globalSettings != filepath.Join(state, "hooks-settings.json") {
		t.Fatalf("globalSettings = %q", l.globalSettings)
	}
	for _, p := range []string{l.pluginDir, l.globalSettings} {
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
}

// Everything a launch runs and every file it writes comes from the home
// fleetHome resolves, whatever the calling pane's environment says. Each
// decoy below is one a careless resolution would honour: $HOME and
// $XDG_STATE_HOME would move the plugin and settings, COOP_CONFIG would
// turn the toolbox off, COOP_CLAUDE_CMD would replace claude, and
// COOP_HOOKS/COOP_PLUGIN would drop --settings and --plugin-dir.
func TestFleetLaunchOptionsIgnoreEnv(t *testing.T) {
	home, decoyHome, decoyXDG := t.TempDir(), t.TempDir(), t.TempDir()
	old := fleetHome
	fleetHome = func() string { return home }
	t.Cleanup(func() { fleetHome = old })
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var spawned []string
	oldSpawn := prepareSpawn
	prepareSpawn = func(argv, env []string) error { spawned = argv; return nil }
	t.Cleanup(func() { prepareSpawn = oldSpawn })
	t.Setenv("PATH", bin)
	t.Setenv("HOME", decoyHome)
	t.Setenv("XDG_STATE_HOME", decoyXDG)
	t.Setenv("COOP_CONFIG", writeConfig(t, `{"toolbox":{"enabled":false}}`))
	t.Setenv("COOP_CLAUDE_CMD", "/tmp/not-claude")
	t.Setenv("COOP_HOOKS", "0")
	t.Setenv("COOP_PLUGIN", "0")

	opts := realFleetLaunchOptions(agent.Claude)
	if opts.Cmd != "claude" {
		t.Fatalf("Cmd = %q, want claude", opts.Cmd)
	}
	repo := "/home/user/sprocket-v2"
	cmd := opts.Wrap(repo, opts.Cmd)
	state := filepath.Join(home, ".local/state/coop")
	toolbox := filepath.Join(state, "toolbox", "sprocket-v2-"+slugHash(repo))
	for _, want := range []string{
		"--settings '" + filepath.Join(toolbox, "settings.json") + "'",
		"--plugin-dir '" + filepath.Join(state, "plugin") + "'",
		filepath.Join(toolbox, "bin"),
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("command lacks %q:\n%s", want, cmd)
		}
	}
	t.Setenv("COOP_CODEX_CMD", "/tmp/not-codex")
	cx := realFleetLaunchOptions(agent.Codex)
	if cx.Agent != agent.Codex || cx.Cmd != "codex" {
		t.Fatalf("codex options = %+v, want Cmd codex", cx)
	}
	if cc := cx.Wrap(repo, cx.Cmd); strings.Contains(cc, "not-codex") || !strings.Contains(cc, "codex --no-daemon") {
		t.Errorf("codex command = %q", cc)
	}
	if es, _ := os.ReadDir(filepath.Join(home, ".agents", "skills")); len(es) == 0 {
		t.Errorf("no codex skills linked under %s", home)
	}
	if len(spawned) != 4 || strings.Join(spawned[1:], " ") != "tools prepare "+repo {
		t.Errorf("prepare spawned with %q", spawned)
	}
	for _, d := range []string{decoyHome, decoyXDG} {
		if es, _ := os.ReadDir(d); len(es) != 0 {
			t.Errorf("%s was written to", d)
		}
	}
}

// slugHash is the hash half of toolbox.Slug, derived independently.
func slugHash(repo string) string {
	sum := sha256.Sum256([]byte(repo))
	return hex.EncodeToString(sum[:4])
}

func TestCLILauncherNoExe(t *testing.T) {
	l := cliLauncher(t.TempDir(), "", nil)
	if l.hooks {
		t.Fatal("hooks should be off without an exe")
	}
	if cmd := l.command("/home/user/sprocket-v2", "claude"); strings.Contains(cmd, "--settings") {
		t.Fatalf("command carries --settings: %q", cmd)
	}
}

func TestCLIConfigPath(t *testing.T) {
	if got := cliConfigPath("/home/user"); got != "/home/user/.config/coop/config.json" {
		t.Fatalf("got %q", got)
	}
}
