package web

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"vpsp/internal/app"
	"vpsp/internal/core"
	"vpsp/internal/store"
	"vpsp/internal/sub"
	"vpsp/internal/traffic"
	"vpsp/internal/update"
)

const sessionCookie = "vpsp_session"
const sessionTTL = 7 * 24 * time.Hour

// ---------- auth ----------

func (s *Server) cookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: sessionCookie, Value: value, Path: s.panel + "/", MaxAge: maxAge,
		HttpOnly: true, Secure: !s.App.Dev, SameSite: http.SameSiteStrictMode,
	}
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || !s.App.Store.SessionValid(c.Value, time.Now().Unix()) {
			writeErr(w, 401, "未登录")
			return
		}
		// Mutations need a custom header: browsers can't send it cross-site
		// without a CORS preflight, which we never allow.
		if r.Method != http.MethodGet && r.Header.Get("X-VPSP") != "1" {
			writeErr(w, 403, "forbidden")
			return
		}
		next(w, r)
	}
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	now := time.Now()
	if wait := s.limiter.Blocked(ip, now); wait > 0 {
		writeErr(w, 429, fmt.Sprintf("尝试次数太多，请 %d 分钟后再试", int(wait.Minutes())+1))
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if !s.App.CheckPassword(body.Password) {
		s.limiter.Fail(ip, now)
		s.App.Store.Audit("login_failed", "", ip)
		time.Sleep(500 * time.Millisecond)
		writeErr(w, 401, "密码不对")
		return
	}
	s.limiter.Reset(ip)
	token := app.RandomToken(32)
	if err := s.App.Store.CreateSession(token, now.Add(sessionTTL).Unix(), ip); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.App.Store.Audit("login", "", ip)
	http.SetCookie(w, s.cookie(token, int(sessionTTL.Seconds())))
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.App.Store.DeleteSession(c.Value)
	}
	http.SetCookie(w, s.cookie("", -1))
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"ok": true, "version": s.Version})
}

// ---------- overview ----------

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	a := s.App
	keys, err := a.Store.Keys()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var up, down int64
	active := 0
	for _, k := range keys {
		up += k.Up
		down += k.Down
		if k.Active() {
			active++
		}
	}
	loc := a.Loc()
	today := traffic.Day(now, loc)
	var todayUp, todayDown int64
	if days, err := a.Store.Daily(today, 0); err == nil && len(days) > 0 {
		todayUp, todayDown = days[0].Up, days[0].Down
	}
	online := a.Online()
	devices := map[string]bool{}
	for _, d := range online {
		devices[fmt.Sprint(d.KeyID, d.IP)] = true
	}
	meta := a.Cert.Meta()
	writeJSON(w, map[string]any{
		"system":       a.Sampler.Stats(),
		"core":         a.Core.Status(),
		"pool_bytes":   a.PoolBytes(),
		"pool_used":    a.PoolUsed(now),
		"month_up":     up,
		"month_down":   down,
		"today_up":     todayUp,
		"today_down":   todayDown,
		"period_start": traffic.PeriodStart(now, a.ResetDay(), loc).Unix(),
		"next_reset":   traffic.NextReset(now, a.ResetDay(), loc).Unix(),
		"keys_total":   len(keys),
		"keys_active":  active,
		"online":       len(devices),
		"cert": map[string]any{
			"mode": meta.Mode, "not_after": meta.NotAfter.Unix(), "error": meta.LastErr,
		},
		"version": s.Version,
	})
}

func (s *Server) traffic(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 366 {
		days = 30
	}
	keyID, _ := strconv.ParseInt(r.URL.Query().Get("key"), 10, 64)
	loc := s.App.Loc()
	now := time.Now().In(loc)
	start := now.AddDate(0, 0, -(days - 1))
	rows, err := s.App.Store.Daily(start.Format("2006-01-02"), keyID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	byDay := map[string]store.DayTraffic{}
	for _, d := range rows {
		byDay[d.Day] = d
	}
	out := make([]store.DayTraffic, 0, days)
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		d := byDay[day]
		d.Day = day
		out = append(out, d)
	}
	writeJSON(w, out)
}

func (s *Server) online(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.App.Online())
}

// ---------- keys ----------

type keyView struct {
	store.Key
	SubURL string `json:"sub_url"`
	Online int    `json:"online"`
}

