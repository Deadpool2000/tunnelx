# TunnelX

**TunnelX** is a cross-platform, CLI-only, open-source peer-to-peer TCP tunnelling tool built in Go on top of `go-libp2p`. It lets you share a local TCP service (such as a development server on `127.0.0.1:8000`) with another TunnelX user over an encrypted, direct-first peer-to-peer connection—without a TunnelX-hosted SaaS account, cloud control plane, or mandatory relay server.

> **Important scope boundary:** TunnelX is **CLI-to-CLI**. Both the host and visitor run `tunnelx` and connect via `tunnelx://invite/v1/...` invitations. Public browser URLs (`https://...`), web dashboards, and GUIs are explicitly out of scope for the MVP.

> **Connectivity reality:** TunnelX prefers direct peer-to-peer connectivity (QUIC `quic-v1` and TCP) and reports truthfully whether a session is `DIRECT` or `RELAYED`. Direct P2P connectivity **cannot be guaranteed** across every NAT/firewall topology (such as symmetric NAT, CGNAT, or networks blocking UDP/P2P traffic). When a direct path fails and relayed application data is disabled (the default), TunnelX fails with an explicit diagnostic rather than silently relaying traffic.

---

## Architecture

```text
+-----------------------------------+       P2P (QUIC / TCP)       +-----------------------------------+
| HOST                              |   TLS 1.3 / Noise + yamux    | VISITOR                           |
|                                   |<============================>|                                   |
| tunnelx share 8000                |  /tunnelx/tcp-forward/1.0.0  | tunnelx connect <invite>          |
|                                   |                              |                                   |
| 127.0.0.1:8000 <--- HostForwarder |                              | VisitorForwarder <--- 127.0.0.1:N |
+-----------------------------------+                              +-----------------------------------+
```

- **Toolchain & P2P versions:** Built with Go `1.22.2` and `github.com/libp2p/go-libp2p v0.36.2` (integrated QUIC `quic-v1`, TCP, TLS 1.3 / Noise, yamux, mDNS, DCUtR hole punching, Circuit Relay v2 client).
- **Platforms:** Linux (`amd64`, `arm64`), macOS (`amd64`, `arm64`), Windows (`amd64`, `arm64`).

---

## Build & Install

### From source

```bash
go build -o bin/tunnelx ./cmd/tunnelx
```

### Cross-platform builds

```bash
./scripts/build-all.sh
# or
make build-all
```

This produces binaries and SHA-256 checksums (`dist/checksums.txt`) for:

- `linux/amd64`, `linux/arm64`
- `darwin/amd64`, `darwin/arm64`
- `windows/amd64`, `windows/arm64`

---

## Quick Start

### 1. Start a local service on the host

```bash
python3 -m http.server 8000 --bind 127.0.0.1
```

### 2. Share it with TunnelX

```bash
tunnelx share 8000
```

Example output:

```text
TunnelX 0.1.0-dev

Share active
  Local service:  127.0.0.1:8000
  Peer ID:        12D3KooW...
  Share expires:  15m0s
  Network:        direct + LAN discovery

Invitation:
  tunnelx://invite/v1/...

Connect command:
  tunnelx connect 'tunnelx://invite/v1/...'

Waiting for an authorized peer...  (Ctrl+C to stop)
```

### 3. Connect from the visitor machine

```bash
tunnelx connect 'tunnelx://invite/v1/...' --local-port 9000
```

Then open `http://127.0.0.1:9000` (or connect any TCP client to `127.0.0.1:9000`). Press `Ctrl+C` on either side to shut down cleanly.

---

## Commands

| Command | Description |
|---|---|
| `tunnelx share <port>` | Share a local loopback TCP service and print a time-limited invitation |
| `tunnelx connect <invite>` | Connect to an invitation and forward to a local loopback port |
| `tunnelx identity` | Show the local Peer ID and identity key file path (never prints private key material) |
| `tunnelx config path` | Print the OS-specific `config.yaml` path |
| `tunnelx version` | Print version, commit, build date, Go version, and `go-libp2p` version |

### Configuration locations

- **Linux:** `$XDG_CONFIG_HOME/tunnelx/config.yaml` or `~/.config/tunnelx/config.yaml`
- **macOS:** `~/Library/Application Support/tunnelx/config.yaml`
- **Windows:** `%AppData%\tunnelx\config.yaml`

See [examples/config.yaml](examples/config.yaml) for all options, including user-configured `bootstrap_peers`, `rendezvous_peers`, and `relay` modes.

---

## Limitations & Security Model

- **Loopback-only defaults:** Both host target (`--bind 127.0.0.1`) and visitor listener (`--local-bind 127.0.0.1`) default to loopback and reject non-loopback bindings unless `--allow-non-loopback` is explicitly passed.
- **No silent relaying:** Relayed application traffic is disabled by default (`relay.mode: disabled`, `allow_relayed_application_data: false`).
- **Authenticated streams:** Every stream uses `/tunnelx/tcp-forward/1.0.0` with a per-stream nonce challenge and HMAC-SHA256 proof before dialing the local target.
- **Docs:**
  - [Architecture](docs/architecture.md)
  - [Networking Research (Phase 0)](docs/networking-research.md)
  - [Wire & Invitation Protocol](docs/protocol.md)
  - [Security Model](docs/security.md)
  - [Troubleshooting](docs/troubleshooting.md)

---

## License

Apache-2.0. See [LICENSE](LICENSE).
