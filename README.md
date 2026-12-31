<div align="center">
  <img src="assets/tunnelx-logo.svg" alt="TunnelX Logo" width="128" height="128" />
  <h1>TunnelX</h1>
  <p><strong>Peer-to-Peer Localhost &amp; TCP Port Tunnelling CLI</strong></p>
</div>

**TunnelX** is a cross-platform, open-source, CLI-only **peer-to-peer (P2P) port forwarding and localhost tunnelling tool** for Linux, macOS, and Windows. Share a local HTTP dev server, API, database, or any TCP service running on `127.0.0.1` with another TunnelX user over an encrypted direct connection - with **no account, no hosted SaaS dashboard, no VPS, and no mandatory relay server**.

Built in Go (`1.22.2`) on top of `go-libp2p` (`v0.36.2`) using QUIC (`quic-v1`), TCP, and TLS 1.3 / Noise encryption.

> **Important scope boundary:** TunnelX is **CLI-to-CLI**. Both the host and the visitor run `tunnelx` and connect with a time-limited `tunnelx://invite/v1/...` invitation. Public browser URLs (`https://...`), web dashboards, and GUIs are out of scope for the MVP.

> **Connectivity reality:** TunnelX prefers direct peer-to-peer connections and reports truthfully whether a session is `DIRECT` or `RELAYED`. Direct P2P connectivity **cannot be guaranteed** across every NAT or firewall topology (such as symmetric NAT, CGNAT, or networks blocking UDP/P2P traffic). When direct connectivity fails and relayed application data is disabled (the default), TunnelX exits with an explicit diagnostic instead of silently relaying your traffic.

---

## Use Cases - Who Is TunnelX For?

- **Share a local dev server without deploying or renting a VPS:** Let a teammate test a React, Next.js, Vite, Django, or Go server running on `127.0.0.1:8000` from their own `127.0.0.1:9000`.
- **Debug APIs, webhooks, and callbacks with a collaborator:** Give a trusted peer temporary, revocable access to a local backend port without exposing `0.0.0.0` to the public Internet.
- **Forward any TCP service safely:** Share Postgres (`5432`), Redis, or custom TCP services while keeping both host target and visitor listener bound to loopback by default.
- **Zero-cloud sharing on the same LAN:** Connect peers on the same local network via LAN discovery (`mDNS`) or direct addresses without traffic ever leaving your network.

---

## Why TunnelX?

| Capability | TunnelX | Hosted Tunnels (e.g. ngrok) | Full-Device VPNs |
|---|---|---|---|
| Account / SaaS sign-up required | No | Usually yes | Yes |
| Central server relays app data by default | No (direct-first) | Yes (central ingress) | Peer-to-peer with control plane |
| Public `https://` browser URLs | No (CLI-to-CLI) | Yes | No (private mesh IP) |
| Scope | Single explicit TCP port | Local port to public URL | Full network / device |
| Default exposure | Loopback-only + expiring invite | Public URL | Tailnet / VPN ACLs |

Choose **TunnelX** when both people can run a lightweight single-binary CLI and you want encrypted, ephemeral, peer-to-peer TCP forwarding with zero hosted infrastructure.

---

## Quick Start

### 1. Start a local service on the host

```bash
python3 -m http.server 8000 --bind 127.0.0.1
```

### 2. Share the port with TunnelX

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

The visitor can now open `http://127.0.0.1:9000` (or point any TCP client at `127.0.0.1:9000`). Press `Ctrl+C` on either side to shut down cleanly and revoke the session.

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

- **Transports & Security:** `quic-v1` (preferred) and `tcp`, authenticated and encrypted with TLS 1.3 / Noise and multiplexed via `yamux`.
- **Stream Authorization:** Every incoming `/tunnelx/tcp-forward/1.0.0` stream completes a per-stream nonce challenge and HMAC-SHA256 proof before the host dials the local target.
- **Supported Platforms:** Linux (`amd64`, `arm64`), macOS (`amd64`, `arm64`), Windows (`amd64`, `arm64`).

