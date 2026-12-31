package peers

import (
	"log/slog"

	"galben.org/node/internal/config"
	"galben.org/node/internal/p2p"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
)

// NewWithLogger creates a guard with an optional diagnostic logger.
func NewWithLogger(c config.P2P, logger *slog.Logger) *Guard {
	g := New(c)
	if logger != nil {
		g.logger = logger.With("component", "p2p")
	}
	return g
}

// discard receives the messages of a guard without a logger.
var discard = slog.New(slog.DiscardHandler)

// log returns the logger of the guard. It is never nil.
func (g *Guard) log() *slog.Logger {
	if g.logger == nil {
		return discard
	}
	return g.logger
}

// reject records why a connection is not accepted and returns false.
func (g *Guard) reject(c network.Conn, reason string) bool {
	if g.logger != nil {
		g.logger.Debug("[p2p-peers] Connection rejected", "peer_id", c.RemotePeer().String(), "direction", c.Stat().Direction.String(), "reason", reason)
	}
	return false
}

// limitReason names the limit that a new connection exceeds, in the order that
// InterceptUpgraded checks them.
func (g *Guard) limitReason(total, same, out int, inbound bool) string {
	switch {
	case total >= g.cfg.MaxPeers:
		return "peer_limit"
	case same >= g.cfg.MaxPeersPerIP:
		return "address_limit"
	case inbound:
		return "inbound_limit"
	case out >= g.cfg.MaxOutbound:
		return "outbound_limit"
	}
	return "subnet_limit"
}

// refuse records a request above the limits of its type.
func (g *Guard) refuse(id peer.ID, t byte) {
	g.log().Debug("[p2p-peers] Request limit reached", "peer_id", id.String(), "exchange", p2p.Lookup(t).Protocol)
}
