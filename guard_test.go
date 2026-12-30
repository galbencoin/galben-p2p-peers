// Request limits, penalties and expiry of a ban.

package peers

import (
	"galben.org/node/internal/config"
	"galben.org/node/internal/p2p"
	"testing"
	"time"
)

func TestLimitsAndExpiry(t *testing.T) {
	g := New(config.P2P{})
	for range 6 {
		if _, ok := g.Begin("a", p2p.MessageStatus); !ok {
			t.Fatal("early throttle")
		}
	}
	if _, ok := g.Begin("a", p2p.MessageStatus); ok {
		t.Fatal("unlimited status")
	}
	if g.Penalize("a", 10) || !g.Penalize("a", 40) || !g.InterceptPeerDial("a") {
		t.Fatal("disconnect threshold")
	}
	if !g.Penalize("a", 50) || g.InterceptPeerDial("a") || !g.InterceptPeerDial("b") {
		t.Fatal("ban scope")
	}
	g.records["a"].until = time.Now().Add(-1)
	if !g.InterceptPeerDial("a") {
		t.Fatal("permanent ban")
	}
}
