package core

import (
	"crypto/tls"
	"os"
	"path/filepath"
	"testing"

	"vpsp/internal/cert"
)

func TestLegacySNI(t *testing.T) {
	in := testInput(t)
	dir := filepath.Dir(in.CertPath)
	oldCert, oldKey := selfSigned(t)
	if err := os.WriteFile(filepath.Join(dir, "legacy.pem"), oldCert, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "legacy.key"), oldKey, 0600); err != nil {
		t.Fatal(err)
	}
	current := &cert.Manager{Dir: dir, IP: "127.0.0.1"}
	if err := current.SelfSigned("test"); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		in.Nodes[i].Extra = NodeExtra{LegacySNI: "old.example"}.JSON()
	}
	c := New()
	c.CurrentCert = current
	defer c.Close()
	cfg, err := BuildConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	check := func(sni string, want []byte) {
		t.Helper()
		conn, err := tls.Dial("tcp", "127.0.0.1:"+itoa(in.Nodes[3].Port), &tls.Config{ServerName: sni, InsecureSkipVerify: true})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if string(conn.ConnectionState().PeerCertificates[0].Raw) != string(want) {
			t.Fatal("wrong leaf certificate")
		}
	}
	old, err := tls.X509KeyPair(oldCert, oldKey)
	if err != nil {
		t.Fatal(err)
	}
	check("old.example", old.Certificate[0])
	for range 2 {
		live, _ := current.GetCertificate(nil)
		check("127.0.0.1", live.Certificate[0])
		if err = current.SelfSigned("renew"); err != nil {
			t.Fatal(err)
		}
	}
}
