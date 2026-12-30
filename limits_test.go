// Connection limits by total, address and subnet.

package peers

import (
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"galben.org/node/internal/config"
	"galben.org/node/internal/p2p"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

type trackedConn struct {
	network.Conn
	key    string
	addr   ma.Multiaddr
	dir    network.Direction
	closed bool
}

func (c *trackedConn) ID() string                    { return c.key }
func (c *trackedConn) RemotePeer() peer.ID           { return peer.ID(c.key) }
func (c *trackedConn) RemoteMultiaddr() ma.Multiaddr { return c.addr }
func (c *trackedConn) IsClosed() bool                { return c.closed }
func (c *trackedConn) Stat() network.ConnStats {
	var st network.ConnStats
	st.Direction = c.dir
	return st
}

func connection(key, addr string, dir network.Direction) *trackedConn {
	return &trackedConn{key: key, addr: ma.StringCast(addr + "/tcp/1234"), dir: dir}
}

func limits() config.P2P {
	return config.P2P{MaxPeers: 6, MaxInbound: 3, MaxOutbound: 4, MinOutbound: 2, MaxPeersPerIP: 2, MaxOutboundPeersPerIPv4Subnet: 1, MaxOutboundPeersPerIPv6Subnet: 1}
}

func checkAdmission(t *testing.T, g *Guard, c *trackedConn, want bool) {
	t.Helper()
	if ok, _ := g.InterceptUpgraded(c); ok != want {
		t.Fatalf("%s: admission = %t, want %t", c.key, ok, want)
	}
}

func TestConnectionLimits(t *testing.T) {
	in, out := network.DirInbound, network.DirOutbound
	for _, tc := range []struct {
		name          string
		set           func(*config.P2P)
		first, second network.Direction
		addr          string
	}{
		{"total", func(c *config.P2P) { c.MaxPeers = 1 }, in, out, "/ip4/10.2.0.1"},
		{"inbound", func(c *config.P2P) { c.MaxInbound = 1 }, in, in, "/ip4/10.2.0.1"},
		{"outbound", func(c *config.P2P) { c.MaxOutbound = 1 }, out, out, "/ip4/10.2.0.1"},
		{"same IP", func(c *config.P2P) { c.MaxPeersPerIP = 1 }, in, out, "/ip4/10.1.0.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := limits()
			tc.set(&cfg)
			g := New(cfg)
			a := connection("a", "/ip4/10.1.0.1", tc.first)
			b := connection("b", tc.addr, tc.second)
			checkAdmission(t, g, a, true)
			checkAdmission(t, g, b, false)
			if len(g.connections) != 1 {
				t.Fatal("rejected connection retained")
			}
			g.Remove(a)
			g.Remove(a)
			checkAdmission(t, g, b, true)
			b.closed = true
			checkAdmission(t, g, a, true)
			if len(g.connections) != 1 {
				t.Fatal("closed connection retained")
			}
		})
	}
	cfg := limits()
	cfg.MaxInbound = 0
	g := New(cfg)
	checkAdmission(t, g, connection("in", "/ip4/10.1.0.1", in), false)
	checkAdmission(t, g, connection("out", "/ip4/10.1.0.1", out), true)
}

func TestSubnetGracePeriod(t *testing.T) {
	for _, prefix := range []string{"/ip4/10.1.", "/ip6/2001:db8:1:"} {
		synctest.Test(t, func(t *testing.T) {
			g := New(limits())
			makeConn := func(i int) *trackedConn {
				suffix := fmt.Sprintf("%d.1", i)
				if prefix[3] == '6' {
					suffix = fmt.Sprintf("%d::1", i)
				}
				return connection(suffix, prefix+suffix, network.DirOutbound)
			}
			a, b, c := makeConn(1), makeConn(2), makeConn(3)
			checkAdmission(t, g, a, true)
			time.Sleep(time.Minute - time.Nanosecond)
			checkAdmission(t, g, b, false)
			time.Sleep(time.Nanosecond)
			checkAdmission(t, g, b, true)
			checkAdmission(t, g, c, false)
			g.Remove(a)
			checkAdmission(t, g, c, true)
		})
	}
}

func TestSubnetBoundaries(t *testing.T) {
	out := network.DirOutbound
	for _, tc := range []struct {
		name, first, same, other string
	}{
		{"IPv4", "/ip4/10.1.0.1", "/ip4/10.1.128.1", "/ip4/10.0.0.1"},
		{"IPv6", "/ip6/2001:db8:1::1", "/ip6/2001:db8:1:8000::1", "/ip6/2001:db8::1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := New(limits())
			checkAdmission(t, g, connection("first", tc.first, out), true)
			checkAdmission(t, g, connection("same", tc.same, out), false)
			checkAdmission(t, g, connection("other", tc.other, out), true)
		})
	}
	cfg := limits()
	cfg.MaxOutboundPeersPerIPv4Subnet = 2
	g := New(cfg)
	// Each family has its own limit and does not count toward the other one.
	for i, tc := range []struct {
		addr string
		want bool
	}{
		{"/ip4/10.1.0.1", true}, {"/ip4/10.1.0.2", true}, {"/ip4/10.1.0.3", false},
		{"/ip6/2001:db8:1::1", true}, {"/ip6/2001:db8:1::2", false},
	} {
		checkAdmission(t, g, connection(fmt.Sprint(i), tc.addr, out), tc.want)
	}
}

