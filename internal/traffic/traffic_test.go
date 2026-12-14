package traffic

import (
	"testing"
	"time"

	"vpsp/internal/store"
)

var sh = time.FixedZone("CST", 8*3600)

func TestEvaluate(t *testing.T) {
	now := int64(1_000_000)
	keys := []store.Key{
		{ID: 1},                    // fine
		{ID: 2, ExpireAt: now - 1}, // expired
		{ID: 3, LimitBytes: 100, Up: 60, Down: 40},       // at limit
		{ID: 4, LimitBytes: 100, Up: 10},                 // under limit
		{ID: 5, ExpireAt: now - 1, LimitBytes: 1, Up: 5}, // expired wins
	}
	got := Evaluate(keys, 0, 0, now)
	want := map[int64]string{1: "", 2: BlockedExpired, 3: BlockedLimit, 4: "", 5: BlockedExpired}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("key %d: got %q want %q", id, got[id], w)
		}
	}
	got = Evaluate(keys, 500, 500, now)
	if got[1] != BlockedPool || got[4] != BlockedPool || got[2] != BlockedExpired {
		t.Errorf("pool full: %v", got)
	}
	got = Evaluate(keys, 500, 499, now)
	if got[1] != "" {
		t.Errorf("pool not full yet: %v", got)
	}
}

func TestPeriod(t *testing.T) {
	cases := []struct {
		now  time.Time
		day  int
		want string
	}{
		{time.Date(2026, 12, 14, 10, 0, 0, 0, sh), 1, "2026-12"},
		{time.Date(2026, 12, 1, 0, 0, 0, 0, sh), 1, "2026-12"},
		{time.Date(2026, 11, 30, 23, 59, 0, 0, sh), 1, "2026-11"},
		{time.Date(2026, 12, 14, 10, 0, 0, 0, sh), 15, "2026-11"},
		{time.Date(2026, 1, 3, 10, 0, 0, 0, sh), 5, "2025-12"},
		// 2026-11-30 16:30 UTC is already Dec 1 in Shanghai.
		{time.Date(2026, 11, 30, 16, 30, 0, 0, time.UTC), 1, "2026-12"},
		{time.Date(2026, 3, 30, 0, 0, 0, 0, sh), 31, "2026-03"}, // clamped to 28
	}
	for _, c := range cases {
		if got := PeriodID(c.now, c.day, sh); got != c.want {
			t.Errorf("PeriodID(%v, %d) = %s, want %s", c.now, c.day, got, c.want)
		}
	}
	next := NextReset(time.Date(2026, 12, 14, 0, 0, 0, 0, sh), 1, sh)
	if !next.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, sh)) {
		t.Errorf("next reset = %v", next)
	}
}
