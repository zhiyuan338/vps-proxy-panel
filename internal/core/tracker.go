package core

import (
	"context"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/bufio"
	N "github.com/sagernet/sing/common/network"
)

// Tracker counts traffic per sing-box user and keeps the list of open
// connections, so the panel can show usage and online devices. It outlives
// box instances: every rebuilt box gets the same tracker.
type Tracker struct {
	mu     sync.Mutex
	users  map[string]*userStat
	conns  map[uint64]*ConnInfo
	nextID uint64
}

type userStat struct {
	up, down atomic.Int64
}

// ConnInfo describes one open proxied connection.
type ConnInfo struct {
	User    string
	IP      string
	Inbound string
	Since   time.Time
}

func NewTracker() *Tracker {
	return &Tracker{users: map[string]*userStat{}, conns: map[uint64]*ConnInfo{}}
}

func (t *Tracker) open(m adapter.InboundContext) (*userStat, func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.users[m.User]
	if st == nil {
		st = &userStat{}
		t.users[m.User] = st
	}
	t.nextID++
	id := t.nextID
	ip := ""
	if m.Source.IsValid() {
		ip = m.Source.Addr.Unmap().String()
	}
	t.conns[id] = &ConnInfo{User: m.User, IP: ip, Inbound: m.Inbound, Since: time.Now()}
	var once sync.Once
	return st, func() {
		once.Do(func() {
			t.mu.Lock()
			delete(t.conns, id)
			t.mu.Unlock()
		})
	}
}

func (t *Tracker) RoutedConnection(ctx context.Context, conn net.Conn, m adapter.InboundContext, _ adapter.Rule, _ adapter.Outbound) net.Conn {
	if m.User == "" {
		return conn
	}
	st, done := t.open(m)
	return &trackedConn{
		ExtendedConn: bufio.NewInt64CounterConn(conn, []*atomic.Int64{&st.up}, []*atomic.Int64{&st.down}),
		done:         done,
	}
}

func (t *Tracker) RoutedPacketConnection(ctx context.Context, conn N.PacketConn, m adapter.InboundContext, _ adapter.Rule, _ adapter.Outbound) N.PacketConn {
	if m.User == "" {
		return conn
	}
	st, done := t.open(m)
	return &trackedPacketConn{
		PacketConn: bufio.NewInt64CounterPacketConn(conn, []*atomic.Int64{&st.up}, nil, []*atomic.Int64{&st.down}, nil),
		done:       done,
	}
}

func (t *Tracker) RoutedFlow(context.Context, adapter.InboundContext, adapter.Rule, adapter.Outbound) tun.FlowTracker {
	return nil // only used by tun inbounds, which the server never has
}

// UserTraffic is bytes moved by one user since the previous TakeTraffic call.
type UserTraffic struct {
	Up, Down int64
}

// TakeTraffic returns and clears the per-user counters.
func (t *Tracker) TakeTraffic() map[string]UserTraffic {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string]UserTraffic{}
	for name, st := range t.users {
		up, down := st.up.Swap(0), st.down.Swap(0)
		if up != 0 || down != 0 {
			out[name] = UserTraffic{Up: up, Down: down}
		}
	}
	return out
}

// Conns returns a snapshot of open connections, oldest first.
func (t *Tracker) Conns() []ConnInfo {
	t.mu.Lock()
	out := make([]ConnInfo, 0, len(t.conns))
	for _, c := range t.conns {
		out = append(out, *c)
	}
	t.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Since.Before(out[j].Since) })
	return out
}

type trackedConn struct {
	N.ExtendedConn
	done func()
}

func (c *trackedConn) Close() error {
	c.done()
	return c.ExtendedConn.Close()
}

func (c *trackedConn) Upstream() any           { return c.ExtendedConn }
func (c *trackedConn) ReaderReplaceable() bool { return true }
func (c *trackedConn) WriterReplaceable() bool { return true }

type trackedPacketConn struct {
	N.PacketConn
	done func()
}

func (c *trackedPacketConn) Close() error {
	c.done()
	return c.PacketConn.Close()
}

func (c *trackedPacketConn) Upstream() any           { return c.PacketConn }
func (c *trackedPacketConn) ReaderReplaceable() bool { return true }
func (c *trackedPacketConn) WriterReplaceable() bool { return true }

// Add records traffic for a user directly (tests and demo data).
func (t *Tracker) Add(user string, up, down int64) {
	t.mu.Lock()
	st := t.users[user]
	if st == nil {
		st = &userStat{}
		t.users[user] = st
	}
	t.mu.Unlock()
	st.up.Add(up)
	st.down.Add(down)
}
