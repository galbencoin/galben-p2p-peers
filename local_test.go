// Loopback filter of the local-only mode.

package peers

import (
	"testing"

	"galben.org/node/internal/config"
	"github.com/libp2p/go-libp2p/core/network"
	ma "github.com/multiformats/go-multiaddr"
)

type endpoints struct {
	local, remote ma.Multiaddr
}

func (e endpoints) LocalMultiaddr() ma.Multiaddr  { return e.local }
func (e endpoints) RemoteMultiaddr() ma.Multiaddr { return e.remote }

type blockedConn struct {
	network.Conn
	endpoints
}

func (c blockedConn) LocalMultiaddr() ma.Multiaddr  { return c.local }
func (c blockedConn) RemoteMultiaddr() ma.Multiaddr { return c.remote }

func TestLoopbackGate(t *testing.T) {
	guard := New(config.P2P{LocalOnly: true})
	normal := New(config.P2P{})
	local := ma.StringCast("/ip4/127.0.0.1/tcp/28444")
	for _, tc := range []struct {
		addr    string
		allowed bool
	}{
		{"/ip4/127.0.0.1/tcp/28444", true},
		{"/ip4/127.0.0.2/udp/28444/quic-v1", true},
		{"/ip6/::1/tcp/28444", true},
		{"/ip6/::1/udp/28444/quic-v1", true},
		{"/ip4/0.0.0.0/tcp/28444", false},
		{"/ip6/::/tcp/28444", false},
		{"/ip6/::ffff:127.0.0.1/tcp/28444", false},
		{"/ip4/10.0.0.1/tcp/28444", false},
		{"/ip4/192.0.2.1/udp/28444/quic-v1", false},
		{"/ip6/2001:db8::1/tcp/28444", false},
		{"/dns4/localhost/tcp/28444", false},
		{"/dnsaddr/example.invalid", false},
		{"/ip4/127.0.0.1/tcp/28444/p2p-circuit", false},
		{"/ip4/127.0.0.1/udp/28444/quic-v1/p2p-circuit", false},
		{"/ip4/127.0.0.1/udp/28444", false},
	} {
		a := ma.StringCast(tc.addr)
		e := endpoints{local, a}
		if LoopbackAddress(a) != tc.allowed || guard.InterceptAddrDial("peer", a) != tc.allowed ||
			guard.InterceptAccept(e) != tc.allowed || guard.InterceptSecured(network.DirInbound, "peer", e) != tc.allowed ||
			guard.InterceptSecured(network.DirOutbound, "peer", e) != tc.allowed || !normal.InterceptAddrDial("peer", a) || !normal.InterceptAccept(e) {
			t.Fatal(tc)
		}
		if !tc.allowed {
			if ok, _ := guard.InterceptUpgraded(blockedConn{endpoints: e}); ok {
				t.Fatal("upgraded external connection", tc)
			}
		}
	}
	if guard.InterceptAccept(endpoints{ma.StringCast("/ip4/0.0.0.0/tcp/28444"), local}) {
		t.Fatal("wildcard accepted")
	}
}

func TestLoopbackAddresses(t *testing.T) {
	var addrs []ma.Multiaddr
	for _, s := range []string{"/ip4/10.0.0.1/tcp/1", "/ip4/127.0.0.1/tcp/1", "/dns4/localhost/tcp/1", "/ip6/::1/udp/1/quic-v1"} {
		addrs = append(addrs, ma.StringCast(s))
	}
	got := LoopbackAddresses(addrs)
	if len(got) != 2 || !got[0].Equal(addrs[1]) || !got[1].Equal(addrs[3]) {
		t.Fatal(got)
	}
	if got = LoopbackAddresses(addrs[:1]); len(got) != 0 {
		t.Fatal(got)
	}
}
