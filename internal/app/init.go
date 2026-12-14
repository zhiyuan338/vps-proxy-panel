package app

import (
	"errors"
	"math/rand/v2"
	"net"
	"strconv"

	"vpsp/internal/core"
	"vpsp/internal/store"
)

type InitOptions struct {
	Host       string
	Password   string
	PanelPort  int    // 0 = random
	Label      string // default "VPS"
	RealitySNI string // default "www.apple.com"
	PoolGB     int64  // 0 = no pool
}

// PortFree reports whether the port can be bound right now.
func PortFree(port int, udp bool) bool {
	addr := ":" + strconv.Itoa(port)
	if udp {
		c, err := net.ListenPacket("udp", addr)
		if err != nil {
			return false
		}
		c.Close()
		return true
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return false
	}
	l.Close()
	return true
}

func randomPort(used map[int]bool, udp bool) int {
	for range 500 {
		p := 10000 + rand.IntN(50000)
		if !used[p] && PortFree(p, udp) {
			used[p] = true
			return p
		}
	}
	return 0
}

// Initialize writes the first configuration. It refuses to run twice.
func (a *App) Initialize(o InitOptions) error {
	if a.Initialized() {
		return errors.New("already initialized")
	}
	if net.ParseIP(o.Host) == nil {
		return errors.New("host must be the server's public IP address")
	}
	if err := a.SetPassword(o.Password); err != nil {
		return err
	}
	used := map[int]bool{80: true, 443: true}
	if o.PanelPort == 0 {
		o.PanelPort = randomPort(used, false)
	}
	used[o.PanelPort] = true
	if o.Label == "" {
		o.Label = "VPS"
	}
	if o.RealitySNI == "" {
		o.RealitySNI = "www.apple.com"
	}
	set := map[string]string{
		SetHost:      o.Host,
		SetPanelPort: strconv.Itoa(o.PanelPort),
		SetPanelPath: RandomToken(9),
		SetSubPath:   RandomToken(9),
		SetLabel:     o.Label,
		SetPoolBytes: strconv.FormatInt(o.PoolGB<<30, 10),
		SetResetDay:  "1",
		SetTimezone:  "Asia/Shanghai",
	}
	for k, v := range set {
		if err := a.Store.Set(k, v); err != nil {
			return err
		}
	}
	priv, pub, err := core.RealityKeyPair()
	if err != nil {
		return err
	}
	for i, id := range core.NodeOrder {
		udp := core.UDPNode(id)
		port := randomPort(used, udp)
		if port == 0 {
			return errors.New("no free port found")
		}
		n := store.Node{ID: id, Name: core.NodeNames[id], Sort: i, Enabled: true, Port: port}
		switch id {
		case core.NodeReality:
			n.SNI = o.RealitySNI
			n.Extra = core.NodeExtra{PrivateKey: priv, PublicKey: pub, ShortID: core.RandomHex(4)}.JSON()
		case core.NodeVMessWS:
			n.Extra = core.NodeExtra{Path: "/" + core.RandomHex(6)}.JSON()
		default:
			n.Extra = "{}"
		}
		if err := a.Store.UpsertNode(n); err != nil {
			return err
		}
	}
	a.Cert.IP = o.Host
	token, id, pw := newCredentials()
	_, err = a.Store.CreateKey(store.Key{Name: "默认", Token: token, UUID: id, Password: pw, Enabled: true})
	return err
}
