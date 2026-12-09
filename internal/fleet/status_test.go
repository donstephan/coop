package fleet

import (
	"reflect"
	"testing"
	"time"

	"coop/internal/agent"
	"coop/internal/hub"
	"coop/internal/work"
)

func card(stage work.Stage) *work.Card { return &work.Card{Slug: "alpha", Stage: stage} }

func parked(c *work.Card) *work.Card { c.Parked = true; return c }

func approved(c *work.Card) *work.Card { c.Approved = true; return c }

func waiting(c *work.Card, after string) *work.Card {
	c.Waiting, c.After = true, after
	return c
}

func sess(step, status string, finished bool) []Session {
	return []Session{{Name: "sprocket-v2-alpha", Card: "alpha", Step: step, Status: status, Finished: finished}}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		name     string
		step     string
		card     *work.Card
		carriers []Session
		want     Disposition
	}{
		{"no card", "sdd", nil, nil, Missing},
		{"done wins over a session", "sdd", card(work.StageDone), sess("sdd", "busy", false), Done},
		{"review wins over a session", "sdd", card(work.StageReview), sess("sdd", "idle", true), Review},
		{"parked", "plan", parked(card(work.StageSpecced)), nil, Parked},
		{"busy session", "sdd", card(work.StageImplementing), sess("sdd", "busy", false), Running},
		{"waiting session runs", "plan", card(work.StageSpecced), sess("plan", "waiting", false), Running},
		{"busy session ignores a stale finished mark", "plan", card(work.StagePlanned), sess("plan", "busy", true), Running},
		{"plan written, not approved", "plan", card(work.StagePlanned), sess("plan", "idle", false), PlanReview},
		{"brainstorm session wrote the plan", "brainstorm", card(work.StagePlanned), sess("brainstorm", "idle", false), PlanReview},
		{"plan approved", "plan", card(work.StagePlanned), sess("plan", "idle", true), Ready},
		{"plan approved in a brainstorm session", "brainstorm", card(work.StagePlanned), sess("brainstorm", "idle", true), Ready},
		{"brainstorm left for later", "brainstorm", card(work.StageInbox), sess("brainstorm", "idle", true), Finished},
		{"brainstorm left at specced", "brainstorm", card(work.StageSpecced), sess("brainstorm", "idle", true), Finished},
		{"brainstorm waiting on the human", "brainstorm", card(work.StageSpecced), sess("brainstorm", "idle", false), Stopped},
		{"plan session stopped at specced", "plan", card(work.StageSpecced), sess("plan", "idle", false), Stopped},
		{"sdd asked in chat", "sdd", card(work.StageImplementing), sess("sdd", "idle", false), Stopped},
		{"sdd idle before the run began", "sdd", card(work.StagePlanned), sess("sdd", "idle", false), Stopped},
		{"waiting card with a session is by its session", "plan", waiting(card(work.StageSpecced), "beta"), sess("plan", "busy", false), Running},
		{"waiting card", "sdd", waiting(card(work.StagePlanned), "beta"), nil, Blocked},
		{"plan session ended unapproved", "plan", card(work.StagePlanned), nil, PlanReview},
		{"plan approved, its session closed", "plan", approved(card(work.StagePlanned)), nil, Ready},
		{"brainstorm-launched plan approved, session closed", "brainstorm", approved(card(work.StagePlanned)), nil, Ready},
		{"approved plan being discussed again", "plan", approved(card(work.StagePlanned)), sess("plan", "idle", false), PlanReview},
		{"brainstorm-launched plan, session ended", "brainstorm", card(work.StagePlanned), nil, PlanReview},
		{"planned, approved into the round", "sdd", card(work.StagePlanned), nil, Ready},
		{"inbox", "brainstorm", card(work.StageInbox), nil, Ready},
		{"specced", "plan", card(work.StageSpecced), nil, Ready},
		{"specced after its brainstorm ended", "brainstorm", card(work.StageSpecced), nil, Ready},
		{"interrupted run", "sdd", card(work.StageImplementing), nil, Ready},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, s := Classify(Entry{Slug: "alpha", Step: c.step}, c.card, c.carriers)
			if got != c.want {
				t.Fatalf("got %s, want %s", got, c.want)
			}
			if (len(c.carriers) > 0 && c.want != Missing) != (s != nil) {
				t.Errorf("session = %+v", s)
			}
		})
	}
}

