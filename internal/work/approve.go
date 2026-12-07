package work

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// approvedFile sits in a card's run directory, so it is machine-local like
// the run it releases: an approval says "run this plan here".
const approvedFile = "approved"

// Approve records that the human approved the card's plan. It outlives the
// session it was given in, which the @coop_finished mark on that session's
// pane does not.
func Approve(repo, slug string) error {
	c, err := Get(repo, slug)
	if err != nil {
		return err
	}
	if c.Stage != StagePlanned {
		return fmt.Errorf("card %s is %s: only a planned card has a plan to approve", slug, c.Stage)
	}
	dir, err := RunDir(repo, slug)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, approvedFile), nil, 0o644)
}

// approvedOf is whether the plan in dir was approved as it now stands: a
// plan.md newer than the approval is not the plan that was approved.
func approvedOf(dir string) bool {
	mark, err := os.Stat(filepath.Join(dir, "run", approvedFile))
	if err != nil {
		return false
	}
	plan, err := os.Stat(filepath.Join(dir, "plan.md"))
	return err == nil && !plan.ModTime().After(mark.ModTime())
}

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
