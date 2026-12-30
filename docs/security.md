# TunnelX Security Model

## Trust Boundaries

1. **Invitation Possession:** Anyone possessing a valid, unexpired `tunnelx://invite/v1/...` URI can attempt to connect to the share until it expires, is revoked, or is claimed by the first visitor (single-visitor binding is enabled by default).
2. **Host Local Target:** By default, `tunnelx share` dials only loopback (`127.0.0.1:<port>`). Non-loopback targets require explicit `--allow-non-loopback`. Invitations cannot select arbitrary remote target hosts or ports (preventing SSRF/open-proxy abuse).
3. **Visitor Local Listener:** By default, `tunnelx connect` binds only to `127.0.0.1:<port>`. Binding to `0.0.0.0` or another non-loopback interface requires `--allow-non-loopback` and prints a warning.
4. **Peer Identity & Transport Encryption:** Every peer has a persistent Ed25519 identity key (`identity.key`). All P2P connections are authenticated and encrypted via libp2p TLS 1.3 or Noise.
5. **Stream Authorization:** Every incoming `/tunnelx/tcp-forward/1.0.0` stream must answer a fresh 16-byte challenge nonce with an HMAC-SHA256 proof bound to `(share_id, host_peer_id, visitor_peer_id, nonce, op)` before the host dials the local target.

## Key & Secret Handling

- **Identity Key Storage:** `identity.key` is written atomically with `0700` directory permissions and `0600` file permissions on Linux and macOS. On Windows, relies on user profile directory ACLs under `%AppData%\tunnelx\`. Private key material is never printed by `tunnelx identity` or logged.
- **Log Redaction:** `internal/logging` automatically replaces `tunnelx://invite/...` URIs and any log attributes matching sensitive key fragments (`token`, `secret`, `private_key`, `proof`, `invite`, `authorization`) with `[REDACTED]`.
- **Token Lifecycle:** Invitation secrets are held only in memory for the duration of the `share` process and are invalidated immediately on expiration or `Ctrl+C` shutdown.

## Resource Controls

- Bounded control-frame size (`4096` bytes max) with `DisallowUnknownFields()`.
- Per-stream handshake deadline (`10s`) and idle forwarding timeout (`10m`).
- Configurable concurrency limit (`--max-connections`, default `5`, max `100`).
- Bounded `32 KiB` per-direction copy buffers (no full-session buffering in memory).

## Third-Party Metadata & Relays

- **Default mode (`relay.mode: disabled`, `bootstrap_peers: []`):** TunnelX contacts no third-party peers. Only explicit invitation addresses and optional LAN mDNS (`_tunnelx._udp`) are used.
- **User-configured bootstrap/rendezvous/relay peers:** Any third-party peer you configure can observe your IP address, Peer ID, and connection timing. In `coordination-only` relay mode, relay peers see Circuit Relay v2 control signalling only; application traffic is blocked from traversing the relay. Application payloads only traverse a relay if you explicitly configure `relay.mode: fallback`, `allow_relayed_application_data: true`, and `--direct-only=false`.
