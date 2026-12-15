package web

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"vpsp/internal/app"
	"vpsp/internal/update"
)

const pw = "correct horse battery"

func setup(t *testing.T) (*httptest.Server, *app.App, *http.Client) {
	t.Helper()
	a, err := app.Open(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	if err := a.Initialize(app.InitOptions{Host: "127.0.0.1", Password: pw}); err != nil {
		t.Fatal(err)
	}
	if err := a.Cert.SelfSigned("test"); err != nil {
		t.Fatal(err)
	}
	a.Sampler = nil
	ui := fstest.MapFS{"index.html": {Data: []byte("<html>ui</html>")}}
	ts := httptest.NewServer(New(a, ui, "test").Handler())
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return ts, a, &http.Client{Jar: jar}
}

func do(t *testing.T, c *http.Client, method, url, body string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return res, string(b)
}

func TestRoutingAndAuth(t *testing.T) {
	ts, a, c := setup(t)
	p := ts.URL + "/" + a.PanelPath()

	if r, _ := do(t, c, "GET", ts.URL+"/", "", nil); r.StatusCode != 404 {
		t.Errorf("root: %d", r.StatusCode)
	}
	if r, body := do(t, c, "GET", p+"/", "", nil); r.StatusCode != 200 || !strings.Contains(body, "ui") {
		t.Errorf("index: %d %q", r.StatusCode, body)
	}
	if r, _ := do(t, c, "GET", p+"/api/keys", "", nil); r.StatusCode != 401 {
		t.Errorf("unauthenticated api: %d", r.StatusCode)
	}
	if r, _ := do(t, c, "GET", p+"/api/nope", "", nil); r.StatusCode != 404 && r.StatusCode != 401 {
		t.Errorf("unknown api: %d", r.StatusCode)
	}
	if r, _ := do(t, c, "POST", p+"/api/login", `{"password":"wrong"}`, nil); r.StatusCode != 401 {
		t.Errorf("bad login: %d", r.StatusCode)
	}
	if r, _ := do(t, c, "POST", p+"/api/login", `{"password":"`+pw+`"}`, nil); r.StatusCode != 200 {
		t.Fatalf("login: %d", r.StatusCode)
	}
	r, body := do(t, c, "GET", p+"/api/keys", "", nil)
	if r.StatusCode != 200 {
		t.Fatalf("keys: %d %s", r.StatusCode, body)
	}
	var keys []struct {
		ID     int64  `json:"id"`
		SubURL string `json:"sub_url"`
	}
	json.Unmarshal([]byte(body), &keys)
	if len(keys) != 1 {
		t.Fatalf("want default key, got %s", body)
	}
	// Mutations without the custom header are refused (CSRF guard).
	if r, _ := do(t, c, "POST", p+"/api/keys", `{"name":"x"}`, nil); r.StatusCode != 403 {
		t.Errorf("mutation without header: %d", r.StatusCode)
	}
	h := map[string]string{"X-VPSP": "1"}
	if r, body := do(t, c, "POST", p+"/api/keys", `{"name":"phone","limit_bytes":1073741824}`, h); r.StatusCode != 200 {
		t.Errorf("create key: %d %s", r.StatusCode, body)
	}
	if r, body := do(t, c, "PATCH", p+"/api/nodes/tuic", `{"enabled":false}`, h); r.StatusCode != 200 {
		t.Errorf("disable node: %d %s", r.StatusCode, body)
	}

	// Subscription: base64 by default, Clash by UA, unknown token 404.
	subURL := strings.Replace(keys[0].SubURL, a.BaseURL(), ts.URL, 1)
	r, body = do(t, http.DefaultClient, "GET", subURL, "", map[string]string{"User-Agent": "Shadowrocket/2070"})
	if r.StatusCode != 200 || r.Header.Get("Subscription-Userinfo") == "" {
		t.Fatalf("sub: %d %v", r.StatusCode, r.Header)
	}
	dec, _ := base64.StdEncoding.DecodeString(body)
	if strings.Count(string(dec), "://") != 4 { // tuic disabled
		t.Errorf("want 4 links, got %q", dec)
	}
	r, body = do(t, http.DefaultClient, "GET", subURL, "", map[string]string{"User-Agent": "clash-verge/2.0"})
	if !strings.Contains(r.Header.Get("Content-Type"), "yaml") || !strings.Contains(body, "proxy-groups") {
		t.Errorf("clash sub: %s", r.Header.Get("Content-Type"))
	}
	if r, _ := do(t, http.DefaultClient, "GET", ts.URL+"/"+a.SubPath()+"/nope", "", nil); r.StatusCode != 404 {
		t.Errorf("bad token: %d", r.StatusCode)
	}

	if r, _ := do(t, c, "POST", p+"/api/logout", "", h); r.StatusCode != 200 {
		t.Errorf("logout: %d", r.StatusCode)
	}
	if r, _ := do(t, c, "GET", p+"/api/keys", "", nil); r.StatusCode != 401 {
		t.Errorf("after logout: %d", r.StatusCode)
	}
}

func TestLoginRateLimit(t *testing.T) {
	ts, a, c := setup(t)
	url := ts.URL + "/" + a.PanelPath() + "/api/login"
	for i := 0; i < 5; i++ {
		do(t, c, "POST", url, `{"password":"wrong"}`, nil)
	}
	if r, _ := do(t, c, "POST", url, `{"password":"`+pw+`"}`, nil); r.StatusCode != 429 {
		t.Fatalf("6th attempt should be locked out even with the right password, got %d", r.StatusCode)
	}
}

func TestUpdateAPI(t *testing.T) {
	ts0, a, c := setup(t)
	ts0.Close()
	s := New(a, fstest.MapFS{"index.html": {Data: []byte("ui")}}, "dev")
	s.Updater = &update.Manager{Current: "dev", Auto: a.AutoUpdate}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	p := ts.URL + "/" + a.PanelPath()
	h := map[string]string{"X-VPSP": "1"}
	if r, _ := do(t, c, "POST", p+"/api/login", `{"password":"`+pw+`"}`, h); r.StatusCode != 200 {
		t.Fatalf("login: %d", r.StatusCode)
	}
	var st update.Status
	_, body := do(t, c, "GET", p+"/api/update", "", nil)
	if err := json.Unmarshal([]byte(body), &st); err != nil || st.CanApply || st.Reason == "" || !st.Auto {
		t.Fatalf("status: %s", body)
	}
	if r, body := do(t, c, "POST", p+"/api/update/apply", "", h); r.StatusCode != 400 {
		t.Fatalf("apply on dev build: %d %s", r.StatusCode, body)
	}
	if r, body := do(t, c, "PATCH", p+"/api/settings", `{"auto_update":false}`, h); r.StatusCode != 200 || !strings.Contains(body, `"auto_update":false`) {
		t.Fatalf("settings: %d %s", r.StatusCode, body)
	}
	if a.AutoUpdate() {
		t.Fatal("auto update should be off")
	}
}

func TestPhoneRefreshSameURL(t *testing.T) {
	ts, a, c := setup(t)
	k, err := a.Store.Key(1)
	if err != nil {
		t.Fatal(err)
	}
	link := strings.Replace(a.SubURL(k), a.BaseURL(), ts.URL, 1)
	t.Setenv("VPSP_IPV6", "off")
	h := map[string]string{"User-Agent": "Shadowrocket/2070"}
	res, old := do(t, c, "GET", link, "", h)
	meta := res.Header.Get("Subscription-Userinfo")
	t.Setenv("VPSP_IPV6", "2001:db8::17")
	for _, tc := range []struct {
		query string
		n     int
		// VMess encodes the address inside a second Base64 layer.
		literalV6 int
	}{
		{"", 10, 4}, {"?stack=dual", 10, 4}, {"?stack=ipv6", 5, 4}, {"?stack=ipv4", 5, 0},
	} {
		res, b := do(t, c, "GET", link+tc.query, "", h)
		raw, err := base64.StdEncoding.DecodeString(b)
		if err != nil || res.StatusCode != 200 || strings.Count(string(raw), "://") != tc.n ||
			strings.Count(string(raw), "[2001:db8::17]") != tc.literalV6 || res.Header.Get("Subscription-Userinfo") != meta {
			t.Fatalf("bad phone response for %q", tc.query)
		}
		if tc.query == "?stack=ipv4" && b != old {
			t.Fatal("IPv4 subscription changed")
		}
	}
	for _, ua := range []string{"Stash/2", "Clash/1", "SFI/1.14"} {
		res, b := do(t, c, "GET", link, "", map[string]string{"User-Agent": ua})
		if res.StatusCode != 200 || strings.Count(b, "2001:db8::17") != 5 || !strings.Contains(b, "VMess-WS-v6") {
			t.Fatalf("missing nodes for %s", ua)
		}
	}
	if res, _ := do(t, c, "GET", link+"?stack=invalid", "", h); res.StatusCode != 400 {
		t.Fatal("invalid family")
	}
	k.Enabled = false
	if err := a.Store.UpdateKey(k); err != nil {
		t.Fatal(err)
	}
	if _, b := do(t, c, "GET", link, "", h); b != "" {
		t.Fatal("disabled key has nodes")
	}
}