// A finished idle plan session beside a busy sdd one: the busy one decides.
func TestClassifyPrefersActiveCarrier(t *testing.T) {
	carriers := []Session{
		{Name: "old", Step: "plan", Status: "idle", Finished: true},
		{Name: "new", Step: "sdd", Status: "busy"},
	}
	d, s := Classify(Entry{Slug: "alpha", Step: "plan"}, card(work.StagePlanned), carriers)
	if d != Running || s == nil || s.Name != "new" {
		t.Fatalf("got %s %+v", d, s)
	}
}

// Idle-unfinished beats idle-finished: someone is still waiting there.
func TestClassifyPrefersUnfinishedIdleCarrier(t *testing.T) {
	carriers := []Session{
		{Name: "old", Step: "plan", Status: "idle", Finished: true},
		{Name: "open", Step: "plan", Status: "idle"},
	}
	d, s := Classify(Entry{Slug: "alpha", Step: "plan"}, card(work.StagePlanned), carriers)
	if d != PlanReview || s == nil || s.Name != "open" {
		t.Fatalf("got %s %+v", d, s)
	}
}

func buildFixture() Status {
	r := Round{Limit: 3, Unreadable: []string{"# Round"}, Entries: []Entry{
		{Slug: "alpha", Step: "sdd"}, {Slug: "beta", Step: "plan"}, {Slug: "gamma", Step: "plan"}, {Slug: "gone", Step: "sdd"}}}
	cards := []work.Card{
		{Slug: "alpha", Stage: work.StageImplementing, Detail: "4/9"},
		{Slug: "beta", Stage: work.StageSpecced},
		{Slug: "gamma", Stage: work.StageSpecced},
		{Slug: "delta", Stage: work.StagePlanned},
		{Slug: "eps", Stage: work.StageSpecced, Waiting: true, After: "alpha"},
		{Slug: "zeta", Stage: work.StagePlanned, Parked: true},
		{Slug: "eta", Stage: work.StageInbox},
	}
	return Build(r, cards, fixtureSessions())
}

var statusNow = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func fixtureSessions() []Session {
	return []Session{
		{Name: "s-alpha", Card: "alpha", Step: "sdd", Status: "busy", Since: statusNow.Add(-12 * time.Minute)},
		{Name: "s-beta", Card: "beta", Step: "plan", Status: "idle", Since: statusNow.Add(-3 * time.Minute)},
		{Name: "scratch", Status: "idle"},
		{Name: "s-delta", Card: "delta", Step: "plan", Status: "busy"},
	}
}

func TestBuild(t *testing.T) {
	s := buildFixture()
	if s.Limit != 3 || s.InFlight != 2 || s.Free != 1 {
		t.Errorf("limit/inflight/free = %d/%d/%d", s.Limit, s.InFlight, s.Free)
	}
	var got []Disposition
	for i, l := range s.Lines {
		if l.Pos != i+1 {
			t.Errorf("line %d pos %d", i, l.Pos)
		}
		got = append(got, l.Disposition)
	}
	if want := []Disposition{Running, Stopped, Ready, Missing}; !reflect.DeepEqual(got, want) {
		t.Errorf("dispositions %v, want %v", got, want)
	}
	var other []string
	for _, o := range s.Other {
		other = append(other, o.Name)
	}
	if want := []string{"scratch", "s-delta"}; !reflect.DeepEqual(other, want) {
		t.Errorf("other %v", other)
	}
	if len(s.Offer) != 1 || s.Offer[0].Slug != "delta" {
		t.Errorf("offer %+v", s.Offer)
	}
	if !reflect.DeepEqual(s.Unreadable, []string{"# Round"}) {
		t.Errorf("unreadable %q", s.Unreadable)
	}
}

func TestBuildFreeNeverNegative(t *testing.T) {
	r := Round{Limit: 1, Entries: []Entry{{Slug: "alpha", Step: "sdd"}, {Slug: "beta", Step: "sdd"}}}
	cards := []work.Card{{Slug: "alpha", Stage: work.StageImplementing}, {Slug: "beta", Stage: work.StageImplementing}}
	sessions := []Session{
		{Name: "a", Card: "alpha", Status: "busy"},
		{Name: "b", Card: "beta", Status: "busy"},
	}
	s := Build(r, cards, sessions)
	if s.InFlight != 2 || s.Free != 0 {
		t.Fatalf("in flight %d free %d", s.InFlight, s.Free)
	}
}

// Two sessions on one card hold one slot.
func TestBuildTwoCarriersOneSlot(t *testing.T) {
	r := Round{Limit: 3, Entries: []Entry{{Slug: "alpha", Step: "plan"}}}
	cards := []work.Card{{Slug: "alpha", Stage: work.StagePlanned}}
	sessions := []Session{
		{Name: "old", Card: "alpha", Step: "plan", Status: "idle", Finished: true},
		{Name: "new", Card: "alpha", Step: "sdd", Status: "busy"},
	}
	s := Build(r, cards, sessions)
	if s.InFlight != 1 || s.Free != 2 || s.Lines[0].Disposition != Running {
		t.Fatalf("%+v", s)
	}
}

