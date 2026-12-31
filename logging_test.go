// Messages identify a peer by its public identity, never by its address.

package peers

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"galben.org/node/internal/p2p"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestGuardLogging(t *testing.T) {
	var logs bytes.Buffer
	cfg := limits()
	cfg.MaxPeers = 1
	g := NewWithLogger(cfg, slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	checkAdmission(t, g, connection("a", "/ip4/10.1.0.1", network.DirInbound), true)
	checkAdmission(t, g, connection("b", "/ip4/10.2.0.1", network.DirInbound), false)
	for range 7 {
		g.Begin("a", p2p.MessageStatus)
	}
	g.Penalize("a", 100)
	g.InterceptPeerDial("a")
	got := logs.String()
	for _, want := range []string{
		`"[p2p-peers] Connection accepted"`, `"[p2p-peers] Connection rejected"`, `"reason":"peer_limit"`, `"[p2p-peers] Request limit reached"`,
		`"level":"INFO","msg":"[p2p-peers] Peer banned"`, `"[p2p-peers] Banned peer blocked"`,
	} {
		if strings.Count(got, want) != 1 {
			t.Fatal(want, got)
		}
	}
	if !strings.Contains(got, peer.ID("a").String()) || strings.Contains(got, "10.1.0.1") || strings.Contains(got, "10.2.0.1") {
		t.Fatal(got)
	}
}
