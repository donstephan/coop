package toolbox

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// codexGrants is a Codex session's list of commands to run unasked, as its
// own environment carries it. Codex has no per-session settings to inject,
// and a file would be one per repo, so that a later launch rewriting it
// widened a session already running. The launch command fixes this one, and
// the hook that reads it runs in Codex's own process, whose environment the
// session's commands cannot change.
type codexGrants struct {
	Repo   string   `json:"repo"`
	Files  string   `json:"files"`
	Grants []string `json:"grants"`
}

// CodexGrantsEnv is the value of agent.GrantsEnv for a Codex session on
// repo: the rules a Claude session would launch with, or "" when there are
// none to carry. The files are read for their fingerprint before they are
// read for the grants, so an edit between the two leaves a list that never
// matches rather than one that does.
func CodexGrantsEnv(home, repo string) string {
	files, ok := toolboxFiles(repo)
	if !ok {
		return ""
	}
	grants := GrantsIn(home, repo)
	if len(grants) == 0 {
		return ""
	}
	b, err := json.Marshal(codexGrants{Repo: repo, Files: files, Grants: grants})
	if err != nil {
		return ""
	}
	return string(b)
}

// CodexGrantsFrom reads back what CodexGrantsEnv wrote, for a session whose
// shims are in shimDir. nil, which approves nothing, for anything
// malformed, for another repo's list, and once either toolbox file has
// changed: `coop tools exec` reads both when it runs, so a session that
// edited one would otherwise choose the mounts its approved commands get.
func CodexGrantsFrom(env, shimDir string) []string {
	var g codexGrants
	if json.Unmarshal([]byte(env), &g) != nil || g.Repo == "" ||
		shimDir == "" || ShimDir(g.Repo) != shimDir {
		return nil
	}
	if files, ok := toolboxFiles(g.Repo); !ok || files != g.Files {
		return nil
	}
	return g.Grants
}

// toolboxFiles fingerprints the two files that decide what repo's container
// is. false when either cannot be read; one that is absent has a
// fingerprint of its own.
func toolboxFiles(repo string) (string, bool) {
	var parts []string
	for _, path := range []string{RepoConfigPath(repo), OverlayPath(repo)} {
		sum, err := fileSum(path)
		if errors.Is(err, fs.ErrNotExist) {
			sum = "absent"
		} else if err != nil {
			return "", false
		}
		parts = append(parts, sum)
	}
	return strings.Join(parts, " "), true
}

// fileSum is a regular file's sha256. O_NONBLOCK because the session can
// put a fifo there, and opening one would hang the hook.
func fileSum(path string) (string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil {
		return "", err
	} else if !st.Mode().IsRegular() {
		return "", fs.ErrInvalid
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ResolvesToShim reports whether the first executable file named tool along
// path is shimDir/tool, which is what a bare command name will run. A
// relative or empty entry that holds the tool counts as the first and fails
// the check, since it is whatever the cwd says it is.
func ResolvesToShim(path, shimDir, tool string) bool {
	if shimDir == "" || tool == "" || filepath.Base(tool) != tool {
		return false
	}
	want := filepath.Clean(shimDir)
	for _, dir := range filepath.SplitList(path) {
		st, err := os.Stat(filepath.Join(dir, tool))
		if err != nil || !st.Mode().IsRegular() || st.Mode()&0o111 == 0 {
			continue
		}
		return filepath.IsAbs(dir) && filepath.Clean(dir) == want
	}
	return false
}