func TestReadStatusNoRound(t *testing.T) {
	repo := newRepo(t)
	_, ok, err := ReadStatus(&fakeTmux{}, repo)
	if ok || err != nil {
		t.Fatalf("ok %v err %v", ok, err)
	}
}

func TestReadStatus(t *testing.T) {
	repo := newRepo(t)
	slug := speccedCard(t, repo)
	writeRound(t, repo, "limit: 2\n"+slug+" plan\n")
	tm := &fakeTmux{panes: []hub.Pane{inRepo(claudePane("carrier", "%1", "busy"), repo)}}
	tm.panes[0].Card = slug
	s, ok, err := ReadStatus(tm, repo)
	if !ok || err != nil || len(s.Lines) != 1 || s.Lines[0].Disposition != Running || s.InFlight != 1 {
		t.Fatalf("ok %v err %v %+v", ok, err, s)
	}
}

func TestReadStatusOtherCheckout(t *testing.T) {
	repo, other := newRepo(t), newRepo(t)
	slug := speccedCard(t, repo)
	writeRound(t, repo, slug+" plan\n")
	p := inRepo(claudePane("carrier", "%1", "busy"), other)
	p.Card = slug
	s, ok, err := ReadStatus(&fakeTmux{panes: []hub.Pane{p}}, repo)
	if !ok || err != nil {
		t.Fatalf("ok %v err %v", ok, err)
	}
	if s.Lines[0].Disposition != Ready || s.InFlight != 0 {
		t.Errorf("disposition %s in flight %d", s.Lines[0].Disposition, s.InFlight)
	}
}

func TestFormatStatus(t *testing.T) {
	want := []string{
		"round\tlimit 3\tin flight 2\tfree 1",
		"1\trunning\talpha\tsdd\timplementing 4/9\ts-alpha busy 12m",
		"2\tstopped\tbeta\tplan\tspecced\ts-beta idle 3m",
		"3\tready\tgamma\tplan\tspecced",
		"4\tmissing\tgone\tsdd\t-",
		"unreadable\t# Round",
		"session\tscratch\t-\tidle",
		"session\ts-delta\tdelta\tbusy",
		"offer\tdelta\tplanned",
	}
	if got := FormatStatus(buildFixture(), statusNow); !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
}

func TestFormatStatusBlocked(t *testing.T) {
	r := Round{Limit: 3, Entries: []Entry{{Slug: "alpha", Step: "sdd"}}}
	cards := []work.Card{{Slug: "alpha", Stage: work.StagePlanned, Waiting: true, After: "beta"}}
	got := FormatStatus(Build(r, cards, nil), statusNow)
	if want := "1\tblocked\talpha\tsdd\tplanned\tafter beta"; got[1] != want {
		t.Fatalf("got %q, want %q", got[1], want)
	}
}

func TestFormatStatusReviewNamesOpenSession(t *testing.T) {
	r := Round{Limit: 3, Entries: []Entry{{Slug: "alpha", Step: "sdd"}}}
	cards := []work.Card{{Slug: "alpha", Stage: work.StageReview}}
	sessions := []Session{{Name: "s-alpha", Card: "alpha", Step: "sdd", Status: "idle", Since: statusNow.Add(-3 * time.Minute)}}
	got := FormatStatus(Build(r, cards, sessions), statusNow)
	if want := "1\treview\talpha\tsdd\treview\ts-alpha idle 3m"; got[1] != want {
		t.Fatalf("got %q, want %q", got[1], want)
	}
}

func TestFormatStatusAgent(t *testing.T) {
	r := Round{Limit: 3, Entries: []Entry{
		{Slug: "alpha", Step: "sdd", Agent: agent.Codex},
		{Slug: "beta", Step: "sdd"},
	}}
	cards := []work.Card{
		{Slug: "alpha", Stage: work.StagePlanned},
		{Slug: "beta", Stage: work.StagePlanned},
	}
	got := FormatStatus(Build(r, cards, nil), statusNow)
	if want := "1\tready\talpha\tsdd codex\tplanned"; got[1] != want {
		t.Errorf("got %q, want %q", got[1], want)
	}
	if want := "2\tready\tbeta\tsdd\tplanned"; got[2] != want {
		t.Errorf("got %q, want %q", got[2], want)
	}
}
