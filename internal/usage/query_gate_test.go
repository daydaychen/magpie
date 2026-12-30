package usage

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// x_iucai on X (v0.1.5052): 4,437 asks of the Requests page waited in
// holdBigBuild at once, each having read its blocks first, and went on
// waiting after their readers had gone; magpie was killed for its memory
// 12 times in two days. Asks past queryRunning read nothing until they
// have a turn, past queryWaiting more are told magpie is busy, and one
func TestGonePageAskReadsNothing(t *testing.T) {
	pageHome(t)
	holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	historyLog(t, 10)
	var read atomic.Int32
	building = func() { read.Add(1) }
	t.Cleanup(func() { building = nil })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := QueryPageContext(ctx, All, Filter{}, 0, 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("page: %v, want context.Canceled", err)
	}
	if _, err := HeatmapOfContext(ctx, Filter{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("heatmap: %v, want context.Canceled", err)
	}
	if n := read.Load(); n != 0 {
		t.Fatalf("%d pages read for readers that had gone", n)
	}
}
