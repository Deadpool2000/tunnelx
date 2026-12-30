# TunnelX Networking Research Spike (Phase 0)

**Date:** 2026-12-30  
**Go toolchain tested:** `go1.22.2 linux/amd64`  
**Pinned `go-libp2p` release:** `github.com/libp2p/go-libp2p v0.36.2`  
**Underlying QUIC library:** `github.com/quic-go/quic-go v0.45.2`

## 1. Objectives

Before building the full CLI and forwarding pipeline, Phase 0 validated:

1. Creating `go-libp2p` nodes with Ed25519 peer identities, Noise/TLS security, QUIC (`quic-v1`), and TCP transports.
2. Opening an application-level stream between two peers and transferring bytes bidirectionally with half-close semantics.
3. Distinguishing direct connections from relayed connections (`network.Conn.Stat().Limited` and `/p2p-circuit` multiaddr inspection).
4. Inspecting `EnableHolePunching`, AutoNAT, Circuit Relay v2, and mDNS behaviour in `go-libp2p v0.36.2`.
5. Verifying cross-platform compilation for Linux, macOS, and Windows.

## 2. Commands & Results

### Dependency resolution

```bash
go get github.com/libp2p/go-libp2p@v0.36.2 github.com/spf13/cobra@v1.10.2 gopkg.in/yaml.v3@v3.0.1
go mod tidy
```

> **Note on Go version selection:** Newer `go-libp2p` releases (e.g. `v0.55.0`) require `go >= 1.26.0`. `go-libp2p v0.36.2` builds natively with Go `1.22.2` without requiring a toolchain upgrade and includes integrated QUIC (`quic-v1`), Noise, TLS 1.3, yamux, AutoNAT, DCUtR hole punching, Circuit Relay v2, and mDNS.

### Spike test execution

Command:

```bash
go test -v -race ./internal/p2p
```

Observed results:

- `TestSpikeQUICAndTCPStream/QUIC`: **PASS** (`0.09s`) — verified `quic-v1` transport, stream multiplexing, `s.Conn().Stat().Limited == false`, and `ma.P_QUIC_V1` in `RemoteMultiaddr()`.
- `TestSpikeQUICAndTCPStream/TCP`: **PASS** (`0.08s`) — verified TCP transport with TLS/Noise + yamux, `s.Conn().Stat().Limited == false`, and `ma.P_TCP` in `RemoteMultiaddr()`.
- `TestSpikeMDNS`: **SKIP** (`0.08s`) in the sandboxed environment (`no supported interface` from `zeroconf` because only loopback is present in the container/sandbox). On standard LAN interfaces, mDNS uses `_p2p._udp` (or custom service name) to discover peers on the local network; TunnelX must treat mDNS startup failure as non-fatal so restricted hosts can still use explicit addresses or bootstrap peers.

### Cross-platform compilation check

```bash
GOOS=windows GOARCH=amd64 go test -c ./internal/p2p -o /tmp/p2p-win.test
GOOS=darwin GOARCH=arm64 go test -c ./internal/p2p -o /tmp/p2p-mac.test
```

Both exited with status `0`.

## 3. Verified `go-libp2p v0.36.2` API Findings

### 3.1 Transports & Security

- QUIC (`quic-v1`) is built into `github.com/libp2p/go-libp2p/p2p/transport/quic` (`quic.NewTransport`). The archived standalone `go-libp2p-quic-transport` package is **not** used.
- TCP is provided by `github.com/libp2p/go-libp2p/p2p/transport/tcp` (`tcp.NewTCPTransport`).
- Transport security uses `tls.New` (`/tls/1.0.0`) and `noise.New` (`/noise`).
- TunnelX explicitly configures only QUIC and/or TCP transports (rather than `DefaultTransports`, which also enables WebSocket, WebTransport, and WebRTC) to keep the attack surface minimal and deterministic.

### 3.2 Relay, Hole Punching, and Direct Detection

Inspecting `options.go`, `core/network/network.go`, and `p2p/net/swarm/swarm_conn.go` in `v0.36.2` confirmed:

1. **Default Relay Behaviour:** `go-libp2p` enables the relay client transport by default (`DefaultEnableRelay`). Therefore, when `network.relay.mode == "disabled"` (TunnelX's default), TunnelX **must** explicitly pass `libp2p.DisableRelay()`.
2. **Hole Punching Dependency:** `libp2p.EnableHolePunching()` is marked experimental in `v0.36.2` and depends on Circuit Relay v2 (`EnableRelay()`) to coordinate DCUtR hole-punch signalling over a temporary relayed connection before upgrading to a direct connection. Without a reachable relay peer (user-operated or community-operated), DCUtR coordination cannot initiate across two NAT'd peers.
3. **Direct vs. Relayed Detection:**
   - `conn.Stat().Limited` is `true` for Circuit Relay v2 (`p2p-circuit`) connections and `false` for direct QUIC/TCP connections.
   - `conn.RemoteMultiaddr()` also contains `/p2p-circuit` (`ma.P_CIRCUIT`) for relayed paths.
   - `swarm_conn.go` rejects `NewStream` over `Limited` connections unless `network.WithAllowLimitedConn(ctx, ...)` is explicitly set on the stream context.
   - **Enforcement in TunnelX:** TunnelX checks both `!conn.Stat().Limited` and absence of `ma.P_CIRCUIT` on both visitor outbound streams and host inbound streams whenever relayed application data is disabled (`--direct-only` or `allow_relayed_application_data: false`). Even in `coordination-only` relay mode, application data streams never pass `WithAllowLimitedConn` and strictly reject limited/circuit connections.

### 3.3 Caveats & Network Realities

- **Same-host / LAN:** Works directly over QUIC or TCP without any relay or bootstrap infrastructure. mDNS assists discovery on standard multicast-capable LANs.
- **Publicly dialable host:** Works directly using the host's public IP/port multiaddress embedded in the invitation.
- **Two NAT'd peers:** Direct hole punching (DCUtR) requires a third-party/user-configured relay peer for coordination (`relay.mode: coordination-only`) and still depends on NAT mapping behaviour (cone/address-restricted NATs often succeed; symmetric NATs or UDP-blocked networks may fail).
- **No silent relay:** If direct upgrade fails and `relay.mode != "fallback"` (or `--direct-only` is set), TunnelX aborts with a clear diagnostic rather than forwarding application data over a relay.