func TestMixedConnectionCount(t *testing.T) {
	in, out := network.DirInbound, network.DirOutbound
	cfg := limits()
	cfg.MaxInbound = 2
	g := New(cfg)
	checkAdmission(t, g, connection("out 1", "/ip4/10.1.0.1", out), true)
	checkAdmission(t, g, connection("out 2", "/ip4/10.2.0.1", out), true)
	checkAdmission(t, g, connection("in 1", "/ip4/10.3.0.1", in), true)
	checkAdmission(t, g, connection("in 2", "/ip4/10.4.0.1", in), true)
	checkAdmission(t, g, connection("in 3", "/ip4/10.5.0.1", in), false)

	// Stale entries must not hide open connections from the count.
	cfg = limits()
	cfg.MaxInbound, cfg.MaxPeers = 5, 9
	g = New(cfg)
	var closing []*trackedConn
	for i := range 5 {
		c := connection(fmt.Sprint(i), fmt.Sprintf("/ip4/10.0.0.%d", i+1), in)
		checkAdmission(t, g, c, true)
		if i < 2 {
			closing = append(closing, c)
		}
	}
	for _, c := range closing {
		c.closed = true
	}
	checkAdmission(t, g, connection("6", "/ip4/10.0.1.1", in), true)
	if len(g.connections) != 4 {
		t.Fatal("closed connections retained", len(g.connections))
	}
	checkAdmission(t, g, connection("7", "/ip4/10.0.1.2", in), true)
	checkAdmission(t, g, connection("8", "/ip4/10.0.1.3", in), false)
}

func TestRejectedConnections(t *testing.T) {
	g := New(limits())
	c := connection("banned", "/ip4/10.1.0.1", network.DirInbound)
	g.Penalize(c.RemotePeer(), 100)
	checkAdmission(t, g, c, false)
	checkAdmission(t, g, connection("other", "/ip4/10.1.0.1", network.DirInbound), true)
	checkAdmission(t, g, connection("name", "/dns4/example.invalid", network.DirInbound), false)
}

func TestConcurrentAdmission(t *testing.T) {
	g := New(limits())
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Go(func() {
			g.InterceptUpgraded(connection(fmt.Sprint(i), fmt.Sprintf("/ip4/10.0.0.%d", i+1), network.DirInbound))
		})
	}
	wg.Wait()
	if len(g.connections) != 3 {
		t.Fatal("inbound limit not enforced")
	}
}

func TestSweepRetainsActiveRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := New(limits())
		begin := func(kind byte) func() {
			end, ok := g.Begin("a", kind)
			if !ok {
				t.Fatal("unexpected rejection", kind)
			}
			return end
		}
		a, b := begin(p2p.MessageGetBlock), begin(p2p.MessageGetBlock)
		page := begin(p2p.MessageGetBlockTxs)
		time.Sleep(time.Hour + time.Second)
		g.Penalize("b", 100)
		g.Sweep()
		if _, ok := g.Begin("a", p2p.MessageGetBlock); ok {
			t.Fatal("lost active downloads")
		}
		a()
		c := begin(p2p.MessageGetBlock)
		b()
		c()
		if g.InterceptPeerDial("b") {
			t.Fatal("ban removed")
		}
		time.Sleep(time.Hour + time.Second)
		g.Sweep()
		if g.records["a"] == nil || g.records["b"] != nil {
			t.Fatal("wrong expiry")
		}
		page()
		g.Sweep()
		if len(g.records) != 0 {
			t.Fatal("idle record retained")
		}
	})
}

func TestSweepRetainsRecentFaults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := New(limits())
		g.Penalize("a", 40)
		for range 6 {
			g.Begin("a", p2p.MessageStatus)
		}
		g.Sweep()
		if _, ok := g.Begin("a", p2p.MessageStatus); ok {
			t.Fatal("request budget reset")
		}
		if !g.Penalize("a", 10) {
			t.Fatal("fault points lost")
		}
	})
}

func TestRequestBudgets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := New(limits())
		for _, tc := range []struct {
			kind   byte
			count  int
			refill time.Duration
		}{
			{p2p.MessageStatus, 6, 10 * time.Second}, {p2p.MessageGetHeaders, 30, 2 * time.Second},
			{p2p.MessageGetTx, 100, 10 * time.Millisecond}, {p2p.MessageGetMempool, 10, 100 * time.Millisecond},
		} {
			for i := range tc.count + 1 {
				if _, ok := g.Begin("a", tc.kind); ok != (i < tc.count) {
					t.Fatal(tc.kind, i)
				}
			}
			if _, ok := g.Begin("other", tc.kind); !ok {
				t.Fatal("shared rate")
			}
			time.Sleep(tc.refill)
			if _, ok := g.Begin("a", tc.kind); !ok {
				t.Fatal("no refill", tc.kind)
			}
		}
		var ends []func()
		for _, kind := range []byte{p2p.MessageGetCompactBlock, p2p.MessageGetBlockTxs} {
			for range 8 {
				end, ok := g.Begin("a", kind)
				if !ok {
					t.Fatal("shared slot")
				}
				ends = append(ends, end)
			}
			if _, ok := g.Begin("a", kind); ok {
				t.Fatal("ninth request admitted")
			}
		}
		var wg sync.WaitGroup
		for _, end := range ends {
			wg.Go(end)
		}
		wg.Wait()
		for _, n := range g.records["a"].active {
			if n != 0 {
				t.Fatal("leaked slot")
			}
		}
		g.Penalize("a", 40)
		time.Sleep(10 * time.Minute)
		if g.Penalize("a", 10) {
			t.Fatal("expired points counted")
		}
	})
}
