package hub

import "testing"

func TestNextSessionName(t *testing.T) {
	cases := []struct {
		name     string
		existing []string
		dir      string
		want     string
	}{
		{"fresh", nil, "/home/x/proj", "proj"},
		{"maps forbidden chars", nil, "/home/x/my.repo:v2", "my-repo-v2"},
		{"taken once", []string{"roost", "proj"}, "/home/x/proj", "proj-2"},
		{"taken twice", []string{"proj", "proj-2"}, "/home/x/proj", "proj-3"},
		{"suffix free", []string{"proj-2"}, "/home/x/proj", "proj"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := NextSessionName(c.existing, c.dir); got != c.want {
				t.Fatalf("NextSessionName(%v, %q) = %q, want %q",
					c.existing, c.dir, got, c.want)
			}
		})
	}
}

// The session id is read back from a pane option any process on the
// socket can write, so it reaches the shell quoted, never bare.
func TestForkCommand(t *testing.T) {
	got := ForkCommand("claude", "0b6e-4f2a")
	if want := "claude --resume '0b6e-4f2a' --fork-session"; got != want {
		t.Errorf("ForkCommand = %q, want %q", got, want)
	}
	got = ForkCommand("claude", "x'; rm -rf ~; '")
	if want := `claude --resume 'x'\''; rm -rf ~; '\''' --fork-session`; got != want {
		t.Errorf("ForkCommand = %q, want %q", got, want)
	}
}

func TestPromptCommand(t *testing.T) {
	got := PromptCommand("claude", "/coop:sdd it's")
	if want := `claude '/coop:sdd it'\''s'`; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestUniqueSessionName(t *testing.T) {
	if got := UniqueSessionName([]string{"sprocket-v2-work-board"}, "sprocket-v2-work-board"); got != "sprocket-v2-work-board-2" {
		t.Errorf("got %q", got)
	}
	if got := UniqueSessionName(nil, "a.b:c"); got != "a-b-c" {
		t.Errorf("got %q", got)
	}
}

func TestCodexForkCommand(t *testing.T) {
	if got, want := CodexForkCommand("codex", "a'b"), `codex fork 'a'\''b'`; got != want {
		t.Errorf("CodexForkCommand = %q, want %q", got, want)
	}
}
