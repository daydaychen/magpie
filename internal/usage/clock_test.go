package usage

import (
	"testing"
	"time"
)

// holdClock stops Clock at at for the test and gives at back, for the test
// to stamp its calls by: midnight then never falls between a call and the
// period it is asked for in.
func holdClock(t *testing.T, at time.Time) time.Time {
	t.Helper()
	old := Clock
	Clock = func() time.Time { return at }
	t.Cleanup(func() { Clock = old })
	return at
}

// Every period is read by Clock, not by the machine's own time: a call made
// on a day Clock is held at is that day's in Summarize, the Requests page and
// its chart, and the ledger; the next day's Today has none of it.
func TestPeriodsReadTheClock(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	Append(Record{Agent: "claude", Provider: "openai", Model: "m", Input: 10, Status: 200})
	if s := Summarize(Today); s.Calls != 1 {
		t.Errorf("Summarize(Today): %d calls, want 1", s.Calls)
	}
	if p := QueryPage(Today, Filter{}, 0, 10); p.Total != 1 {
		t.Errorf("QueryPage(Today): %d rows, want 1", p.Total)
	}
	if l := LedgerOf(Today, Filter{}); len(l.Rows) != 1 {
		t.Errorf("LedgerOf(Today): %d rows, want 1", len(l.Rows))
	}
	holdClock(t, now.AddDate(0, 0, 1))
	if s := Summarize(Today); s.Calls != 0 {
		t.Errorf("Summarize(Today) the next day: %d calls, want 0", s.Calls)
	}
	if p := QueryPage(Today, Filter{}, 0, 10); p.Total != 0 {
		t.Errorf("QueryPage(Today) the next day: %d rows, want 0", p.Total)
	}
}
