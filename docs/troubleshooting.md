# TunnelX Troubleshooting

## Termux / Android: `link: github.com/wlynxg/anet: invalid reference to net.zoneCache`

On Android / Termux with Go 1.23+, `go-libp2p` transitively imports `github.com/wlynxg/anet`, which uses `//go:linkname` to access `net.zoneCache` (a workaround for Android netlink socket restrictions). Starting in Go 1.23, the linker blocks this by default.

Fix by passing `-ldflags="-checklinkname=0"`:

```bash
go install -ldflags="-checklinkname=0" github.com/Deadpool2000/tunnelx/cmd/tunnelx@latest
```

If `tunnelx` is not on your `PATH` in Termux, either add `$(go env GOPATH)/bin` to `PATH` or copy the binary into `$PREFIX/bin`:

```bash
cp "$(go env GOPATH)/bin/tunnelx" "$PREFIX/bin/tunnelx"
```

## `tunnelx: command not found` after `go install`

`go install` puts the `tunnelx` binary inside `$(go env GOPATH)/bin` (typically `~/go/bin` on Linux/macOS or `%USERPROFILE%\go\bin` on Windows), which may not be in your shell `PATH`:

- **Linux / macOS:**
  ```bash
  export PATH="$(go env GOPATH)/bin:$PATH"
  ```
  Add that line to `~/.bashrc` or `~/.zshrc` and restart your terminal, or install into `~/.local/bin` with `make install` (or copy `bin/tunnelx` to `/usr/local/bin/tunnelx`).
- **Windows (PowerShell):**
  Add `%USERPROFILE%\go\bin` to your user `Path` environment variable, then open a new terminal.

## `Cannot reach local service at 127.0.0.1:<port>. Is it running?`

- Verify your local server is running and listening on `127.0.0.1:<port>` (not only on an unrelated interface or IPv6 `::1`).
- If your local service binds specifically to `::1`, pass `--bind ::1`.

## `Could not establish a direct P2P connection. This network may block NAT traversal. No relay was used.`

Direct P2P connectivity cannot be guaranteed across all network topologies:

- **Symmetric NAT / CGNAT:** Many mobile/corporate networks assign unpredictable external ports that defeat UDP/TCP hole punching.
- **UDP Blocked:** If your firewall blocks UDP, QUIC will fail; keep `network.tcp: true` so TCP is attempted.
- **No Coordination Relay:** If both peers are behind NATs, direct hole punching (DCUtR) requires a reachable relay peer configured with `network.relay.mode: coordination-only` and `network.relay.peers`.
- **Optional Relayed Fallback:** TunnelX never relays application data silently. If you operate your own Circuit Relay v2 peer and accept relayed traffic, configure `relay.mode: fallback`, `connect.allow_relayed_application_data: true`, and pass `--direct-only=false`.

## `No discovery peers are configured. Direct addresses and LAN discovery may still work.`

- With an empty `bootstrap_peers` list, peers on the same LAN (via mDNS) or with directly reachable IP/port multiaddresses can still connect.
- Across separate NATs, configure `network.bootstrap_peers` and/or `network.relay.peers` with valid `/ip4/.../p2p/<PeerID>` multiaddresses in `config.yaml` or via `--bootstrap`.

## `Invalid invitation` or `This invitation has expired`

- Ensure the entire `tunnelx://invite/v1/...` string was copied without line breaks or truncation.
- Default invitation expiry is 15 minutes (`--expires` can extend up to `24h`). Ask the host to run `tunnelx share` again if expired or revoked.
- Each invitation defaults to one active visitor Peer ID; if another peer connected first, pass `--multi-visitor` on the host only when intentional.

## `Local port <port> is already in use`

- Omit `--local-port` to let TunnelX pick an available ephemeral loopback port automatically, or specify a different `--local-port`.

## Platform Notes

- **Linux / macOS:** mDNS (`_tunnelx._udp`) requires a multicast-capable network interface. In restricted containers or loopback-only sandboxes, mDNS startup logs a debug notice and falls back cleanly to explicit addresses.
- **Windows:** Allow `tunnelx.exe` through Windows Defender Firewall for private/public networks if prompted so QUIC/TCP peer sockets can accept inbound connections.
