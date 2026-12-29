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

## Requirements

- Go 1.27.4 or later, as specified in `go.mod`.
- The Galben module versions pinned in `go.mod`, from the module cache or a configured proxy. To work on several modules together, add their sibling checkouts to a local Go workspace.
- The libp2p modules pinned in `go.mod`.

## Testing

Run both build profiles from this repository directory:

```sh
go test ./...
go test -tags=testnet ./...
```

## License

Released into the public domain under the Unlicense. See [LICENSE](LICENSE) for details.
