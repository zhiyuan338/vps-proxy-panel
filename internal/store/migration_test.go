package store

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestImportedKey(t *testing.T) {
	s, err := Open(t.TempDir() + "/store.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	k, err := s.CreateKey(Key{Name: "import", Token: "first", UUID: "base", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO node_credentials VALUES(?,?)`, k.ID, `{"tuic":{"uuid":"alternate"}}`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO pool_exempt VALUES(?)`, k.ID); err != nil {
		t.Fatal(err)
	}
	k, err = s.KeyByToken(k.Token)
	if err != nil || !k.PoolExempt || k.ForNode("tuic").UUID != "alternate" || k.ForNode("reality").UUID != "base" {
		t.Fatal("import lookup")
	}
	b, _ := json.Marshal(k)
	if strings.Contains(string(b), "alternate") {
		t.Fatal("credential leaked")
	}
	k.Name = "renamed"
	if err = s.UpdateKey(k); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Key(k.ID); err != nil || got.ForNode("tuic").UUID != "alternate" {
		t.Fatal("rename lost credentials")
	}
	k.Token = "rotated"
	if err = s.UpdateKey(k); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Key(k.ID); err != nil || got.ForNode("tuic").UUID != "base" || !got.PoolExempt {
		t.Fatal("rotation")
	}
	if err = s.AddTraffic("2026-12-14", []Delta{{KeyID: k.ID, Up: 50}, {KeyID: 0, Down: 10}}, 1); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if i == 1 {
			if err = s.DeleteKey(k.ID); err != nil {
				t.Fatal(err)
			}
		}
		if n, err := s.PoolUsage("2026-12-01"); err != nil || n != 10 {
			t.Fatal("pool", n, err)
		}
	}
}
