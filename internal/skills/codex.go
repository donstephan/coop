package skills

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"coop/docs"
	"coop/internal/agent"
)

// codexSkipped are the skills with no Codex equivalent, such as one that
// leans on a Claude Code-only command. There are none today.
var codexSkipped = map[string]bool{}

var nameLine = regexp.MustCompile(`(?m)^name:[ \t]*(\S+)[ \t]*$`)

// WriteCodexSkills writes the embedded skills for Codex under
// <home>/.local/state/coop/codex-skills and links each into
// <home>/.agents/skills, which is where Codex looks.
//
// The tree is built in a sibling and renamed, as WritePlugin does, so a
// session starting mid-write never sees half a skill. Only links that
// point into coop's own tree are ever replaced or removed; anything else
// under the name is somebody's and comes back in skipped.
func WriteCodexSkills(home string) (skipped []string, err error) {
	linkDir := filepath.Join(home, ".agents", "skills")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		return nil, err
	}
	dir := filepath.Join(home, ".local", "state", "coop", "codex-skills")
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(parent, ".codex-skills-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	names, err := writeCodexTree(tmp)
	if err != nil {
		return nil, err
	}
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return nil, err
	}

	want := map[string]bool{}
	for _, n := range names {
		want["coop-"+n] = true
	}
	// Drop links of ours that no longer name a skill.
	if ents, err := os.ReadDir(linkDir); err == nil {
		for _, e := range ents {
			if want[e.Name()] {
				continue
			}
			lp := filepath.Join(linkDir, e.Name())
			if linkIsOurs(lp, dir) {
				os.Remove(lp)
			}
		}
	}
	for _, n := range names {
		lp := filepath.Join(linkDir, "coop-"+n)
		target := filepath.Join(dir, "coop-"+n)
		if _, err := os.Lstat(lp); err == nil {
			if !linkIsOurs(lp, dir) {
				skipped = append(skipped, lp)
				continue
			}
			if err := os.Remove(lp); err != nil {
				return skipped, err
			}
		}
		if err := os.Symlink(target, lp); err != nil {
			return skipped, err
		}
	}
	return skipped, nil
}

// linkIsOurs reports whether p is a symlink whose target is inside dir.
func linkIsOurs(p, dir string) bool {
	t, err := os.Readlink(p)
	if err != nil {
		return false
	}
	if !filepath.IsAbs(t) {
		t = filepath.Join(filepath.Dir(p), t)
	}
	t = filepath.Clean(t)
	return strings.HasPrefix(t, filepath.Clean(dir)+string(filepath.Separator))
}

// writeCodexTree writes every Codex skill into root as coop-<name> and
// returns the bare names, sorted.
func writeCodexTree(root string) ([]string, error) {
	ents, err := fs.ReadDir(pluginFS, "plugin/skills")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range ents {
		if !e.IsDir() || codexSkipped[e.Name()] {
			continue
		}
		name := e.Name()
		names = append(names, name)
		base := path.Join("plugin/skills", name)
		out := filepath.Join(root, "coop-"+name)
		err := fs.WalkDir(pluginFS, base, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			dst := filepath.Join(out, filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(p, base), "/")))
			if d.IsDir() {
				return os.MkdirAll(dst, 0o755)
			}
			raw, err := pluginFS.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(dst, codexRewrite(d.Name(), raw), 0o644)
		})
		if err != nil {
			return nil, err
		}
		if name == "init" {
			ref := filepath.Join(out, "references", "toolbox.md")
			if err := os.MkdirAll(filepath.Dir(ref), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(ref, codexRewrite("toolbox.md", []byte(docs.Toolbox)), 0o644); err != nil {
				return nil, err
			}
		}
	}
	sort.Strings(names)
	return names, nil
}

// codexRewrite turns a Claude skill file into its Codex form. Only
// markdown is touched; SKILL.md also gets its frontmatter name prefixed,
// and the $ARGUMENTS only Claude Code fills in said in words.
func codexRewrite(file string, raw []byte) []byte {
	if !strings.HasSuffix(file, ".md") {
		return raw
	}
	s := string(raw)
	if file == "SKILL.md" && strings.HasPrefix(s, "---\n") {
		if end := strings.Index(s[4:], "\n---"); end >= 0 {
			head := nameLine.ReplaceAllString(s[:4+end], "name: coop-$1")
			s = head + s[4+end:]
		}
		s = strings.ReplaceAll(s, "Arguments: `$ARGUMENTS`", "Arguments: the text after the skill's name.")
	}
	return []byte(agent.CodexSkillNames(s))
}
