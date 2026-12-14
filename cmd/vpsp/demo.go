package main

import (
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"time"

	"vpsp/internal/app"
	"vpsp/internal/store"
	"vpsp/internal/traffic"
)

// cmdDemo fills a fresh data directory with sample keys and traffic history
// so the UI can be developed and previewed locally. Never used in production.
func cmdDemo(args []string) error {
	fs := flag.NewFlagSet("demo", flag.ExitOnError)
	a, err := openApp(fs, args, nil)
	if err != nil {
		return err
	}
	defer a.Close()
	if a.Initialized() {
		return errors.New("demo needs an empty data directory")
	}
	pw := os.Getenv("VPSP_ADMIN_PASSWORD")
	if pw == "" {
		return errors.New("set VPSP_ADMIN_PASSWORD")
	}
	if err := a.Initialize(app.InitOptions{Host: "127.0.0.1", Password: pw, PanelPort: 8765, Label: "Demo", PoolGB: 500}); err != nil {
		return err
	}
	if err := a.Cert.SelfSigned("demo"); err != nil {
		return err
	}
	a.Store.Set(app.SetPanelPath, "panel")
	a.Store.Set(app.SetSubPath, "sub")
	now := time.Now()
	day := 24 * 3600
	samples := []app.KeyInput{
		{Name: "我的 iPhone"},
		{Name: "MacBook", LimitBytes: 200 << 30},
		{Name: "爸爸的手机", LimitBytes: 30 << 30, ExpireAt: now.Unix() + int64(90*day)},
		{Name: "妈妈的 iPad", LimitBytes: 20 << 30},
		{Name: "旧电脑", ExpireAt: now.Unix() - int64(3*day)},
	}
	for _, s := range samples {
		if _, err := a.CreateKey(s); err != nil {
			return err
		}
	}
	keys, _ := a.Store.Keys()
	loc := a.Loc()
	start := traffic.PeriodStart(now, a.ResetDay(), loc)
	for i := 59; i >= 0; i-- {
		t := now.AddDate(0, 0, -i)
		var deltas []store.Delta
		for j, k := range keys {
			scale := []float64{3, 4, 0.8, 0.5, 0.3, 0.2}[j%6]
			down := int64(scale * (0.4 + rand.Float64()) * float64(1<<30))
			up := down / int64(8+rand.IntN(8))
			if k.Name == "旧电脑" && i < 3 {
				continue
			}
			deltas = append(deltas, store.Delta{KeyID: k.ID, Up: up, Down: down, Seen: i == 0})
		}
		if err := a.Store.AddTraffic(traffic.Day(t, loc), deltas, t.Unix()); err != nil {
			return err
		}
	}
	// Monthly counters only cover the current period.
	a.Store.ResetMonthly()
	for _, k := range keys {
		rows, _ := a.Store.Daily(start.Format("2006-01-02"), k.ID)
		var d store.Delta
		d.KeyID = k.ID
		for _, r := range rows {
			d.Up += r.Up
			d.Down += r.Down
		}
		a.Store.AddTraffic("1970-01-01", []store.Delta{d}, now.Unix())
	}
	a.Store.PruneDaily("1971-01-01")
	a.Store.Set(app.SetLastPeriod, traffic.PeriodID(now, a.ResetDay(), loc))
	a.Evaluate(now)
	fmt.Println("demo data ready: run `vpsp run --dev --data <dir>` and open http://127.0.0.1:8765/panel/")
	return nil
}
