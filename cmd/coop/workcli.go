package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"coop/internal/agent"
	"coop/internal/fleet"
	"coop/internal/hub"
	"coop/internal/work"
)

// isWorkCmd matches "coop work …". Dispatched before flag parsing because
// capture is called from inside sessions and must not pay for a TUI.
func isWorkCmd(args []string) bool {
	return len(args) > 0 && args[0] == "work"
}

func workUsage(w io.Writer) {
	fmt.Fprintln(w, "usage: coop work <add|ls|path|done|rm|park|unpark|run|claims|ledger|launch|sessions|watch|round|finished|status|approve|note> [args]")
	fmt.Fprintln(w, "       coop work note <slug> <text>")
	fmt.Fprintln(w, "       coop work launch <slug> [--agent claude|codex]")
	fmt.Fprintln(w, "       coop work ledger <add --files a,b [--slug s] summary|ls|close --subject s n...>")
}

// workFlags says which flags a verb takes and whether each wants a value.
// Flags are hand-parsed because package flag stops at the first positional,
// and a capture reads naturally either way round.
var workFlags = map[string]map[string]bool{
	"add":    {"after": true, "from": true, "slug": true},
	"ls":     {"json": false, "all": false},
	"path":   {},
	"done":   {"reason": true},
	"rm":     {"force": false},
	"park":   {"reason": true},
	"unpark": {},
	"run":    {},
	"claims": {},
	"ledger": {},

	"launch":   {"agent": true},
	"sessions": {},
	"watch":    {"timeout": true},
	"round":    {},
	"finished": {},
	"approve":  {},
	"note":     {},
	"status":   {},
	// The ledger's subverbs, dispatched as "ledger <sub>".
	"ledger add":   {"files": true, "slug": true},
	"ledger ls":    {},
	"ledger close": {"subject": true},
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

// codexSandboxed reports a Codex session whose sandbox cannot reach coop's
// tmux socket. Such a session's file writes need no approval, so the verbs
// that are meant to prompt would otherwise run silently there.
var codexSandboxed = func() bool {
	if os.Getenv(agent.Env) != string(agent.Codex) {
		return false
	}
	pane := os.Getenv("TMUX_PANE")
	if pane == "" {
		return false
	}
	tm := &hub.ExecTmux{Socket: hookSocket(os.Getenv("TMUX"))}
	_, err := tm.PaneCommand(pane)
	return err != nil
}

// launchAgent picks the agent a launch runs: --agent, else Claude unless
// Codex is the only one installed. An agent that is not on PATH refuses
// before anything is created, rather than starting a session that dies.
func launchAgent(name string, stderr io.Writer) (agent.Kind, int) {
	set := fleetAgents()
	kind := set.Default()
	if name != "" {
		k, ok := agent.Parse(name)
		if !ok {
			workUsage(stderr)
			return "", 2
		}
		kind = k
	}
	if set.Command(kind) == "" {
		fmt.Fprintf(stderr, "coop work: %s is not on PATH\n", kind)
		return "", 1
	}
	return kind, 0
}

func runWorkCLI(args []string, cwd string, now func() time.Time, stdout, stderr io.Writer) int {
	if len(args) < 2 {
		workUsage(stderr)
		return 2
	}
	verb, rest := args[1], args[2:]
	if _, known := workFlags[verb]; !known || strings.Contains(verb, " ") {
		workUsage(stderr)
		return 2
	}
	if verb == "ledger" && len(rest) > 0 {
		if _, sub := workFlags["ledger "+rest[0]]; sub {
			verb, rest = "ledger "+rest[0], rest[1:]
		}
	}
	pos, flags, ok := parseWorkArgs(verb, rest)
	if !ok {
		workUsage(stderr)
		return 2
	}
	switch verb {
	case "add", "path", "rm", "park", "unpark", "run", "launch", "approve":
		ok = len(pos) == 1
	case "note":
		ok = len(pos) == 2
	case "done":
		ok = len(pos) >= 1
	case "ledger add":
		ok = len(pos) == 1 && flags["files"] != ""
	case "ledger close":
		ok = len(pos) >= 1 && flags["subject"] != ""
	default:
		ok = len(pos) == 0
	}
	var nums []int
	if verb == "ledger close" {
		for _, p := range pos {
			n, err := strconv.Atoi(p)
			if err != nil {
				ok = false
			}
			nums = append(nums, n)
		}
	}
	if !ok {
		workUsage(stderr)
		return 2
	}

	// Guards against a slip: these verbs only write files, so Codex's
	// sandbox would let them run with no prompt. Failing here makes the
	// session retry with escalated permissions, which is the prompt.
	if (verb == "done" || verb == "rm" || verb == "park") && codexSandboxed() {
		fmt.Fprintf(stderr, "coop work: %s asks your partner first: run it again with escalated permissions\n", verb)
		return 1
	}

	// Long on purpose: the commander's heartbeat is what recovers a lost
	// watch, so a short timeout here is a second idle wake for the same job.
	timeout := 4 * time.Hour
	if verb == "watch" {
		if v, set := flags["timeout"]; set {
			d, err := time.ParseDuration(v)
			if err != nil {
				workUsage(stderr)
				return 2
			}
			timeout = d
		}
	}

	fail := func(err error) int {
		fmt.Fprintf(stderr, "coop work: %v\n", err)
		return 1
	}
	if verb == "finished" {
		return workFinished(fail)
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
	case "rm":
		woke, err := work.Remove(repo, pos[0], flags["force"] != "")
		if err != nil {
			return fail(err)
		}
		for _, s := range woke {
			fmt.Fprintf(stdout, "unblocked: %s\n", s)
		}
	case "park":
		if err := work.Park(repo, pos[0], flags["reason"], now()); err != nil {
			return fail(err)
		}
	case "unpark":
		if err := work.Unpark(repo, pos[0]); err != nil {
			return fail(err)
		}
	case "note":
		if err := work.Note(repo, pos[0], pos[1]); err != nil {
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
	case "launch":
		kind, code := launchAgent(flags["agent"], stderr)
		if code != 0 {
			return code
		}
		name, err := fleet.Launch(fleetTmux(), repo, pos[0], func() fleet.LaunchOptions { return fleetLaunchOptions(kind) })
		var busy *fleet.BusyError
		if errors.As(err, &busy) {
			fmt.Fprintf(stderr, "coop work: %s is running in %s\n", pos[0], busy.Session)
			return 1
		}
		var over *fleet.OverlapError
		if errors.As(err, &over) {
			fmt.Fprintf(stderr, "coop work: %s overlaps %s: %s\n", pos[0], over.Run, over.Path)
			return 1
		}
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, name)
	case "approve":
		if err := work.Approve(repo, pos[0]); err != nil {
			return fail(err)
		}
	case "sessions":
		list, err := fleet.Sessions(fleetTmux(), repo)
		if err != nil {
			return fail(err)
		}
		for _, s := range list {
			fmt.Fprintln(stdout, fleet.FormatSession(s, now()))
		}
	case "watch":
		release, err := lockWatch(repo)
		if errors.Is(err, errWatchRunning) {
			fmt.Fprintln(stdout, "running")
			return 0
		}
		if err != nil {
			return fail(err)
		}
		defer release()
		tm := fleetTmux()
		lines, err := fleet.Watch(func() (fleet.Status, bool, error) { return fleet.ReadStatus(tm, repo) }, fleetSleep, now, timeout)
		if err != nil {
			return fail(err)
		}
		for _, l := range lines {
			fmt.Fprintln(stdout, l)
		}
	case "round":
		dir, err := work.RoundDir(repo)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, dir)
	case "status":
		st, found, err := fleet.ReadStatus(fleetTmux(), repo)
		if err != nil {
			return fail(err)
		}
		if !found {
			fmt.Fprintln(stdout, "no round")
			return 0
		}
		for _, l := range fleet.FormatStatus(st, now()) {
			fmt.Fprintln(stdout, l)
		}
	case "ledger":
		dir, err := work.LedgerDir(repo)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, dir)
	case "ledger add":
		e, err := work.LedgerAdd(repo, strings.Split(flags["files"], ","), pos[0], flags["slug"], now())
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, e)
	case "ledger ls":
		lines, err := work.LedgerList(repo)
		if err != nil {
			return fail(err)
		}
		for i, l := range lines {
			fmt.Fprintf(stdout, "%d %s\n", i+1, l)
		}
	case "ledger close":
		closed, finished, err := work.LedgerClose(repo, flags["subject"], nums)
		if err != nil {
			return fail(err)
		}
		for _, l := range closed {
			fmt.Fprintln(stdout, l)
		}
		for _, s := range finished {
			fmt.Fprintf(stdout, "finished: %s\n", s)
		}
	}
	return 0
}

