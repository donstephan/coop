package fleet

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func l(slug string, d Disposition) Line { return Line{Entry: Entry{Slug: slug}, Disposition: d} }

func ls(slug string, d Disposition) Line {
	line := l(slug, d)
	line.Session = &Session{Name: "sprocket-v2-" + slug, Card: slug}
	return line
}

func st(limit int, lines ...Line) Status {
	s := Status{Limit: limit}
	for i := range lines {
		lines[i].Pos = i + 1
		if lines[i].Disposition.HoldsSlot() {
			s.InFlight++
		}
	}
	s.Lines = lines
	s.Free = max(0, limit-s.InFlight)
	return s
}

func TestWake(t *testing.T) {
	cases := []struct {
		name      string
		prev, cur Status
		seen      map[string]bool
		want      []string
	}{
		{"running reaches review", st(1, l("alpha", Running)), st(1, l("alpha", Review)), nil, []string{"review alpha"}},
		{"running reaches done", st(1, l("alpha", Running)), st(1, l("alpha", Done)), nil, []string{"done alpha"}},
		{"plan finishes", st(1, l("alpha", Running)), st(1, ls("alpha", PlanReview)), nil, []string{"plan-review alpha"}},
		{"plan chat goes idle again", st(1, l("alpha", Running)), st(1, ls("alpha", PlanReview)), map[string]bool{"alpha": true}, nil},
		{"plan session ends after a chat", st(1, l("alpha", Running)), st(1, l("alpha", PlanReview)), map[string]bool{"alpha": true}, []string{"plan-review alpha"}},
		{"plan approved", st(1, l("alpha", Running)), st(1, ls("alpha", Ready)), nil, []string{"ready alpha"}},
		{"brainstorm left for later", st(1, l("alpha", Running)), st(1, ls("alpha", Finished)), nil, []string{"finished alpha"}},
		{"session dies on a launched card", st(1, l("alpha", Running), l("beta", Ready)), st(1, l("alpha", Ready), l("beta", Ready)), nil, []string{"ready alpha"}},
		{"stopped card is parked", st(1, l("alpha", Stopped)), st(1, l("alpha", Parked)), nil, []string{"parked alpha"}},
		{"goes idle on the human", st(1, l("alpha", Running)), st(1, l("alpha", Stopped)), nil, nil},
		{"resumes", st(1, l("alpha", Stopped)), st(1, l("alpha", Running)), nil, nil},
		{"human answers in a plan session", st(2, ls("alpha", PlanReview)), st(2, l("alpha", Running)), nil, nil},
		{"blocked becomes ready, slot free", st(1, l("alpha", Blocked)), st(1, l("alpha", Ready)), nil, []string{"ready alpha"}},
		{"blocked becomes ready, no slot", st(1, l("alpha", Blocked), l("beta", Running)), st(1, l("alpha", Ready), l("beta", Running)), nil, nil},
		{"ready stays ready", st(1, l("alpha", Ready)), st(1, l("alpha", Ready)), nil, nil},
		{"over the limit drops to it", st(1, l("alpha", Running), l("beta", Running)), st(1, l("alpha", Review), l("beta", Running)), nil, nil},
		{"limit lowered under in flight", st(2, l("alpha", Running), l("beta", Running)), st(1, l("alpha", Running), l("beta", Running)), nil, nil},
		{"entry added", st(2, l("alpha", Running)), st(2, l("alpha", Running), l("beta", Ready)), nil, nil},
		{"entry removed while running", st(1, l("alpha", Running)), st(1), nil, nil},
		{"two at once, round order", st(2, l("alpha", Running), l("beta", Running)), st(2, l("alpha", Review), l("beta", Done)), nil, []string{"review alpha", "done beta"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Wake(c.prev, c.prev, c.cur, c.seen); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestWakeLimitRaised(t *testing.T) {
	base := st(1, l("alpha", Running), l("beta", Ready))
	cur := st(2, l("alpha", Running), l("beta", Ready))
	if got := Wake(base, base, cur, nil); !reflect.DeepEqual(got, []string{"limit 1 2"}) {
		t.Fatalf("got %v", got)
	}
}

// The limit is compared with the baseline, a card with the previous tick.
func TestWakeLimitAgainstBase(t *testing.T) {
	base := st(1, l("alpha", Running), l("beta", Ready))
	prev := st(2, l("alpha", Running), l("beta", Ready))
	if got := Wake(base, prev, prev, nil); !reflect.DeepEqual(got, []string{"limit 1 2"}) {
		t.Fatalf("got %v", got)
	}
}

// Raised, but every slot is still taken: nothing to launch into.
func TestWakeLimitRaisedNoFreeSlot(t *testing.T) {
	three := []Line{l("alpha", Running), l("beta", Running), l("gamma", Running)}
	base := st(1, three...)
	cur := st(2, three...)
	if got := Wake(base, base, cur, nil); got != nil {
		t.Fatalf("got %v", got)
	}
}

// watchSeq feeds Watch a scripted read; a nil entry is a tick with no round.
func watchSeq(t *testing.T, sleeps *int, seq ...*Status) []string {
	t.Helper()
	i := 0
	got, err := Watch(
		func() (Status, bool, error) {
			if i == len(seq) {
				t.Fatalf("polled past the last read")
			}
			s := seq[i]
			i++
			if s == nil {
				return Status{}, false, nil
			}
			return *s, true, nil
		},
		func(time.Duration) { *sleeps++ }, time.Now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func sp(s Status) *Status { return &s }

func TestWatchNoRoundExitsAtOnce(t *testing.T) {
	sleeps := 0
	got := watchSeq(t, &sleeps, nil)
	if !reflect.DeepEqual(got, []string{"no round"}) || sleeps != 0 {
		t.Errorf("got %v after %d sleeps", got, sleeps)
	}
}

func TestWatchReturnsFirstWake(t *testing.T) {
	sleeps := 0
	got := watchSeq(t, &sleeps,
		sp(st(1, l("alpha", Running))), sp(st(1, l("alpha", Running))), sp(st(1, l("alpha", Review))))
	if !reflect.DeepEqual(got, []string{"review alpha"}) || sleeps != 2 {
		t.Errorf("got %v after %d sleeps", got, sleeps)
	}
}

func TestWatchPlanChatStaysQuiet(t *testing.T) {
	pr, run := sp(st(1, ls("alpha", PlanReview))), sp(st(1, l("alpha", Running)))
	clock := launchNow
	i := 0
	seq := []*Status{pr, run, pr, run, pr}
	got, err := Watch(
		func() (Status, bool, error) {
			s := seq[min(i, len(seq)-1)]
			i++
			return *s, true, nil
		},
		func(d time.Duration) { clock = clock.Add(d) },
		func() time.Time { return clock },
		10*time.Second)
	if err != nil || !reflect.DeepEqual(got, []string{"timeout"}) {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestWatchPlanFinishWakesOnce(t *testing.T) {
	sleeps := 0
	got := watchSeq(t, &sleeps, sp(st(1, l("alpha", Running))), sp(st(1, ls("alpha", PlanReview))))
	if !reflect.DeepEqual(got, []string{"plan-review alpha"}) {
		t.Errorf("got %v", got)
	}
}

func TestWatchRoundVanishesMidWatch(t *testing.T) {
	sleeps := 0
	got := watchSeq(t, &sleeps,
		sp(st(1, l("alpha", Running))), nil, nil, sp(st(1, l("alpha", Running))), sp(st(1, l("alpha", Review))))
	if !reflect.DeepEqual(got, []string{"review alpha"}) || sleeps != 4 {
		t.Errorf("got %v after %d sleeps", got, sleeps)
	}
}

func TestWatchRoundEmptiedMidWatch(t *testing.T) {
	sleeps := 0
	got := watchSeq(t, &sleeps,
		sp(st(1, l("alpha", Running))), sp(st(3)), sp(st(1, l("alpha", Running))), sp(st(1, l("alpha", Review))))
	if !reflect.DeepEqual(got, []string{"review alpha"}) {
		t.Errorf("got %v", got)
	}
}

func TestWatchTimeout(t *testing.T) {
	clock := launchNow
	got, err := Watch(
		func() (Status, bool, error) { return st(1, l("alpha", Running)), true, nil },
		func(d time.Duration) { clock = clock.Add(d) },
		func() time.Time { return clock },
		5*time.Second)
	if err != nil || !reflect.DeepEqual(got, []string{"timeout"}) {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestWatchReadError(t *testing.T) {
	boom := errors.New("boom")
	n := 0
	_, err := Watch(
		func() (Status, bool, error) {
			n++
			if n == 2 {
				return Status{}, true, boom
			}
			return st(1, l("alpha", Running)), true, nil
		},
		func(time.Duration) {}, time.Now, time.Hour)
	if !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
}
