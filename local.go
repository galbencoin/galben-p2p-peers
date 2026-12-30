package peers

import (
	"net/netip"

	ma "github.com/multiformats/go-multiaddr"
)

// LoopbackAddress permits only literal loopback TCP or QUIC endpoints.
// No DNS, relay, scoped, mapped IPv6 or additional protocol components.
func LoopbackAddress(a ma.Multiaddr) bool {
	p := a.Protocols()
	if len(p) < 2 || (p[0].Code != ma.P_IP4 && p[0].Code != ma.P_IP6) {
		return false
	}
	raw, err := a.ValueForProtocol(p[0].Code)
	ip, parseErr := netip.ParseAddr(raw)
	if err != nil || parseErr != nil || ip.Is4In6() || ip.Is4() != (p[0].Code == ma.P_IP4) || !ip.IsLoopback() {
		return false
	}
	if len(p) == 2 {
		return p[1].Code == ma.P_TCP
	}
	return len(p) == 3 && p[1].Code == ma.P_UDP && p[2].Code == ma.P_QUIC_V1
}

// LoopbackAddresses returns only the addresses accepted by LoopbackAddress.
func LoopbackAddresses(addrs []ma.Multiaddr) []ma.Multiaddr {
	var out []ma.Multiaddr
	for _, addr := range addrs {
		if LoopbackAddress(addr) {
			out = append(out, addr)
		}
	}
	return out
}
