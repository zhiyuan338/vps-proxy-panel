package core

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"

	"vpsp/internal/store"
)

// Node IDs, in the fixed order they appear in subscriptions.
const (
	NodeReality = "reality"
	NodeHy2     = "hy2"
	NodeTUIC    = "tuic"
	NodeAnyTLS  = "anytls"
	NodeVMessWS = "vmess"
)

var NodeOrder = []string{NodeReality, NodeHy2, NodeTUIC, NodeAnyTLS, NodeVMessWS}

var NodeNames = map[string]string{
	NodeReality: "Reality",
	NodeHy2:     "Hy2",
	NodeTUIC:    "TUIC",
	NodeAnyTLS:  "AnyTLS",
	NodeVMessWS: "VMess-WS",
}

// UDPNode reports whether the node listens on UDP instead of TCP.
func UDPNode(id string) bool { return id == NodeHy2 || id == NodeTUIC }

// NodeExtra holds protocol-specific settings stored in nodes.extra.
type NodeExtra struct {
	PrivateKey      string `json:"private_key,omitempty"` // reality
	PublicKey       string `json:"public_key,omitempty"`  // reality
	ShortID         string `json:"short_id,omitempty"`    // reality
	MaxEarlyData    int    `json:"max_early_data,omitempty"`
	EarlyDataHeader string `json:"early_data_header_name,omitempty"`
	LegacySNI       string `json:"legacy_sni,omitempty"`
	Path            string `json:"path,omitempty"` // vmess ws
}

func ParseExtra(n store.Node) NodeExtra {
	var e NodeExtra
	_ = json.Unmarshal([]byte(n.Extra), &e)
	return e
}

func (e NodeExtra) JSON() string {
	b, _ := json.Marshal(e)
	return string(b)
}

// RealityKeyPair returns a new x25519 key pair encoded the way sing-box expects.
func RealityKeyPair() (priv, pub string, err error) {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	enc := base64.RawURLEncoding
	return enc.EncodeToString(k.Bytes()), enc.EncodeToString(k.PublicKey().Bytes()), nil
}

func RandomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Input is everything needed to render the server-side sing-box config.
type Input struct {
	Nodes    []store.Node
	Keys     []store.Key
	CertPath string
	KeyPath  string
	LogLevel string
}

type obj = map[string]any

// BuildConfig renders the server sing-box config as JSON. Disabled nodes and
// inactive keys are left out; a node with no active key is left out too.
func BuildConfig(in Input) ([]byte, error) {
	var active []store.Key
	for _, k := range in.Keys {
		if k.Active() {
			active = append(active, k)
		}
	}
	tlsFiles := obj{"enabled": true, "certificate_path": in.CertPath, "key_path": in.KeyPath}
	withALPN := func(ex NodeExtra, alpn ...string) obj {
		t := obj{}
		for k, v := range tlsFiles {
			t[k] = v
		}
		if ex.LegacySNI != "" {
			t = obj{"enabled": true, "certificate_provider": obj{"type": "legacy_sni", "sni": ex.LegacySNI, "dir": filepath.Dir(in.CertPath)}}
		}
		if len(alpn) > 0 {
			t["alpn"] = alpn
		}
		return t
	}

	inbounds := []obj{}
	for _, n := range in.Nodes {
		if !n.Enabled || len(active) == 0 {
			continue
		}
		ex := ParseExtra(n)
		ib := obj{"tag": n.ID, "listen": "::", "listen_port": n.Port}
		users := []obj{}
		switch n.ID {
		case NodeReality:
			for _, key := range active {
				k := key.ForNode(n.ID)
				users = append(users, obj{"name": k.User(), "uuid": k.UUID, "flow": "xtls-rprx-vision"})
			}
			ib["type"] = "vless"
			ib["tls"] = obj{
				"enabled":     true,
				"server_name": n.SNI,
				"reality": obj{
					"enabled":     true,
					"handshake":   obj{"server": n.SNI, "server_port": 443},
					"private_key": ex.PrivateKey,
					"short_id":    []string{ex.ShortID},
				},
			}
		case NodeHy2:
			for _, key := range active {
				k := key.ForNode(n.ID)
				users = append(users, obj{"name": k.User(), "password": k.Password})
			}
			ib["type"] = "hysteria2"
			ib["tls"] = withALPN(ex, "h3")
		case NodeTUIC:
			for _, key := range active {
				k := key.ForNode(n.ID)
				users = append(users, obj{"name": k.User(), "uuid": k.UUID, "password": k.Password})
			}
			ib["type"] = "tuic"
			ib["congestion_control"] = "bbr"
			ib["tls"] = withALPN(ex, "h3")
		case NodeAnyTLS:
			for _, key := range active {
				k := key.ForNode(n.ID)
				users = append(users, obj{"name": k.User(), "password": k.Password})
			}
			ib["type"] = "anytls"
			ib["tls"] = withALPN(ex)
		case NodeVMessWS:
			for _, key := range active {
				k := key.ForNode(n.ID)
				users = append(users, obj{"name": k.User(), "uuid": k.UUID, "alterId": 0})
			}
			ib["type"] = "vmess"
			ws := obj{"type": "ws", "path": ex.Path}
			if ex.MaxEarlyData > 0 {
				ws["max_early_data"] = ex.MaxEarlyData
				ws["early_data_header_name"] = ex.EarlyDataHeader
			}
			ib["transport"] = ws
		default:
			return nil, fmt.Errorf("unknown node %q", n.ID)
		}
		ib["users"] = users
		inbounds = append(inbounds, ib)
	}

	level := in.LogLevel
	if level == "" {
		level = "warn"
	}
	cfg := obj{
		"log":       obj{"level": level, "timestamp": false},
		"inbounds":  inbounds,
		"outbounds": []obj{{"type": "direct", "tag": "direct"}},
		"route": obj{
			"rules": []obj{
				// Resolve domains first so the private-IP rule also catches names
				// like localhost: clients must never reach the server's own network.
				{"action": "resolve"},
				{"ip_is_private": true, "action": "reject"},
			},
			"final": "direct",
		},
	}
	return json.MarshalIndent(cfg, "", "  ")
}
