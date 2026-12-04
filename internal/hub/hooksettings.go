package hub

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// hookEvents is every Claude Code hook event coop hook subscribes to —
// keep in step with hookAction's cases.
var hookEvents = []string{
	"SessionStart", "UserPromptSubmit", "PostToolUse", "PermissionRequest",
	"PermissionDenied", "Notification", "Stop", "SessionEnd",
}

// DefaultHookSettingsPath is $XDG_STATE_HOME/coop/hooks-settings.json,
// falling back to ~/.local/state (same convention as DefaultAuditPath).
// "" disables injection — a machine with no resolvable home.
func DefaultHookSettingsPath() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "coop", "hooks-settings.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "state", "coop", "hooks-settings.json")
}

// WriteHookSettings writes the settings file injected into launched
// sessions, registering coop hook for every event and nothing else. It is
// the fallback shape, used for a session whose repo has no toolbox to
// derive grants from.
func WriteHookSettings(path, exe string) error {
	return WriteSessionSettings(path, exe, "", nil)
}

// WriteSessionSettings writes the settings file injected into launched
// sessions: coop hook on every event, plus a Bash(<tool> *) rule for each
// name in allow. It overwrites unconditionally, because the file is coop
// infrastructure regenerated from the running binary — deliberately
// unlike ArbiterHome's seed-once, user-owned arbiter.md.
//
// The grants live here, in a file coop owns and injects, rather than in
// the repo's committed .claude/settings.json. That is the whole reason
// there is no PreToolUse guard to install: a committed grant also reaches
// a claude started outside coop, where no shim is on PATH and the rule
// means "run the host's copy unattended", so it needs something to
// re-check that assumption at call time. An injected grant reaches only
// the sessions coop launched, and the caller derives allow from the shims
// that exist (toolbox.Grants), so the grant and the tool it grants are
// written by the same act and cannot desynchronize.
//
// Verified rather than assumed, the way "a PreToolUse hook outranks an
// allow rule" was: a Bash(...) rule delivered by --settings turns a
// blocked Bash call into an executed one, the Bash(<tool> *) wildcard
// form matches, and hooks and permissions coexist in one file with the
// hooks still firing.
//
// exact bodies are rendered with BashExactRule after the wildcard ones, for
// commands legitimately run with no arguments: whether Bash(<body> *) also
// matches a bare <body> is not something coop has verified, and granting
// both forms means the question never has to be answered.
//
// readDir, when set, is granted for reading (ReadDirRule): the plugin
// directory, whose skills read files beside their SKILL.md.
func WriteSessionSettings(path, exe, readDir string, allow []string, exact ...string) error {
	type hookCmd struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Timeout int    `json:"timeout"` // seconds; a wedged tmux must not stall the session
	}
	type entry struct {
		Hooks []hookCmd `json:"hooks"`
	}
	hooks := map[string][]entry{}
	for _, ev := range hookEvents {
		hooks[ev] = []entry{{Hooks: []hookCmd{
			{Type: "command", Command: shellQuote(exe) + " hook", Timeout: 5},
		}}}
	}
	doc := map[string]any{"hooks": hooks}
	// Omitted entirely rather than written empty: a session on a repo with
	// no grants must look exactly like a session from before this existed.
	if rules := SessionRules(readDir, allow, exact); len(rules) > 0 {
		doc["permissions"] = map[string]any{"allow": rules}
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

// BashRule renders a rule body ("go", "go build") as the permission rule
// written into the injected settings. One definition, because `coop tools
// grants` prints what this writes — a second copy of the format string
// would let the two drift and make the debug aid quietly wrong.
func BashRule(body string) string {
	return "Bash(" + body + " *)"
}

// BashExactRule renders a body as the rule matching that command with no
// arguments at all.
func BashExactRule(body string) string {
	return "Bash(" + body + ")"
}

// ReadDirRule renders the rule that lets a session read everything under
// dir, an absolute path outside its working directory ("//" anchors the
// pattern at the filesystem root). It is how the plugin's skills reach
// the files shipped beside their SKILL.md.
//
// It replaced --add-dir, which made claude stop every launch on a trust
// dialog for the directory, and which granted write as well. Verified
// against claude 2.1.336 rather than assumed: without the rule a Read
// there is refused for want of permission, with it the Read runs, and a
// session launched with the rule and no --add-dir shows no dialog.
//
// "" for a path that is not absolute or that carries a character which
// would close the rule early or widen its glob. That costs a prompt on
// the first read; a malformed rule could mean more than the path says.
func ReadDirRule(dir string) string {
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, "()*?[]{}") {
		return ""
	}
	return "Read(/" + filepath.Clean(dir) + "/**)"
}

// SessionRules is the allow list WriteSessionSettings writes, in order:
// the wildcard rules, the exact ones, then the read rule for readDir.
// Exported so `coop tools grants` prints the writer's own list rather
// than re-rendering it.
func SessionRules(readDir string, allow, exact []string) []string {
	var rules []string
	for _, body := range allow {
		rules = append(rules, BashRule(body))
	}
	for _, body := range exact {
		rules = append(rules, BashExactRule(body))
	}
	if r := ReadDirRule(readDir); r != "" {
		rules = append(rules, r)
	}
	return rules
}

// WithHookSettings appends the --settings flag to claudeCmd, which may
// carry its own flags ("claude --continue") — ours append after, so the
// user's command stays intact whatever it already says.
func WithHookSettings(claudeCmd, path string) string {
	return claudeCmd + " --settings " + shellQuote(path)
}
