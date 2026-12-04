// cmd/coop/workfleet_test.go
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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

func TestCLILauncherIgnoresXDG(t *testing.T) {
	xdg, envHome, home := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_STATE_HOME", xdg)
	t.Setenv("HOME", envHome)
	l := cliLauncher(home, "/usr/local/bin/coop", nil)
	if !strings.HasPrefix(l.pluginDir, home) || !strings.HasPrefix(l.globalSettings, home) {
		t.Fatalf("paths escaped home: %q %q", l.pluginDir, l.globalSettings)
	}
	for _, d := range []string{xdg, envHome} {
		if es, _ := os.ReadDir(d); len(es) != 0 {
			t.Fatalf("%s was written to", d)
		}
	}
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
