// Package app wires the store, the embedded proxy core, certificates and the
// traffic rules together. The web layer and the CLI only talk to App.
package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"vpsp/internal/cert"
	"vpsp/internal/core"
	"vpsp/internal/store"
	"vpsp/internal/sub"
	"vpsp/internal/sys"
	"vpsp/internal/traffic"
)

// Setting keys.
const (
	SetHost       = "host"        // public IP clients connect to
	SetPanelPort  = "panel_port"  //
	SetPanelPath  = "panel_path"  // random path segment for the panel
	SetSubPath    = "sub_path"    // random path segment for subscriptions
	SetAdminHash  = "admin_hash"  // bcrypt
	SetLabel      = "label"       // node name prefix
	SetPoolBytes  = "pool_bytes"  // 0 = no pool
	SetResetDay   = "reset_day"   // 1..28
	SetLastPeriod = "last_period" // period of the last monthly reset
	SetTimezone   = "timezone"
	SetAutoUpdate = "auto_update" // "0" turns daily automatic updates off
)

type App struct {
	Store   *store.Store
	Core    *core.Core
	Cert    *cert.Manager
	Sampler *sys.Sampler
	DataDir string
	Dev     bool

	mu  sync.Mutex // serializes rebuilds and evaluations
	loc *time.Location
}

func Open(dataDir string, dev bool) (*App, error) {
	st, err := store.Open(filepath.Join(dataDir, "vpsp.db"))
	if err != nil {
		return nil, err
	}
	a := &App{Store: st, Core: core.New(), DataDir: dataDir, Dev: dev}
	a.Cert = &cert.Manager{Dir: filepath.Join(dataDir, "cert"), IP: a.Host()}
	a.Core.CurrentCert = a.Cert
	a.loc = time.FixedZone("CST", 8*3600)
	if tz, _ := st.Get(SetTimezone); tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			a.loc = l
		}
	}
	return a, nil
}

func (a *App) Close() {
	a.Core.Close()
	a.Store.Close()
}

func (a *App) Initialized() bool {
	h, _ := a.Store.Get(SetAdminHash)
	return h != ""
}

func (a *App) Loc() *time.Location { return a.loc }

func (a *App) Host() string {
	v, _ := a.Store.Get(SetHost)
	return v
}

func (a *App) Label() string {
	v, _ := a.Store.Get(SetLabel)
	return v
}

// AutoUpdate is on unless turned off in the panel.
func (a *App) AutoUpdate() bool {
	v, _ := a.Store.Get(SetAutoUpdate)
	return v != "0"
}

func (a *App) PanelPath() string {
	v, _ := a.Store.Get(SetPanelPath)
	return v
}

func (a *App) SubPath() string {
	v, _ := a.Store.Get(SetSubPath)
	return v
}

func (a *App) PanelPort() int   { return int(a.Store.GetInt(SetPanelPort, 0)) }
func (a *App) PoolBytes() int64 { return a.Store.GetInt(SetPoolBytes, 0) }
func (a *App) ResetDay() int    { return traffic.ClampResetDay(int(a.Store.GetInt(SetResetDay, 1))) }

// BaseURL is how browsers and clients reach the panel port.
func (a *App) BaseURL() string {
	if a.Dev {
		return "http://" + hostPort(a.Host(), a.PanelPort())
	}
	return "https://" + hostPort(a.Host(), a.PanelPort())
}

func (a *App) PanelURL() string { return a.BaseURL() + "/" + a.PanelPath() + "/" }

func (a *App) SubURL(k store.Key) string {
	return a.BaseURL() + "/" + a.SubPath() + "/" + k.Token
}

func hostPort(host string, port int) string {
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return host + ":" + strconv.Itoa(port)
}

// ---------- password ----------

const MinPasswordLen = 10

func (a *App) SetPassword(pw string) error {
	if len([]rune(pw)) < MinPasswordLen {
		return fmt.Errorf("密码至少 %d 位", MinPasswordLen)
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if err := a.Store.Set(SetAdminHash, string(h)); err != nil {
		return err
	}
	return a.Store.DeleteAllSessions()
}

func (a *App) CheckPassword(pw string) bool {
	h, _ := a.Store.Get(SetAdminHash)
	return h != "" && bcrypt.CompareHashAndPassword([]byte(h), []byte(pw)) == nil
}

// ---------- proxy config ----------

// Rebuild renders the proxy config from the database and applies it.
func (a *App) Rebuild() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.rebuildLocked()
}