func (s *Server) keyView(k store.Key, online map[int64]int) keyView {
	return keyView{Key: k, SubURL: s.App.SubURL(k), Online: online[k.ID]}
}

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.App.Store.Keys()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	online := map[int64]int{}
	for _, d := range s.App.Online() {
		online[d.KeyID]++
	}
	out := make([]keyView, 0, len(keys))
	for _, k := range keys {
		out = append(out, s.keyView(k, online))
	}
	writeJSON(w, out)
}

type keyBody struct {
	Name       *string `json:"name"`
	LimitBytes *int64  `json:"limit_bytes"`
	ExpireAt   *int64  `json:"expire_at"`
	Enabled    *bool   `json:"enabled"`
}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	var b keyBody
	if err := readJSON(r, &b); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	in := app.KeyInput{}
	if b.Name != nil {
		in.Name = *b.Name
	}
	if b.LimitBytes != nil {
		in.LimitBytes = max(*b.LimitBytes, 0)
	}
	if b.ExpireAt != nil {
		in.ExpireAt = max(*b.ExpireAt, 0)
	}
	k, err := s.App.CreateKey(in)
	if err != nil {
		storeErr(w, err)
		return
	}
	s.App.Store.Audit("key_create", k.Name, clientIP(r))
	writeJSON(w, s.keyView(k, nil))
}

func (s *Server) updateKey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, 400, "bad id")
		return
	}
	var b keyBody
	if err := readJSON(r, &b); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	k, err := s.App.UpdateKey(id, app.KeyPatch{Name: b.Name, LimitBytes: b.LimitBytes, ExpireAt: b.ExpireAt, Enabled: b.Enabled})
	if err != nil {
		storeErr(w, err)
		return
	}
	s.App.Store.Audit("key_update", k.Name, clientIP(r))
	writeJSON(w, s.keyView(k, nil))
}

func (s *Server) rotateKey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, 400, "bad id")
		return
	}
	k, err := s.App.RotateKey(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	s.App.Store.Audit("key_rotate", k.Name, clientIP(r))
	writeJSON(w, s.keyView(k, nil))
}

func (s *Server) deleteKey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, 400, "bad id")
		return
	}
	k, err := s.App.Store.Key(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if err := s.App.DeleteKey(id); err != nil {
		storeErr(w, err)
		return
	}
	s.App.Store.Audit("key_delete", k.Name, clientIP(r))
	writeJSON(w, map[string]bool{"ok": true})
}

// ---------- nodes ----------

type nodeView struct {
	store.Node
	Protocol string `json:"protocol"`
	Network  string `json:"network"`
}

var protocols = map[string]string{
	core.NodeReality: "VLESS + Reality + Vision",
	core.NodeHy2:     "Hysteria2",
	core.NodeTUIC:    "TUIC v5",
	core.NodeAnyTLS:  "AnyTLS",
	core.NodeVMessWS: "VMess + WebSocket",
}

func (s *Server) listNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.App.Store.Nodes()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	out := make([]nodeView, 0, len(nodes))
	for _, n := range nodes {
		netw := "TCP"
		if core.UDPNode(n.ID) {
			netw = "UDP"
		}
		out = append(out, nodeView{Node: n, Protocol: protocols[n.ID], Network: netw})
	}
	writeJSON(w, out)
}

func (s *Server) updateNode(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Enabled *bool   `json:"enabled"`
		Port    *int    `json:"port"`
		SNI     *string `json:"sni"`
	}
	if err := readJSON(r, &b); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	id := r.PathValue("id")
	if err := s.App.UpdateNode(id, app.NodePatch{Enabled: b.Enabled, Port: b.Port, SNI: b.SNI}); err != nil {
		storeErr(w, err)
		return
	}
	s.App.Store.Audit("node_update", id, clientIP(r))
	writeJSON(w, map[string]bool{"ok": true})
}

