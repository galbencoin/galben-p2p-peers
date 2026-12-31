// Package peers decides which connections and requests are accepted from each
// peer.
package peers

import (
	"log/slog"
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

// fault is one penalty and the moment it was applied.
type fault struct {
	at     time.Time
	points int
}

// record holds the behavior of one peer: recent faults, end of the ban,
// requests in progress and rate limiters by message type.
type record struct {
	faults      []fault
	until, last time.Time
	active      map[byte]int
	rates       map[byte]*rate.Limiter
}

// Guard implements the connection gater of libp2p and the request limits. It
// is safe for concurrent use.
type Guard struct {
	mu          sync.Mutex
	cfg         config.P2P
	connections map[string]network.Conn
	records     map[peer.ID]*record
	start       time.Time
	logger      *slog.Logger
}

// New creates a guard with the configured limits.
func New(c config.P2P) *Guard {
	return &Guard{cfg: c, connections: map[string]network.Conn{}, records: map[peer.ID]*record{}, start: time.Now()}
}

// get returns the record of a peer, creating it if needed. The caller holds
// mu.
func (g *Guard) get(id peer.ID) *record {
	r := g.records[id]
	if r == nil {
		r = &record{active: map[byte]int{}, rates: map[byte]*rate.Limiter{}}
		g.records[id] = r
	}
	r.last = time.Now()
	return r
}

// Sweep removes the records of peers that have been inactive for an hour.
func (g *Guard) Sweep() {
	g.mu.Lock()
	defer g.mu.Unlock()
	before := len(g.records)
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
	if removed := before - len(g.records); removed != 0 {
		g.log().Debug("[p2p-peers] Inactive peer records removed", "removed", removed, "records", len(g.records))
	}
}

// Penalize adds points to a peer and reports whether to disconnect it. The
// points of the last ten minutes add up, and reaching 100 also starts a ban.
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
	g.log().Debug("[p2p-peers] Peer penalized", "peer_id", id.String(), "points", n, "total", sum)
	if sum >= 100 {
		r.until = now.Add(time.Hour)
		r.faults = nil
		g.log().Info("[p2p-peers] Peer banned", "peer_id", id.String(), "points", sum, "until", r.until.UTC())
	}
	return sum >= 50
}

// Begin decides whether a peer can start a request of type t. The caller must
// call the returned function at the end if the result is true.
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
	// The remaining requests are limited by concurrency instead of rate.
	default:
		maxActive := 8
		if t == p2p.MessageGetBlock {
			maxActive = 2
		}
		if r.active[t] >= maxActive {
			g.refuse(id, t)
			return nil, false
		}
		r.active[t]++
		return func() { g.mu.Lock(); r.active[t]--; g.mu.Unlock() }, true
	}
	if r.rates[t] == nil {
		r.rates[t] = rate.NewLimiter(rate.Limit(float64(count)/period.Seconds()), count)
	}
	ok := r.rates[t].Allow()
	if !ok {
		g.refuse(id, t)
	}
	return func() {}, ok
}

// InterceptPeerDial rejects banned peers before dialing them.
func (g *Guard) InterceptPeerDial(id peer.ID) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.records[id]
	ok := r == nil || !time.Now().Before(r.until)
	if !ok {
		g.log().Debug("[p2p-peers] Banned peer blocked", "peer_id", id.String(), "until", r.until.UTC())
	}
	return ok
}

// InterceptAddrDial also rejects external addresses in local-only mode.
func (g *Guard) InterceptAddrDial(id peer.ID, addr ma.Multiaddr) bool {
	return (!g.cfg.LocalOnly || LoopbackAddress(addr)) && g.InterceptPeerDial(id)
}

// InterceptAccept filters inbound connections before the handshake.
func (g *Guard) InterceptAccept(c network.ConnMultiaddrs) bool {
	return !g.cfg.LocalOnly || LoopbackAddress(c.LocalMultiaddr()) && LoopbackAddress(c.RemoteMultiaddr())
}

// InterceptSecured runs once the identity of the peer is known.
func (g *Guard) InterceptSecured(_ network.Direction, id peer.ID, c network.ConnMultiaddrs) bool {
	return g.InterceptAccept(c) && g.InterceptPeerDial(id)
}

// InterceptUpgraded applies the connection limits to an established
// connection and registers it if it is accepted.
func (g *Guard) InterceptUpgraded(c network.Conn) (bool, control.DisconnectReason) {
	if !g.InterceptAccept(c) {
		return g.reject(c, "external_address"), 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if r := g.records[c.RemotePeer()]; r != nil && time.Now().Before(r.until) {
		return g.reject(c, "banned"), 0
	}
	ip, e := manet.ToIP(c.RemoteMultiaddr())
	if e != nil {
		return g.reject(c, "unknown_address"), 0
	}
	// Outbound connections are spread over different subnets, so that a
	// single operator cannot surround the node.
	mask, limit := net.CIDRMask(48, 128), g.cfg.MaxOutboundPeersPerIPv6Subnet
	if ip.To4() != nil {
		mask, limit = net.CIDRMask(16, 32), g.cfg.MaxOutboundPeersPerIPv4Subnet
	}
	// Count outbound connections, those with the same address and those in
	// the same subnet.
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
	// The subnet limit gives way when the node has been running for a minute
	// and still has too few outbound connections.
	if n >= g.cfg.MaxPeers || same >= g.cfg.MaxPeersPerIP || inbound && n-out >= g.cfg.MaxInbound || !inbound && (out >= g.cfg.MaxOutbound || group >= limit && (out >= g.cfg.MinOutbound || time.Since(g.start) < time.Minute)) {
		return g.reject(c, g.limitReason(n, same, out, inbound)), 0
	}
	g.connections[c.ID()] = c
	if g.logger != nil {
		g.logger.Debug("[p2p-peers] Connection accepted", "peer_id", c.RemotePeer().String(), "direction", c.Stat().Direction.String(), "connections", n+1, "max_peers", g.cfg.MaxPeers)
	}
	return true, 0
}

// Remove forgets a closed connection.
func (g *Guard) Remove(c network.Conn) { g.mu.Lock(); delete(g.connections, c.ID()); g.mu.Unlock() }