func (a *App) rebuildLocked() error {
	nodes, err := a.Store.Nodes()
	if err != nil {
		return err
	}
	keys, err := a.Store.Keys()
	if err != nil {
		return err
	}
	cfg, err := core.BuildConfig(core.Input{Nodes: nodes, Keys: keys, CertPath: a.Cert.CertPath(), KeyPath: a.Cert.KeyPath()})
	if err != nil {
		return err
	}
	return a.Core.Apply(cfg)
}

// ---------- keys ----------

func RandomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func newCredentials() (token, id, password string) {
	return RandomToken(18), uuid.NewString(), RandomToken(18)
}

type KeyInput struct {
	Name       string
	LimitBytes int64
	ExpireAt   int64
}

func (a *App) CreateKey(in KeyInput) (store.Key, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return store.Key{}, errors.New("名称不能为空")
	}
	token, id, pw := newCredentials()
	k, err := a.Store.CreateKey(store.Key{Name: name, Token: token, UUID: id, Password: pw,
		LimitBytes: in.LimitBytes, ExpireAt: in.ExpireAt, Enabled: true})
	if err != nil {
		return k, err
	}
	return k, a.evaluate(time.Now(), true)
}

type KeyPatch struct {
	Name       *string
	LimitBytes *int64
	ExpireAt   *int64
	Enabled    *bool
}

func (a *App) UpdateKey(id int64, p KeyPatch) (store.Key, error) {
	k, err := a.Store.Key(id)
	if err != nil {
		return k, err
	}
	if p.Name != nil {
		n := strings.TrimSpace(*p.Name)
		if n == "" {
			return k, errors.New("名称不能为空")
		}
		k.Name = n
	}
	if p.LimitBytes != nil {
		k.LimitBytes = max(*p.LimitBytes, 0)
	}
	if p.ExpireAt != nil {
		k.ExpireAt = max(*p.ExpireAt, 0)
	}
	if p.Enabled != nil {
		k.Enabled = *p.Enabled
	}
	if err := a.Store.UpdateKey(k); err != nil {
		return k, err
	}
	if err := a.evaluate(time.Now(), true); err != nil {
		return k, err
	}
	return a.Store.Key(id)
}

// RotateKey gives the key a new subscription link and new node credentials.
func (a *App) RotateKey(id int64) (store.Key, error) {
	k, err := a.Store.Key(id)
	if err != nil {
		return k, err
	}
	k.Token, k.UUID, k.Password = newCredentials()
	k.Overrides = nil
	if err := a.Store.UpdateKey(k); err != nil {
		return k, err
	}
	return k, a.Rebuild()
}

func (a *App) DeleteKey(id int64) error {
	if err := a.Store.DeleteKey(id); err != nil {
		return err
	}
	return a.Rebuild()
}

// ---------- nodes ----------

type NodePatch struct {
	Enabled *bool
	Port    *int
	SNI     *string
}

func (a *App) UpdateNode(id string, p NodePatch) error {
	nodes, err := a.Store.Nodes()
	if err != nil {
		return err
	}
	var n *store.Node
	for i := range nodes {
		if nodes[i].ID == id {
			n = &nodes[i]
		}
	}
	if n == nil {
		return store.ErrNotFound
	}
	if p.Enabled != nil {
		n.Enabled = *p.Enabled
	}
	if p.Port != nil && *p.Port != n.Port {
		port := *p.Port
		if port < 1 || port > 65535 {
			return errors.New("端口范围 1-65535")
		}
		if port == a.PanelPort() {
			return errors.New("端口和面板端口冲突")
		}
		for _, o := range nodes {
			if o.ID != n.ID && o.Port == port && core.UDPNode(o.ID) == core.UDPNode(n.ID) {
				return fmt.Errorf("端口已被 %s 使用", o.Name)
			}
		}
		if !PortFree(port, core.UDPNode(n.ID)) {
			return errors.New("端口已被系统中其他程序占用")
		}
		n.Port = port
	}
	if p.SNI != nil {
		if n.ID != core.NodeReality {
			return errors.New("只有 Reality 节点可以设置 SNI")
		}
		sni := strings.TrimSpace(*p.SNI)
		if sni == "" || strings.ContainsAny(sni, " /:") {
			return errors.New("SNI 格式不对")
		}
		n.SNI = sni
	}
	if err := a.Store.UpsertNode(*n); err != nil {
		return err
	}
	return a.Rebuild()
}

