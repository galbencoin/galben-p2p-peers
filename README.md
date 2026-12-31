# galben-p2p-peers

Provides peer guards and connection controls for the Galben P2P network.

This repository is an internal Go module of the Galben node (`galben.org/node/internal/p2p/peers`).

## Features

- Peer penalties and connection gating
- Per-peer request admission controls
- Connection tracking and cleanup
- Loopback address filtering for local-only testnets

## Connection limits

`Guard` implements the libp2p connection gater. It applies the limits of the local P2P configuration when a connection is established:

- Total, inbound and outbound connections
- Connections per IP address
- Outbound connections per IPv4 /16 or IPv6 /48 subnet

The subnet limit is relaxed when the node still has fewer outbound connections than its minimum one minute after startup. Call `Remove` when a connection closes.

## Request limits

`Begin` admits or rejects a request from one peer. If it admits the request, call the returned function when the request ends.

| Request | Limit per peer |
| --- | --- |
| Status | 6 per minute |
| Headers | 30 per minute |
| Transaction | 100 per second |
| Mempool page | 10 per second |
| Full block | 2 at a time |
| Compact block, block transactions | 8 at a time for each type |

Rate limits allow an initial burst up to the listed count and refill continuously. For example, status requests regain one token every ten seconds. Concurrent limits are independent for each message type.

## Penalties

`Penalize` adds points for the faults of a peer within the last 10 minutes.

- At 50 points it returns true, and the caller must close the connection.
- At 100 points the peer is also blocked for one hour. The block covers inbound and outbound connections.

Penalties stay in memory and apply only to the local node. `Sweep` removes records that have been inactive for more than one hour, provided the ban has expired and no concurrent request slots are in use.

## Local-only mode

With `LocalOnly` enabled, the guard rejects any connection that does not use loopback addresses on both sides. `LoopbackAddress` accepts only literal loopback TCP and QUIC v1 endpoints. It rejects DNS names, relays and IPv4-mapped IPv6 addresses.

## Flow

```text
dial:     InterceptPeerDial -> InterceptAddrDial -> connect
accept:   InterceptAccept
both:     handshake -> InterceptSecured -> InterceptUpgraded -> registered connection
request:  Begin(peer, type) -> serve -> returned function
fault:    Penalize -> disconnect at 50 points, one-hour ban at 100
close:    Remove
```

## Ports and adapters

| Port | Direction | Detail |
| --- | --- | --- |
| `connmgr.ConnectionGater` from libp2p | Implemented by `Guard` | The `Intercept` methods. `galben-p2p-transport` installs the guard in the host. |
| `config.P2P` | Input | Connection limits and local-only mode |
| `*slog.Logger` in `NewWithLogger` | Outbound, optional | `[p2p-peers]` messages about limits, penalties and bans, without addresses |

| Consumer | Uses |
| --- | --- |
| `galben-p2p-transport` | Creates the guard, and calls `Penalize` through `Transport.Fault` |
| `galben-p2p-service` | `Begin` for each request, `Remove` and `Sweep` |
| `galben-p2p-discovery` | `LoopbackAddress` and `LoopbackAddresses` |

## Example

```go
package peers_test

import (
	"galben.org/node/internal/config"
	"galben.org/node/internal/p2p"
	"galben.org/node/internal/p2p/peers"
	"github.com/libp2p/go-libp2p/core/peer"
)

// serve answers a block request if the peer is within its limits.
func serve(g *peers.Guard, id peer.ID, answer func() error) (disconnect bool) {
	done, ok := g.Begin(id, p2p.MessageGetBlock)
	if !ok {
		return g.Penalize(id, 20)
	}
	defer done()
	if answer() != nil {
		return g.Penalize(id, 10)
	}
	return false
}

func newGuard(c config.P2P) *peers.Guard { return peers.New(c) }
```

## Requirements

- Go 1.27.4 or later, as specified in `go.mod`.
- The Galben module versions pinned in `go.mod`, from the module cache or a configured proxy. To work on several modules together, add their sibling checkouts to a local Go workspace.
- The libp2p modules pinned in `go.mod`.

## Build

This is a library, so `go build` only checks that it compiles. Build it once for each profile:

```sh
go build ./...
go build -tags=testnet ./...
```

## Testing

Run both build profiles from this repository directory:

```sh
go test ./...
go test -tags=testnet ./...
```

## License

Released into the public domain under the Unlicense. See [LICENSE](LICENSE) for details.
