package peers

import (
	"net"
	"sync"
	"time"

	"galben.org/node/internal/config"
	"galben.org/node/internal/p2p"
	"github.com/libp2p/go-libp2p/core/control"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
	manet "github.com/multiformats/go-multiaddr/net"
	"golang.org/x/time/rate"
)

type fault struct {
	at     time.Time
	points int
}
type record struct {
	faults      []fault
	until, last time.Time
	active      map[byte]int
	rates       map[byte]*rate.Limiter
}
type Guard struct {
	mu          sync.Mutex
	cfg         config.P2P
	connections map[string]network.Conn
	records     map[peer.ID]*record
	start       time.Time
}

func New(c config.P2P) *Guard {
	return &Guard{cfg: c, connections: map[string]network.Conn{}, records: map[peer.ID]*record{}, start: time.Now()}
}
func (g *Guard) get(id peer.ID) *record {
	r := g.records[id]
	if r == nil {
		r = &record{active: map[byte]int{}, rates: map[byte]*rate.Limiter{}}
		g.records[id] = r
	}
	r.last = time.Now()
	return r
}
func (g *Guard) Sweep() {
	g.mu.Lock()
	defer g.mu.Unlock()
records:
	for id, r := range g.records {
		if time.Since(r.last) > time.Hour && time.Now().After(r.until) {
			for _, n := range r.active {
				if n > 0 {
					continue records
				}
			}
			delete(g.records, id)
		}
	}
}
func (g *Guard) Penalize(id peer.ID, n int) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.get(id)
	now := time.Now()
	sum := 0
	for len(r.faults) > 0 && now.Sub(r.faults[0].at) >= 10*time.Minute {
		r.faults = r.faults[1:]
	}
	r.faults = append(r.faults, fault{now, n})
	for _, f := range r.faults {
		sum += f.points
	}
	if sum >= 100 {
		r.until = now.Add(time.Hour)
		r.faults = nil
	}
	return sum >= 50
}
func (g *Guard) Begin(id peer.ID, t byte) (func(), bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.get(id)
	var count int
	period := time.Minute
	switch t {
	case p2p.MessageStatus:
		count = 6
	case p2p.MessageGetHeaders:
		count = 30
	case p2p.MessageGetTx:
		count = 100
		period = time.Second
	case p2p.MessageGetMempool:
		count = 10
		period = time.Second
	default:
		maxActive := 8
		if t == p2p.MessageGetBlock {
			maxActive = 2
		}
		if r.active[t] >= maxActive {
			return nil, false
		}
		r.active[t]++
		return func() { g.mu.Lock(); r.active[t]--; g.mu.Unlock() }, true
	}
	if r.rates[t] == nil {
		r.rates[t] = rate.NewLimiter(rate.Limit(float64(count)/period.Seconds()), count)
	}
	return func() {}, r.rates[t].Allow()
}
func (g *Guard) InterceptPeerDial(id peer.ID) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.records[id]
	return r == nil || !time.Now().Before(r.until)
}
func (g *Guard) InterceptAddrDial(id peer.ID, addr ma.Multiaddr) bool {
	return (!g.cfg.LocalOnly || LoopbackAddress(addr)) && g.InterceptPeerDial(id)
}
func (g *Guard) InterceptAccept(c network.ConnMultiaddrs) bool {
	return !g.cfg.LocalOnly || LoopbackAddress(c.LocalMultiaddr()) && LoopbackAddress(c.RemoteMultiaddr())
}
func (g *Guard) InterceptSecured(_ network.Direction, id peer.ID, c network.ConnMultiaddrs) bool {
	return g.InterceptAccept(c) && g.InterceptPeerDial(id)
}
func (g *Guard) InterceptUpgraded(c network.Conn) (bool, control.DisconnectReason) {
	if !g.InterceptAccept(c) {
		return false, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if r := g.records[c.RemotePeer()]; r != nil && time.Now().Before(r.until) {
		return false, 0
	}
	ip, e := manet.ToIP(c.RemoteMultiaddr())
	if e != nil {
		return false, 0
	}
	mask, limit := net.CIDRMask(48, 128), g.cfg.MaxOutboundPeersPerIPv6Subnet
	if ip.To4() != nil {
		mask, limit = net.CIDRMask(16, 32), g.cfg.MaxOutboundPeersPerIPv4Subnet
	}
	out, same, group := 0, 0, 0
	for key, other := range g.connections {
		if other.IsClosed() {
			delete(g.connections, key)
			continue
		}
		a, _ := manet.ToIP(other.RemoteMultiaddr())
		if ip.Equal(a) {
			same++
		}
		if other.Stat().Direction == network.DirOutbound {
			out++
			if a.Mask(mask).Equal(ip.Mask(mask)) {
				group++
			}
		}
	}
	n := len(g.connections)
	inbound := c.Stat().Direction == network.DirInbound
	if n >= g.cfg.MaxPeers || same >= g.cfg.MaxPeersPerIP || inbound && n-out >= g.cfg.MaxInbound || !inbound && (out >= g.cfg.MaxOutbound || group >= limit && (out >= g.cfg.MinOutbound || time.Since(g.start) < time.Minute)) {
		return false, 0
	}
	g.connections[c.ID()] = c
	return true, 0
}
func (g *Guard) Remove(c network.Conn) { g.mu.Lock(); delete(g.connections, c.ID()); g.mu.Unlock() }