// workFinished marks the calling session's own pane finished. It needs no
// repo, since the mark belongs to the session rather than to a card, and
// it can only name $TMUX_PANE: a session marks itself and nothing else.
func workFinished(fail func(error) int) int {
	pane := os.Getenv("TMUX_PANE")
	if pane == "" {
		return fail(errors.New("not in a tmux pane (TMUX_PANE is unset)"))
	}
	if err := fleetTmux().SetPaneOption(pane, hub.FinishedMarker, "1"); err != nil {
		return fail(err)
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
		if (c.Stage == work.StageDone || c.Parked) && flags["all"] == "" {
			continue
		}
		shown = append(shown, c)
	}
	sort.SliceStable(shown, func(i, j int) bool {
		a, b := shown[i], shown[j]
		// Done last, parked just before it: neither is work to pick up.
		if da, db := a.Stage == work.StageDone, b.Stage == work.StageDone; da != db {
			return db
		}
		if a.Parked != b.Parked {
			return !a.Parked
		}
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
		case c.Parked && c.ParkedOn != "":
			fmt.Fprintf(stdout, "  [parked since %s]", c.ParkedOn)
		case c.Parked:
			fmt.Fprint(stdout, "  [parked]")
		case c.Waiting:
			fmt.Fprintf(stdout, "  [after %s]", c.After)
		case c.From != "":
			fmt.Fprintf(stdout, "  [from %s]", c.From)
		}
		fmt.Fprintln(stdout)
	}
	return 0
}