// ---------- subscriptions ----------

func (a *App) SubParams(k store.Key) (sub.Params, error) {
	nodes, err := a.Store.Nodes()
	if err != nil {
		return sub.Params{}, err
	}
	host := a.Host()
	return sub.Params{
		Host:     host,
		IPv6:     subscriptionIPv6(host),
		Label:    a.Label(),
		Insecure: a.Cert.Meta().Mode != cert.ModeACME,
		Nodes:    nodes,
		Key:      k,
	}, nil
}

// ---------- traffic ----------

func userKeyID(user string) (int64, bool) {
	if !strings.HasPrefix(user, "k") {
		return 0, false
	}
	id, err := strconv.ParseInt(user[1:], 10, 64)
	return id, err == nil
}

// Flush moves in-memory traffic counters into the database.
func (a *App) Flush(now time.Time) error {
	taken := a.Core.Tracker.TakeTraffic()
	online := map[int64]bool{}
	for _, c := range a.Core.Tracker.Conns() {
		if id, ok := userKeyID(c.User); ok {
			online[id] = true
		}
	}
	keys, err := a.Store.Keys()
	if err != nil {
		return err
	}
	exists := map[int64]bool{}
	for _, k := range keys {
		exists[k.ID] = true
	}
	deltas := map[int64]*store.Delta{}
	get := func(id int64) *store.Delta {
		if deltas[id] == nil {
			deltas[id] = &store.Delta{KeyID: id}
		}
		return deltas[id]
	}
	for user, t := range taken {
		id, ok := userKeyID(user)
		if !ok || !exists[id] {
			id = 0 // deleted key: still counts toward the server total
		}
		d := get(id)
		d.Up += t.Up
		d.Down += t.Down
		d.Seen = id != 0
	}
	for id := range online {
		if exists[id] {
			get(id).Seen = true
		}
	}
	list := make([]store.Delta, 0, len(deltas))
	for _, d := range deltas {
		list = append(list, *d)
	}
	return a.Store.AddTraffic(traffic.Day(now, a.loc), list, now.Unix())
}

// PoolUsed is the server-wide usage in the current period.
func (a *App) PoolUsed(now time.Time) int64 {
	start := traffic.PeriodStart(now, a.ResetDay(), a.loc)
	used, err := a.Store.PoolUsage(start.Format("2006-01-02"))
	if err != nil {
		return 0
	}
	return used
}

// MonthlyReset zeroes counters once per period. Returns true if it reset.
func (a *App) MonthlyReset(now time.Time) (bool, error) {
	period := traffic.PeriodID(now, a.ResetDay(), a.loc)
	last, err := a.Store.Get(SetLastPeriod)
	if err != nil {
		return false, err
	}
	if last == period {
		return false, nil
	}
	if last != "" {
		if err := a.Store.ResetMonthly(); err != nil {
			return false, err
		}
		a.Store.Audit("monthly_reset", period, "")
	}
	return last != "", a.Store.Set(SetLastPeriod, period)
}

// Evaluate updates blocked reasons and rebuilds the proxy config if any changed.
func (a *App) Evaluate(now time.Time) error { return a.evaluate(now, false) }

