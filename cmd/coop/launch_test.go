package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"coop/internal/agent"
	"coop/internal/hub"
	"coop/internal/toolbox"
)

// A launched session carries --settings and --plugin-dir and no
// --add-dir, which would stop every launch on claude's trust dialog for
// the plugin directory.
func TestLauncherAddsNoDirectory(t *testing.T) {
	l := launcher{
		hooks:          true,
		exe:            "/home/user/bin/coop",
		globalSettings: "/state/coop/hooks-settings.json",
		pluginDir:      "/state/coop/plugin",
		toolboxCmd:     func(_, cmd string) string { return "env PATH='/shims':\"$PATH\" " + cmd },
		settingsFor:    func(_, _ string) string { return "/state/coop/toolbox/sprocket-v2-a1b2c3/settings.json" },
	}
	got := l.command("/home/user/sprocket-v2", "claude")
	if !strings.Contains(got, "--settings") || !strings.Contains(got, "--plugin-dir") {
		t.Fatalf("missing a flag: %q", got)
	}
	if strings.Contains(got, "--add-dir") {
		t.Errorf("--add-dir is back: %q", got)
	}
}

// The per-repo file is what carries that repo's grants; the global one
// has hooks and nothing else. Falling back to the global file when the
// per-repo write fails costs the session its grants, never its hooks.
func TestLauncherPrefersPerRepoSettings(t *testing.T) {
	base := launcher{
		hooks:          true,
		exe:            "/home/user/bin/coop",
		globalSettings: "/state/coop/hooks-settings.json",
		toolboxCmd:     func(_, cmd string) string { return cmd },
	}

	perRepo := base
	perRepo.settingsFor = func(_, _ string) string { return "/state/coop/toolbox/sprocket-v2-a1b2c3/settings.json" }
	if got := perRepo.command("/home/user/sprocket-v2", "claude"); !strings.Contains(got, "toolbox/sprocket-v2-a1b2c3/settings.json") {
		t.Errorf("did not use the per-repo settings: %q", got)
	}

	failed := base
	failed.settingsFor = func(_, _ string) string { return "" }
	if got := failed.command("/home/user/sprocket-v2", "claude"); !strings.Contains(got, "hooks-settings.json") {
		t.Errorf("did not fall back to the global settings: %q", got)
	}
}

// Shims outlive a config change, so a toolbox turned off can leave a full
// shim directory on disk. Deriving grants from it while nothing puts it
// on PATH is exactly the unbacked grant this design removes.
func TestLauncherWritesNoGrantsWithoutTheToolbox(t *testing.T) {
	called := false
	l := launcher{
		hooks:          true,
		exe:            "/home/user/bin/coop",
		globalSettings: "/state/coop/hooks-settings.json",
		toolboxCmd:     nil, // toolbox off, or no engine installed
		settingsFor: func(_, _ string) string {
			called = true
			return "/state/coop/toolbox/sprocket-v2-a1b2c3/settings.json"
		},
	}
	got := l.command("/home/user/sprocket-v2", "claude")
	if called {
		t.Error("derived per-repo grants with the toolbox off")
	}
	if !strings.Contains(got, "hooks-settings.json") {
		t.Errorf("lost the hook settings: %q", got)
	}
}

// -hooks=false means no --settings at all: e2e-smoke.sh's fake claude
// takes no flags, and a settings file carrying only permissions would
// still be a flag it cannot parse.
func TestLauncherHooksOffAppendsNoSettings(t *testing.T) {
	l := launcher{
		hooks:          false,
		globalSettings: "/state/coop/hooks-settings.json",
		toolboxCmd:     func(_, cmd string) string { return cmd },
		settingsFor:    func(_, _ string) string { return "/state/coop/toolbox/x/settings.json" },
	}
	if got := l.command("/home/user/sprocket-v2", "sleep 300"); strings.Contains(got, "--settings") {
		t.Errorf("appended --settings with hooks off: %q", got)
	}
}

// A positional prompt and a duplicate's resume flags ride on the base
// command, ahead of everything the launcher appends.
func TestLauncherAppendsAfterBase(t *testing.T) {
	l := launcher{
		hooks:          true,
		exe:            "/home/user/bin/coop",
		globalSettings: "/state/coop/hooks-settings.json",
		pluginDir:      "/state/coop/plugin",
	}
	for _, base := range []string{
		hub.ForkCommand("claude", "abc"),
		hub.PromptCommand("claude", "/coop:sdd 2026-12-01-x"),
	} {
		if got := l.command("/home/user/sprocket-v2", base); !strings.HasPrefix(got, base+" --settings") {
			t.Errorf("base command is not the prefix: %q", got)
		}
	}
}

func TestLauncherCodex(t *testing.T) {
	var granted []string
	list := `{"grants":["go test"],"repo":"it's"}`
	l := launcher{
		hooks: true, exe: "/home/user/bin/coop",
		globalSettings: "/state/hooks-settings.json", pluginDir: "/state/plugin",
		toolboxCmd:  func(_, cmd string) string { return "env PATH='/shims':\"$PATH\" " + cmd },
		codexGrants: func(repo string) string { granted = append(granted, repo); return list },
	}
	got := l.codex("/home/user/sprocket-v2", "codex 'hi'")
	want := `env PATH='/shims':"$PATH" env COOP_AGENT=codex COOP_CODEX_GRANTS='{"grants":["go test"],"repo":"it'\''s"}' codex 'hi' --no-daemon -c allow_login_shell=false` + hub.CodexHookFlags("/home/user/bin/coop")
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if !slices.Equal(granted, []string{"/home/user/sprocket-v2"}) {
		t.Errorf("grants read for %v", granted)
	}

	list = ""
	if got := l.codex("/home/user/sprocket-v2", "codex"); strings.Contains(got, agent.GrantsEnv) {
		t.Errorf("no grants should leave the variable out: %s", got)
	}
}