// ---------- settings ----------

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	a := s.App
	writeJSON(w, map[string]any{
		"host":        a.Host(),
		"label":       a.Label(),
		"pool_bytes":  a.PoolBytes(),
		"reset_day":   a.ResetDay(),
		"panel_url":   a.PanelURL(),
		"panel_port":  a.PanelPort(),
		"version":     s.Version,
		"auto_update": a.AutoUpdate(),
	})
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Label      *string `json:"label"`
		PoolBytes  *int64  `json:"pool_bytes"`
		ResetDay   *int    `json:"reset_day"`
		AutoUpdate *bool   `json:"auto_update"`
	}
	if err := readJSON(r, &b); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	st := s.App.Store
	if b.Label != nil {
		l := strings.TrimSpace(*b.Label)
		if len([]rune(l)) > 20 {
			writeErr(w, 400, "名称最多 20 个字")
			return
		}
		st.Set(app.SetLabel, l)
	}
	if b.PoolBytes != nil {
		st.SetInt(app.SetPoolBytes, max(*b.PoolBytes, 0))
	}
	if b.ResetDay != nil {
		if *b.ResetDay < 1 || *b.ResetDay > 28 {
			writeErr(w, 400, "清零日只能是 1-28")
			return
		}
		// Changing the day must not trigger an extra reset: mark the new
		// current period as already handled.
		st.SetInt(app.SetResetDay, int64(*b.ResetDay))
		st.Set(app.SetLastPeriod, traffic.PeriodID(time.Now(), *b.ResetDay, s.App.Loc()))
	}
	if b.AutoUpdate != nil {
		v := "1"
		if !*b.AutoUpdate {
			v = "0"
		}
		st.Set(app.SetAutoUpdate, v)
	}
	if err := s.App.Evaluate(time.Now()); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	st.Audit("settings_update", "", clientIP(r))
	s.getSettings(w, r)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := readJSON(r, &b); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if !s.App.CheckPassword(b.Old) {
		writeErr(w, 400, "当前密码不对")
		return
	}
	if err := s.App.SetPassword(b.New); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	s.App.Store.Audit("password_change", "", clientIP(r))
	http.SetCookie(w, s.cookie("", -1))
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) audit(w http.ResponseWriter, r *http.Request) {
	list, err := s.App.Store.AuditLog(200)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, list)
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	out, err := exec.Command("journalctl", "-u", "vpsp", "-n", "300", "--no-pager", "-o", "short-iso").CombinedOutput()
	if err != nil && len(out) == 0 {
		out = []byte("无法读取日志：" + err.Error())
	}
	writeJSON(w, map[string]string{"text": string(out)})
}

func (s *Server) restartCore(w http.ResponseWriter, r *http.Request) {
	if err := s.App.Core.Restart(); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.App.Store.Audit("core_restart", "", clientIP(r))
	writeJSON(w, s.App.Core.Status())
}

// ---------- subscription ----------

func (s *Server) subscription(w http.ResponseWriter, r *http.Request) {
	k, err := s.App.Store.KeyByToken(r.PathValue("token"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	p, err := s.App.SubParams(k)
	if err != nil {
		http.Error(w, "error", 500)
		return
	}
	if !k.Active() {
		p.Nodes = nil // keeps the profile loadable, but empty
	}
	if !p.SelectStack(r.URL.Query().Get("stack")) {
		http.Error(w, "invalid or unavailable address family", http.StatusBadRequest)
		return
	}
	format := sub.DetectFormat(r.URL.Query().Get("format"), r.UserAgent())
	body, ctype, ext, err := sub.Render(format, p)
	if err != nil {
		http.Error(w, "error", 500)
		return
	}
	total := k.LimitBytes
	if total == 0 && !k.PoolExempt {
		total = s.App.PoolBytes()
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Cache-Control", "no-store")
	h.Set("Subscription-Userinfo", sub.UserInfo(k.Up, k.Down, total, k.ExpireAt))
	h.Set("Profile-Update-Interval", "12")
	name := s.App.Label()
	if name == "" {
		name = "vpsp"
	}
	h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+urlPathEscape(name)+"."+ext)
	w.Write(body)
}

// ---------- update ----------

func (s *Server) updater(w http.ResponseWriter) *update.Manager {
	if s.Updater == nil {
		writeErr(w, 404, "不支持在线更新")
	}
	return s.Updater
}

func (s *Server) updateStatus(w http.ResponseWriter, r *http.Request) {
	if u := s.updater(w); u != nil {
		writeJSON(w, u.Status())
	}
}

func (s *Server) updateCheck(w http.ResponseWriter, r *http.Request) {
	if u := s.updater(w); u != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		writeJSON(w, u.Check(ctx))
	}
}

func (s *Server) updateApply(w http.ResponseWriter, r *http.Request) {
	u := s.updater(w)
	if u == nil {
		return
	}
	if ok, reason := u.Start(); !ok {
		writeErr(w, 400, reason)
		return
	}
	s.App.Store.Audit("update_start", u.Status().Updating, clientIP(r))
	writeJSON(w, u.Status())
}