// evaluate with force=true always re-renders the config (a key was added or
// switched on/off); applying an unchanged config is a no-op.
func (a *App) evaluate(now time.Time, force bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	keys, err := a.Store.Keys()
	if err != nil {
		return err
	}
	want := traffic.Evaluate(keys, a.PoolBytes(), a.PoolUsed(now), now.Unix())
	changed := false
	for _, k := range keys {
		if want[k.ID] != k.Blocked {
			if err := a.Store.SetBlocked(k.ID, want[k.ID]); err != nil {
				return err
			}
			if want[k.ID] != "" {
				a.Store.Audit("key_blocked", fmt.Sprintf("%s: %s", k.Name, want[k.ID]), "")
			}
			changed = true
		}
	}
	if force || changed || !a.Core.Status().Running {
		return a.rebuildLocked()
	}
	return nil
}

// Tick runs the periodic bookkeeping once.
func (a *App) Tick(now time.Time) {
	if err := a.Flush(now); err != nil {
		log.Printf("flush traffic: %v", err)
	}
	if _, err := a.MonthlyReset(now); err != nil {
		log.Printf("monthly reset: %v", err)
	}
	if err := a.Evaluate(now); err != nil {
		log.Printf("evaluate keys: %v", err)
	}
}

// RenewCert checks the certificate and renews it when due.
func (a *App) RenewCert(now time.Time) {
	if a.Dev {
		return
	}
	if !a.Cert.NeedsRenewal(now) {
		return
	}
	changed, err := a.Cert.Ensure(now)
	if err != nil {
		log.Printf("certificate: %v", err)
	}
	if changed {
		a.Store.Audit("cert_renewed", a.Cert.Meta().Mode, "")
	}
}

// Run starts the proxy and the background loops until ctx is done.
func (a *App) Run(ctx context.Context) error {
	a.Sampler = sys.NewSampler()
	if err := a.Cert.Load(); err != nil {
		if a.Dev {
			if err := a.Cert.SelfSigned("dev"); err != nil {
				return err
			}
		} else if _, err := a.Cert.Ensure(time.Now()); err != nil && a.Cert.Load() != nil {
			return fmt.Errorf("no usable certificate: %w", err)
		}
	}
	if _, err := a.MonthlyReset(time.Now()); err != nil {
		return err
	}
	if err := a.Evaluate(time.Now()); err != nil {
		log.Printf("start proxy core: %v", err) // the panel still starts so it can be fixed
	}
	go func() {
		flush := time.NewTicker(30 * time.Second)
		certT := time.NewTicker(6 * time.Hour)
		daily := time.NewTicker(24 * time.Hour)
		defer flush.Stop()
		defer certT.Stop()
		defer daily.Stop()
		a.RenewCert(time.Now())
		for {
			select {
			case <-ctx.Done():
				a.Flush(time.Now())
				return
			case now := <-flush.C:
				a.Tick(now)
			case now := <-certT.C:
				a.RenewCert(now)
			case now := <-daily.C:
				a.Store.PruneSessions(now.Unix())
				a.Store.PruneDaily(now.AddDate(0, 0, -400).Format("2006-01-02"))
			}
		}
	}()
	return nil
}

// ---------- online ----------

type OnlineDevice struct {
	KeyID   int64    `json:"key_id"`
	KeyName string   `json:"key_name"`
	IP      string   `json:"ip"`
	Conns   int      `json:"conns"`
	Nodes   []string `json:"nodes"`
	Since   int64    `json:"since"`
}

// Online groups open connections by key and source IP.
func (a *App) Online() []OnlineDevice {
	keys, _ := a.Store.Keys()
	names := map[int64]string{}
	for _, k := range keys {
		names[k.ID] = k.Name
	}
	type gk struct {
		id int64
		ip string
	}
	groups := map[gk]*OnlineDevice{}
	var order []gk
	for _, c := range a.Core.Tracker.Conns() {
		id, ok := userKeyID(c.User)
		if !ok {
			continue
		}
		g := gk{id, c.IP}
		d := groups[g]
		if d == nil {
			d = &OnlineDevice{KeyID: id, KeyName: names[id], IP: c.IP, Since: c.Since.Unix()}
			groups[g] = d
			order = append(order, g)
		}
		d.Conns++
		if !contains(d.Nodes, c.Inbound) {
			d.Nodes = append(d.Nodes, c.Inbound)
		}
	}
	out := make([]OnlineDevice, 0, len(order))
	for _, g := range order {
		sort.Strings(groups[g].Nodes)
		out = append(out, *groups[g])
	}
	return out
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
