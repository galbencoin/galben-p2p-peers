# galben-p2p-peers

Provides peer guards and connection controls for the Galben P2P network.

This repository is an internal Go module of the Galben node (`galben.org/node/internal/p2p/peers`).

## Features

- Peer penalties and connection gating
- Per-peer request admission controls
- Connection tracking and cleanup

## Requirements

- Go 1.27.4 or later, as specified in `go.mod`.
- The related Galben modules in sibling directories, using the shared Go workspace.

## Testing

Run from this repository directory:

```sh
go test ./...
```

## License

Released into the public domain under the Unlicense. See [LICENSE](LICENSE) for details.