---

## Build & Install

### Install with Go (recommended)

```bash
go install github.com/Deadpool2000/tunnelx/cmd/tunnelx@latest
```

- **Termux (Android, Go 1.23+):**
  ```bash
  go install -ldflags="-checklinkname=0" github.com/Deadpool2000/tunnelx/cmd/tunnelx@latest
  ```
  *(Disables Go 1.23+ linkname restriction triggered by transitive Android dependency `github.com/wlynxg/anet` referencing `net.zoneCache`.)*

If you get `tunnelx: command not found` after `go install`, Go's binary folder (`$(go env GOPATH)/bin`) is not in your `PATH`:

- **Linux / macOS (bash or zsh):**
  ```bash
  export PATH="$(go env GOPATH)/bin:$PATH"
  # Persist across sessions:
  echo 'export PATH="$(go env GOPATH)/bin:$PATH"' >> ~/.bashrc   # or ~/.zshrc
  ```
- **Windows (PowerShell):**
  ```powershell
  $env:Path += ";$(go env GOPATH)\bin"
  # Or add %USERPROFILE%\go\bin to your User Environment Variables -> Path
  ```
- **Or run without editing PATH:**
  ```bash
  "$(go env GOPATH)/bin/tunnelx" version
  ```

### Run or build from source

```bash
# Run directly without installing
go run ./cmd/tunnelx share 8000

# Build a local binary in bin/tunnelx
make build
./bin/tunnelx share 8000

# Build and install into ~/.local/bin/tunnelx (Linux/macOS)
make install
```

### Cross-platform release binaries

```bash
./scripts/build-all.sh
# or
make build-all
```

Outputs static `CGO_ENABLED=0` binaries and SHA-256 checksums (`dist/checksums.txt`) for:

- `linux/amd64`, `linux/arm64`
- `darwin/amd64`, `darwin/arm64`
- `windows/amd64`, `windows/arm64`

---

## CLI Commands

| Command | Description |
|---|---|
| `tunnelx share <port>` | Share a local loopback TCP service and print a time-limited invitation |
| `tunnelx connect <invite>` | Connect to an invitation and forward traffic to a local loopback port |
| `tunnelx identity` | Show the local Peer ID and identity key file path (never prints private key material) |
| `tunnelx config path` | Print the OS-specific `config.yaml` path |
| `tunnelx version` | Print version, commit, build date, Go version, and `go-libp2p` version |

### Configuration Locations

- **Linux:** `$XDG_CONFIG_HOME/tunnelx/config.yaml` or `~/.config/tunnelx/config.yaml`
- **macOS:** `~/Library/Application Support/tunnelx/config.yaml`
- **Windows:** `%AppData%\tunnelx\config.yaml`

See [examples/config.yaml](examples/config.yaml) for all configuration fields, including user-supplied `bootstrap_peers`, `rendezvous_peers`, and `relay` options.

---

## Security & Privacy Defaults

- **Loopback-only by default:** Both host target (`--bind 127.0.0.1`) and visitor listener (`--local-bind 127.0.0.1`) refuse non-loopback binds unless `--allow-non-loopback` is explicitly passed.
- **No silent relaying:** Relayed application data is disabled by default (`relay.mode: disabled`, `allow_relayed_application_data: false`).
- **Expiring, single-visitor invitations:** Invitations default to 15 minutes (`--expires` up to `24h`) and bind to the first authenticated visitor Peer ID by default (`--multi-visitor` to override).
- **Secret-redacting logs:** Invitation URIs, secrets, private keys, and proofs are automatically redacted from logs.

### Documentation

- [Architecture](docs/architecture.md)
- [Networking Research (Phase 0)](docs/networking-research.md)
- [Wire & Invitation Protocol](docs/protocol.md)
- [Security Model](docs/security.md)
- [Troubleshooting](docs/troubleshooting.md)
- [Contributing](CONTRIBUTING.md)

---

## License

Apache-2.0. See [LICENSE](LICENSE).
