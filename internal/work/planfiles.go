package work

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// PlanFiles lists the paths a card's plan declares in its **Files:**
// blocks, in first-seen order, without the line ranges a Modify entry may
// carry. No plan, or a plan with no such block, declares nothing.
func PlanFiles(repo, slug string) ([]string, error) {
	c, err := Get(repo, slug)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(c.Dir, "plan.md"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	seen := map[string]bool{}
	in := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "**Files:**" {
			in = true
			continue
		}
		if !in {
			continue
		}
		item, ok := strings.CutPrefix(line, "- ")
		if !ok {
			in = false
			continue
		}
		if _, path, labelled := strings.Cut(item, ": "); labelled {
			item = path
		}
		item = strings.Trim(strings.TrimSpace(item), "`")
		if i := strings.IndexByte(item, ':'); i >= 0 {
			item = item[:i]
		}
		if item != "" && !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	return out, sc.Err()
}
