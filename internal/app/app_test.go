package app

import (
	"testing"
	"time"

	"vpsp/internal/store"
)

func newTestApp(t *testing.T) *App {
	t.Helper()
	a, err := Open(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	if err := a.Initialize(InitOptions{Host: "127.0.0.1", Password: "correct horse battery"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Cert.SelfSigned("test"); err != nil {
		t.Fatal(err)
	}
	return a
}

func key(t *testing.T, a *App, id int64) store.Key {
	k, err := a.Store.Key(id)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestInitializeAndPassword(t *testing.T) {
	a := newTestApp(t)
	if !a.CheckPassword("correct horse battery") || a.CheckPassword("wrong") {
		t.Fatal("password check broken")
	}
	if err := a.Initialize(InitOptions{Host: "127.0.0.1", Password: "another password"}); err == nil {
		t.Fatal("second init must fail")
	}
	if err := a.SetPassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	nodes, _ := a.Store.Nodes()
	if len(nodes) != 5 || nodes[0].ID != "reality" || nodes[4].ID != "vmess" {
		t.Fatalf("nodes = %+v", nodes)
	}
	seen := map[int]bool{a.PanelPort(): true}
	for _, n := range nodes {
		if seen[n.Port] {
			t.Fatalf("duplicate port %d", n.Port)
		}
		seen[n.Port] = true
	}
}

func TestLimitBlocksAndMonthlyResetRestores(t *testing.T) {
	a := newTestApp(t)
	loc := a.Loc()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, loc)
	if _, err := a.MonthlyReset(now); err != nil {
		t.Fatal(err)
	}
	k, err := a.CreateKey(KeyInput{Name: "phone", LimitBytes: 1000})
	if err != nil {
		t.Fatal(err)
	}
	a.Core.Tracker.Add(k.User(), 400, 700)
	a.Tick(now)
	if got := key(t, a, k.ID); got.Blocked != "limit" || got.Up != 400 || got.Down != 700 {
		t.Fatalf("after traffic: %+v", got)
	}
	// Same period: nothing changes.
	a.Tick(now.Add(time.Hour))
	if key(t, a, k.ID).Blocked != "limit" {
		t.Fatal("unblocked too early")
	}
	// Next period: counters reset, key restored.
	a.Tick(time.Date(2027, 1, 1, 0, 0, 1, 0, loc))
	if got := key(t, a, k.ID); got.Blocked != "" || got.Up != 0 {
		t.Fatalf("after reset: %+v", got)
	}
	days, _ := a.Store.Daily("2026-12-01", 0)
	if len(days) != 1 || days[0].Up+days[0].Down != 1100 {
		t.Fatalf("daily history lost: %+v", days)
	}
}

func TestPoolAndManualDisable(t *testing.T) {
	a := newTestApp(t)
	now := time.Now()
	a.MonthlyReset(now)
	a.Store.SetInt(SetPoolBytes, 500)
	k1, _ := a.CreateKey(KeyInput{Name: "a"})
	k2, _ := a.CreateKey(KeyInput{Name: "b"})
	a.Core.Tracker.Add(k1.User(), 0, 600)
	a.Tick(now)
	if key(t, a, k2.ID).Blocked != "pool" {
		t.Fatal("pool overflow must block every key")
	}
	a.Store.SetInt(SetPoolBytes, 0)
	off := false
	if _, err := a.UpdateKey(k2.ID, KeyPatch{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	got := key(t, a, k2.ID)
	if got.Blocked != "" || got.Enabled {
		t.Fatalf("manual disable / pool lift: %+v", got)
	}
}

func TestDeletedKeyTrafficStillCounts(t *testing.T) {
	a := newTestApp(t)
	now := time.Now()
	k, _ := a.CreateKey(KeyInput{Name: "gone"})
	a.Core.Tracker.Add(k.User(), 10, 20)
	a.Tick(now)
	if err := a.DeleteKey(k.ID); err != nil {
		t.Fatal(err)
	}
	a.Core.Tracker.Add(k.User(), 1, 2) // late bytes from a closing connection
	a.Tick(now)
	if used := a.PoolUsed(now); used != 33 {
		t.Fatalf("pool used = %d, want 33", used)
	}
}
