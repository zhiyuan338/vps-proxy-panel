package core

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"

	"vpsp/internal/store"
)

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func testInput(t *testing.T) Input {
	t.Helper()
	dir := t.TempDir()
	certPEM, keyPEM := selfSigned(t)
	cp, kp := filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
	os.WriteFile(cp, certPEM, 0o600)
	os.WriteFile(kp, keyPEM, 0o600)
	priv, pub, err := RealityKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	var nodes []store.Node
	for i, id := range NodeOrder {
		ex := NodeExtra{}
		sni := ""
		switch id {
		case NodeReality:
			ex = NodeExtra{PrivateKey: priv, PublicKey: pub, ShortID: RandomHex(4)}
			sni = "www.apple.com"
		case NodeVMessWS:
			ex = NodeExtra{Path: "/" + RandomHex(6)}
		}
		nodes = append(nodes, store.Node{ID: id, Name: NodeNames[id], Sort: i, Enabled: true, Port: freePort(t), SNI: sni, Extra: ex.JSON()})
	}
	keys := []store.Key{
		{ID: 1, Name: "a", UUID: "6f1c0e6a-3b1e-4a55-9a3b-1d7d0c0f5a11", Password: "pw-a", Enabled: true},
		{ID: 2, Name: "b", UUID: "0b6e4b3c-6c33-4d2c-8e8e-5b8d1f0e7c22", Password: "pw-b", Enabled: false},
	}
	return Input{Nodes: nodes, Keys: keys, CertPath: cp, KeyPath: kp}
}

func TestBuildConfigShape(t *testing.T) {
	in := testInput(t)
	in.Nodes[2].Enabled = false // tuic off
	cfg, err := BuildConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Inbounds []struct {
			Tag   string           `json:"tag"`
			Users []map[string]any `json:"users"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal(cfg, &parsed); err != nil {
		t.Fatal(err)
	}
	var tags []string
	for _, ib := range parsed.Inbounds {
		tags = append(tags, ib.Tag)
		if len(ib.Users) != 1 || ib.Users[0]["name"] != "k1" {
			t.Errorf("inbound %s: want only active user k1, got %v", ib.Tag, ib.Users)
		}
	}
	want := []string{"reality", "hy2", "anytls", "vmess"}
	if len(tags) != len(want) {
		t.Fatalf("tags = %v, want %v", tags, want)
	}
	for i := range want {
		if tags[i] != want[i] {
			t.Fatalf("tags = %v, want %v", tags, want)
		}
	}
}

func TestNoActiveKeysNoInbounds(t *testing.T) {
	in := testInput(t)
	in.Keys[0].Blocked = "limit"
	cfg, err := BuildConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(cfg); err != nil {
		t.Fatalf("empty config must still be valid: %v", err)
	}
}

func TestConfigStartsInSingBox(t *testing.T) {
	in := testInput(t)
	cfg, err := BuildConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(cfg); err != nil {
		t.Fatalf("check: %v\n%s", err, cfg)
	}
	c := New()
	defer c.Close()
	if err := c.Apply(cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}
	// Reality listens on TCP: a plain dial must succeed.
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", itoa(in.Nodes[0].Port)))
	if err != nil {
		t.Fatalf("reality port not listening: %v", err)
	}
	conn.Close()

	// A broken config must not take the server down.
	bad := []byte(`{"inbounds":[{"type":"nope"}]}`)
	if err := c.Apply(bad); err == nil {
		t.Fatal("expected error for bad config")
	}
	if !c.Status().Running {
		t.Fatal("previous config should be running again")
	}
}
