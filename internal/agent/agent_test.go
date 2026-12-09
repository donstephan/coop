package agent

import (
	"errors"
	"reflect"
	"testing"
)

func TestDetect(t *testing.T) {
	look := func(name string) (string, error) {
		if name == "claude" || name == "codex" {
			return "/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
	for _, c := range []struct {
		claude, codex string
		want          Set
	}{
		{"claude --continue", "codex", Set{"claude --continue", "codex"}},
		{"claude", "off", Set{Claude: "claude"}},
		{"claude", "", Set{Claude: "claude"}},
		// Anything but plain claude was the user's to spell, and tmux's
		// shell runs forms a PATH lookup cannot find.
		{"nope", "off", Set{Claude: "nope"}},
		{"FOO=x claude", "off", Set{Claude: "FOO=x claude"}},
		{"exec claude", "codex", Set{"exec claude", "codex"}},
		{"~/bin/claude", "off", Set{Claude: "~/bin/claude"}},
		{"  ", "codex", Set{Codex: "codex"}},
		{"claude", "FOO=x codex", Set{Claude: "claude"}},
	} {
		if got := Detect(c.claude, c.codex, look); got != c.want {
			t.Errorf("Detect(%q,%q) = %+v, want %+v", c.claude, c.codex, got, c.want)
		}
	}
	none := func(string) (string, error) { return "", errors.New("not found") }
	if got := Detect("claude --continue", "codex", none); got != (Set{}) {
		t.Errorf("nothing on PATH = %+v, want none", got)
	}
}

func TestSetKindsAndDefault(t *testing.T) {
	for _, c := range []struct {
		s    Set
		kind []Kind
		def  Kind
	}{
		{Set{"claude", "codex"}, []Kind{Claude, Codex}, Claude},
		{Set{Codex: "codex"}, []Kind{Codex}, Codex},
		{Set{}, nil, Claude},
	} {
		if got := c.s.Kinds(); !reflect.DeepEqual(got, c.kind) {
			t.Errorf("%+v Kinds = %v, want %v", c.s, got, c.kind)
		}
		if got := c.s.Default(); got != c.def {
			t.Errorf("%+v Default = %v, want %v", c.s, got, c.def)
		}
	}
}

func TestParse(t *testing.T) {
	for in, want := range map[string]Kind{"codex": Codex, "Codex": Codex, "claude": Claude} {
		if got, ok := Parse(in); !ok || got != want {
			t.Errorf("Parse(%q) = %v, %v", in, got, ok)
		}
	}
	for _, in := range []string{"extra", ""} {
		if _, ok := Parse(in); ok {
			t.Errorf("Parse(%q) ok", in)
		}
	}
}

func TestCodexSkillNames(t *testing.T) {
	got := CodexSkillNames("then /coop:plan <slug>, or /coop:*")
	if want := "then $coop-plan <slug>, or /coop:*"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
