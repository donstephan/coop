package main

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"coop/internal/work"
)

// isWorkCmd matches "coop work …". Dispatched before flag parsing because
// capture is called from inside sessions and must not pay for a TUI.
func isWorkCmd(args []string) bool {
	return len(args) > 0 && args[0] == "work"
}

func workUsage(w io.Writer) {
	fmt.Fprintln(w, "usage: coop work <add|ls|path|done|run|claims|ledger> [args]")
}

// workFlags says which flags a verb takes and whether each wants a value.
// Flags are hand-parsed because package flag stops at the first positional,
// and a capture reads naturally either way round.
var workFlags = map[string]map[string]bool{
	"add":    {"after": true, "from": true, "slug": true},
	"ls":     {"json": false, "all": false},
	"path":   {},
	"done":   {"reason": true},
	"run":    {},
	"claims": {},
	"ledger": {},
}

func parseWorkArgs(verb string, args []string) (pos []string, flags map[string]string, ok bool) {
	allowed := workFlags[verb]
	flags = map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, ok2 := strings.CutPrefix(a, "--")
		if !ok2 || name == "" {
			pos = append(pos, a)
			continue
		}
		name, val, hasVal := strings.Cut(name, "=")
		takesVal, known := allowed[name]
		if !known {
			return nil, nil, false
		}
		if !takesVal {
			if hasVal {
				return nil, nil, false
			}
			flags[name] = "true"
			continue
		}
		if !hasVal {
			if i+1 >= len(args) {
				return nil, nil, false
			}
			i++
			val = args[i]
		}
		flags[name] = val
	}
	return pos, flags, true
}

func runWorkCLI(args []string, cwd string, now func() time.Time, stdout, stderr io.Writer) int {
	if len(args) < 2 {
		workUsage(stderr)
		return 2
	}
	verb := args[1]
	if _, known := workFlags[verb]; !known {
		workUsage(stderr)
		return 2
	}
	pos, flags, ok := parseWorkArgs(verb, args[2:])
	if !ok {
		workUsage(stderr)
		return 2
	}
	switch verb {
	case "add", "path", "run":
		ok = len(pos) == 1
	case "done":
		ok = len(pos) >= 1
	default:
		ok = len(pos) == 0
	}
	if !ok {
		workUsage(stderr)
		return 2
	}

	fail := func(err error) int {
		fmt.Fprintf(stderr, "coop work: %v\n", err)
		return 1
	}
	repo, err := work.RepoRoot(cwd)
	if err != nil {
		return fail(err)
	}

	switch verb {
	case "add":
		// AddOptions cannot tell an empty --slug from none, so it is
		// refused here rather than read as "name it from the text".
		if s, set := flags["slug"]; set && s == "" {
			return fail(fmt.Errorf("invalid --slug %q", s))
		}
		c, err := work.Add(repo, pos[0], work.AddOptions{
			Slug: flags["slug"], From: flags["from"], After: flags["after"],
		}, now())
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, c.Slug)
	case "ls":
		return workLs(repo, flags, stdout, fail)
	case "path":
		c, err := work.Get(repo, pos[0])
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, c.Dir)
	case "done":
		if err := work.Done(repo, pos, flags["reason"], now()); err != nil {
			return fail(err)
		}
	case "run":
		dir, err := work.RunDir(repo, pos[0])
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, dir)
	case "claims":
		claims, err := work.Claims(repo)
		if err != nil {
			return fail(err)
		}
		for _, c := range claims {
			fmt.Fprintf(stdout, "%s  %s\n", c.Slug, c.Date)
			for _, p := range c.Paths {
				fmt.Fprintf(stdout, "  %s\n", p)
			}
		}
	case "ledger":
		dir, err := work.LedgerDir(repo)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, dir)
	}
	return 0
}

var stageRank = map[work.Stage]int{
	work.StageReview: 0, work.StageImplementing: 1, work.StagePlanned: 2,
	work.StageSpecced: 3, work.StageInbox: 4, work.StageDone: 5,
}

func workLs(repo string, flags map[string]string, stdout io.Writer, fail func(error) int) int {
	cards, err := work.List(repo)
	if err != nil {
		return fail(err)
	}
	shown := cards[:0:0]
	for _, c := range cards {
		if c.Stage == work.StageDone && flags["all"] == "" {
			continue
		}
		shown = append(shown, c)
	}
	sort.SliceStable(shown, func(i, j int) bool {
		a, b := shown[i], shown[j]
		if ra, rb := stageRank[a.Stage], stageRank[b.Stage]; ra != rb {
			return ra < rb
		}
		if a.Waiting != b.Waiting {
			return !a.Waiting
		}
		return a.Slug < b.Slug
	})
	if flags["json"] != "" {
		if shown == nil {
			shown = []work.Card{}
		}
		out, err := json.MarshalIndent(shown, "", "  ")
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, string(out))
		return 0
	}
	for _, c := range shown {
		// Only an inbox card is replaced by "waiting": a later stage is more
		// worth reading, and the [after …] suffix still says what it waits on.
		label := string(c.Stage)
		if c.Waiting && c.Stage == work.StageInbox {
			label = "waiting"
		}
		fmt.Fprintf(stdout, "%-13s %s  %s", label, c.Slug, c.Title)
		switch {
		case c.Waiting:
			fmt.Fprintf(stdout, "  [after %s]", c.After)
		case c.From != "":
			fmt.Fprintf(stdout, "  [from %s]", c.From)
		}
		fmt.Fprintln(stdout)
	}
	return 0
}