func TestLauncherCodexBare(t *testing.T) {
	called := false
	grants := func(string) string { called = true; return "list" }
	l := launcher{codexGrants: grants}
	got := l.codex("/home/user/sprocket-v2", "codex")
	if want := "env COOP_AGENT=codex codex --no-daemon -c allow_login_shell=false"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if called {
		t.Error("grants read with hooks off")
	}
	l.hooks, l.exe = true, "/home/user/bin/coop"
	if got := l.codex("/home/user/sprocket-v2", "codex"); called || strings.Contains(got, agent.GrantsEnv) {
		t.Errorf("no toolbox should carry no grants: %s", got)
	}
}

// tmux rejects a command of around 16 KB, so a grants value too long to carry
// is left out and the session starts, asking for those commands.
func TestLauncherCodexLeavesOutHugeGrants(t *testing.T) {
	l := launcher{hooks: true, exe: "/home/user/bin/coop", toolboxCmd: func(_, cmd string) string { return cmd }}
	for _, c := range []struct {
		name string
		size int
		want bool
	}{{"fits", 4 << 10, true}, {"at the limit", maxGrantsEnv - 2, true}, {"over", maxGrantsEnv, false}, {"huge", 40 << 10, false}} {
		g := strings.Repeat("a", c.size)
		l.codexGrants = func(string) string { return g }
		got := l.codex("/home/user/sprocket-v2", "codex")
		if has := strings.Contains(got, agent.GrantsEnv); has != c.want {
			t.Errorf("%s: carries grants = %v, want %v", c.name, has, c.want)
		}
		if !strings.Contains(got, "--no-daemon") || !strings.Contains(got, "hook codex") {
			t.Errorf("%s: command lost its flags", c.name)
		}
	}
	// Quoting grows the value: apostrophes just under the limit tip it over.
	g := strings.Repeat("'", maxGrantsEnv/3)
	l.codexGrants = func(string) string { return g }
	if got := l.codex("/home/user/sprocket-v2", "codex"); strings.Contains(got, agent.GrantsEnv) {
		t.Errorf("a value that quotes to %d bytes was carried", len(shellQuote(g)))
	}
}

// The whole path with nothing seamed: the launch command for an awkward repo
// path, run by sh, hands a stub standing in for codex its grants; the real
// checks approve a granted command from them and refuse it once the repo's
// toolbox.json changes.
func TestCodexLaunchToHookEndToEnd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if !strings.HasPrefix(toolbox.StateRoot(), home) {
		t.Skip("home comes from the password database here, not HOME")
	}
	repo := filepath.Join(t.TempDir(), "it's a repo")
	if err := os.MkdirAll(filepath.Join(repo, ".coop"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(repo, ".coop", "toolbox.json")
	if err := os.WriteFile(cfg, []byte(`{"commands":{"go":{"allow":["test"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	shimDir := toolbox.ShimDir(repo)
	if err := os.MkdirAll(shimDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shimDir, "go"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nprintf '%s\\n%s\\n' \"$COOP_CODEX_GRANTS\" \"$PATH\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	l := launcher{
		hooks: true, exe: "/home/user/bin/coop",
		toolboxCmd:  func(_, cmd string) string { return "env PATH=" + shellQuote(shimDir) + `:"$PATH" ` + cmd },
		codexGrants: func(repo string) string { return toolbox.CodexGrantsEnv(home, repo) },
	}
	out, err := exec.Command("sh", "-c", l.codex(repo, shellQuote(stub))).Output()
	if err != nil {
		t.Fatalf("launch command: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 2 || lines[0] == "" {
		t.Fatalf("stub printed %q, want the grants then PATH", out)
	}
	env := map[string]string{"PATH": lines[1], agent.GrantsEnv: lines[0]}

	approved := func() bool {
		in, _ := json.Marshal(map[string]any{
			"hook_event_name": "PermissionRequest", "tool_name": "Bash",
			"tool_input": map[string]string{"command": "go test ./..."},
		})
		var got bytes.Buffer
		runHookCLI([]string{"hook", "codex"}, bytes.NewReader(in), &got, func(k string) string { return env[k] })
		return got.Len() > 0
	}
	if !approved() {
		t.Fatalf("go test ./... was not approved from grants %s", env[agent.GrantsEnv])
	}
	// The grant is still in the list, but the name no longer resolves to a shim.
	shim := filepath.Join(shimDir, "go")
	if err := os.Rename(shim, shim+".gone"); err != nil {
		t.Fatal(err)
	}
	if approved() {
		t.Error("go test ./... was approved with no shim to resolve to")
	}
	if err := os.Rename(shim+".gone", shim); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte(`{"commands":{"go":{"allow":["test"]}},"mounts":["~:rw"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if approved() {
		t.Error("go test ./... was approved after toolbox.json changed")
	}
}
