// Package web serves the panel (static UI + JSON API) and subscriptions on
// one HTTPS port. Everything outside the two random path prefixes is 404.
package web

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"vpsp/internal/app"
	"vpsp/internal/store"
	"vpsp/internal/update"
)

type Server struct {
	App     *app.App
	UI      fs.FS // built frontend (index.html + assets)
	Version string
	Updater *update.Manager // nil disables the update API

	panel   string // "/<panel_path>"
	sub     string // "/<sub_path>"
	limiter *limiter
}

func New(a *app.App, ui fs.FS, version string) *Server {
	return &Server{
		App: a, UI: ui, Version: version,
		panel:   "/" + a.PanelPath(),
		sub:     "/" + a.SubPath(),
		limiter: newLimiter(5, 10*time.Minute),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	p := s.panel
	api := func(method, path string, h http.HandlerFunc) {
		mux.HandleFunc(method+" "+p+"/api"+path, s.auth(h))
	}
	mux.HandleFunc("POST "+p+"/api/login", s.login)
	mux.HandleFunc("POST "+p+"/api/logout", s.logout)
	api("GET", "/me", s.me)
	api("GET", "/overview", s.overview)
	api("GET", "/traffic", s.traffic)
	api("GET", "/online", s.online)
	api("GET", "/keys", s.listKeys)
	api("POST", "/keys", s.createKey)
	api("PATCH", "/keys/{id}", s.updateKey)
	api("POST", "/keys/{id}/rotate", s.rotateKey)
	api("DELETE", "/keys/{id}", s.deleteKey)
	api("GET", "/nodes", s.listNodes)
	api("PATCH", "/nodes/{id}", s.updateNode)
	api("GET", "/settings", s.getSettings)
	api("PATCH", "/settings", s.updateSettings)
	api("POST", "/password", s.changePassword)
	api("GET", "/audit", s.audit)
	api("GET", "/logs", s.logs)
	api("POST", "/core/restart", s.restartCore)
	api("GET", "/update", s.updateStatus)
	api("POST", "/update/check", s.updateCheck)
	api("POST", "/update/apply", s.updateApply)

	mux.HandleFunc("GET "+p, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, p+"/", http.StatusFound)
	})
	mux.Handle("GET "+p+"/", http.StripPrefix(p, s.static()))
	mux.HandleFunc("GET "+s.sub+"/{token}", s.subscription)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) static() http.Handler {
	files := http.FileServerFS(s.UI)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeErr(w, 404, "not found")
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "" {
			b, err := fs.ReadFile(s.UI, "index.html")
			if err != nil {
				http.Error(w, "frontend not built: run `make web`", 500)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'")
			w.Write(b)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		files.ServeHTTP(w, r)
	})
}

// ListenAndServe serves HTTPS (or plain HTTP in dev) until ctx ends.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          log.New(discard{}, "", 0), // TLS handshake noise from scanners
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	var err error
	if s.App.Dev {
		err = srv.ListenAndServe()
	} else {
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: s.App.Cert.GetCertificate}
		err = srv.ListenAndServeTLS("", "")
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// ---------- helpers ----------

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<16))
	if err := dec.Decode(v); err != nil {
		return errors.New("请求格式不对")
	}
	return nil
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func storeErr(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "不存在")
		return
	}
	writeErr(w, 400, err.Error())
}

// ---------- login rate limiting ----------

type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	fails  map[string][]time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, fails: map[string][]time.Time{}}
}

func (l *limiter) prune(ip string, now time.Time) []time.Time {
	var keep []time.Time
	for _, t := range l.fails[ip] {
		if now.Sub(t) < l.window {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(l.fails, ip)
	} else {
		l.fails[ip] = keep
	}
	return keep
}

// Blocked returns how long the IP must wait, or 0.
func (l *limiter) Blocked(ip string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.prune(ip, now)
	if len(f) < l.max {
		return 0
	}
	return l.window - now.Sub(f[0])
}

func (l *limiter) Fail(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(ip, now)
	l.fails[ip] = append(l.fails[ip], now)
	if len(l.fails) > 10000 { // bound memory under a distributed scan
		for k := range l.fails {
			delete(l.fails, k)
			break
		}
	}
}

func (l *limiter) Reset(ip string) {
	l.mu.Lock()
	delete(l.fails, ip)
	l.mu.Unlock()
}
