// Package traffic holds the pure rules for quotas, expiry and the monthly
// reset period, so they can be tested without a database or a proxy.
package traffic

import (
	"time"

	"vpsp/internal/store"
)

const (
	BlockedExpired = "expired"
	BlockedLimit   = "limit"
	BlockedPool    = "pool"
)

// Evaluate returns the blocked reason each key should have now.
// poolUsed is the server-wide usage in the current period; pool 0 = no pool.
func Evaluate(keys []store.Key, pool, poolUsed, now int64) map[int64]string {
	out := make(map[int64]string, len(keys))
	poolFull := pool > 0 && poolUsed >= pool
	for _, k := range keys {
		switch {
		case k.ExpireAt > 0 && now >= k.ExpireAt:
			out[k.ID] = BlockedExpired
		case k.LimitBytes > 0 && k.Up+k.Down >= k.LimitBytes:
			out[k.ID] = BlockedLimit
		case poolFull && !k.PoolExempt:
			out[k.ID] = BlockedPool
		default:
			out[k.ID] = ""
		}
	}
	return out
}

// ClampResetDay keeps the reset day inside every month.
func ClampResetDay(d int) int {
	if d < 1 {
		return 1
	}
	if d > 28 {
		return 28
	}
	return d
}

// PeriodStart is the start of the billing period containing now: the most
// recent resetDay 00:00 in loc.
func PeriodStart(now time.Time, resetDay int, loc *time.Location) time.Time {
	resetDay = ClampResetDay(resetDay)
	t := now.In(loc)
	start := time.Date(t.Year(), t.Month(), resetDay, 0, 0, 0, 0, loc)
	if t.Before(start) {
		start = start.AddDate(0, -1, 0)
	}
	return start
}

// PeriodID names a period, e.g. "2026-12" for the period starting in December.
func PeriodID(now time.Time, resetDay int, loc *time.Location) string {
	return PeriodStart(now, resetDay, loc).Format("2006-01")
}

// NextReset is the start of the following period.
func NextReset(now time.Time, resetDay int, loc *time.Location) time.Time {
	return PeriodStart(now, resetDay, loc).AddDate(0, 1, 0)
}

// Day is the local calendar day used for daily history.
func Day(now time.Time, loc *time.Location) string { return now.In(loc).Format("2006-01-02") }
