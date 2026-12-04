package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"coop/internal/hub"
	"coop/internal/work"
)

// Capture must never prompt, so every coop work verb but done rides in the
// per-repo settings file beside the toolbox grants. The file is aimed at a
// temp dir through writeSessionSettings rather than sessionSettingsPath,
// whose path comes from the password database and so cannot be redirected
// away from the real state directory by any environment variable.
func TestSessionSettingsCarryWorkGrants(t *testing.T) {
	repo := t.TempDir()
	p := filepath.Join(t.TempDir(), "toolbox", "sprocket-v2-a1b2c3", "settings.json")
	if got := writeSessionSettings(p, repo, "/usr/local/bin/coop", "/home/user/.local/state/coop/plugin"); got != p {
		t.Fatalf("writeSessionSettings = %q, want %q", got, p)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, r := range s.Permissions.Allow {
		have[r] = true
		if strings.Contains(r, "coop work done") {
			t.Errorf("granted %q: closing a card must prompt", r)
		}
	}
	for _, body := range work.Grants() {
		if r := hub.BashRule(body); !have[r] {
			t.Errorf("missing %q in %v", r, s.Permissions.Allow)
		}
	}
	// The bare forms too, so `coop work ls` with no arguments does not hang
	// on whether the wildcard matches zero arguments.
	for _, body := range work.BareGrants() {
		if r := hub.BashExactRule(body); !have[r] {
			t.Errorf("missing %q in %v", r, s.Permissions.Allow)
		}
	}
	// And the plugin's own files, which its skills read.
	if r := "Read(//home/user/.local/state/coop/plugin/**)"; !have[r] {
		t.Errorf("missing %q in %v", r, s.Permissions.Allow)
	}
}

func TestSessionSettingsPathEmptyFallsBack(t *testing.T) {
	if got := writeSessionSettings("", t.TempDir(), "/usr/local/bin/coop", ""); got != "" {
		t.Errorf("writeSessionSettings(\"\") = %q, want \"\"", got)
	}
}

func TestSessionGrantsOrder(t *testing.T) {
	// A repo coop has never prepared has no shim directory, so the toolbox
	// contributes nothing and the work grants are the whole list.
	if got := sessionGrants(t.TempDir()); !reflect.DeepEqual(got, work.Grants()) {
		t.Errorf("sessionGrants = %v, want %v", got, work.Grants())
	}
}
