# TunnelX Architecture

TunnelX is a cross-platform, CLI-only peer-to-peer TCP tunnelling tool written in Go using `github.com/libp2p/go-libp2p` (`v0.36.2`). It has no central account system, no hosted API, and no TunnelX-operated relay infrastructure.

## High-Level Data Flow

```text
+-----------------------------------+       P2P (QUIC / TCP)       +-----------------------------------+
| HOST                              |   TLS 1.3 / Noise + yamux    | VISITOR                           |
|                                   |<============================>|                                   |
| tunnelx share 8000                |  /tunnelx/tcp-forward/1.0.0  | tunnelx connect <invite>          |
|                                   |                              |                                   |
| 127.0.0.1:8000 <--- HostForwarder |                              | VisitorForwarder <--- 127.0.0.1:N |
+-----------------------------------+                              +-----------------------------------+
                 |                                                                   |
                 +---- Optional user-configured discovery / coordination peers ------+
```

## Package Responsibilities

- [`cmd/tunnelx`](../cmd/tunnelx/main.go): CLI binary entrypoint, OS signal handling (`SIGINT`/`SIGTERM`), and clean exit codes.
- [`internal/cli`](../internal/cli): Cobra command tree (`share`, `connect`, `identity`, `config path`, `version`) and user-facing output/error formatting.
- [`internal/config`](../internal/config): Cross-platform configuration resolution via `os.UserConfigDir()` (`~/.config/tunnelx`, `~/Library/Application Support/tunnelx`, `%AppData%\tunnelx`), strict YAML decoding (`KnownFields(true)`), and multiaddress validation.
- [`internal/identity`](../internal/identity): Persistent Ed25519 libp2p key generation and atomic storage (`0600` file permissions on Unix).
- [`internal/invite`](../internal/invite): Versioned `tunnelx://invite/v1/...` creation, parsing, validation, single-visitor binding, nonce replay protection, and revocation.
- [`internal/protocol`](../internal/protocol): Bounded length-prefixed JSON control messages (`Challenge`, `OpenRequest`, `OpenResponse`) on `/tunnelx/tcp-forward/1.0.0`.
- [`internal/p2p`](../internal/p2p): `go-libp2p` host lifecycle, QUIC (`quic-v1`) and TCP transports, optional mDNS LAN discovery, bootstrap/rendezvous/relay peer connections, DCUtR hole punching configuration, and direct vs. relayed route classification (`Conn.Stat().Limited` and `/p2p-circuit` checks).
- [`internal/forward`](../internal/forward): Loopback-safe host dialing and visitor local TCP listening, per-share concurrency limits, handshake/idle timeouts, and half-close-aware bidirectional byte copying with bounded 32 KiB buffers.
- [`internal/logging`](../internal/logging): Structured `slog` logging with automatic secret/invite URI redaction.

## Coordination vs. Data Plane

TunnelX separates:

1. **Coordination:** Exchange of peer multiaddresses via the invitation, optional LAN mDNS (`_tunnelx._udp`), optional user-configured bootstrap/rendezvous peers, and (when `relay.mode: coordination-only`) Circuit Relay v2 signalling for DCUtR hole punching.
2. **Application Data Plane:** Direct QUIC or TCP libp2p streams carrying forwarded TCP bytes. When `allow_relayed_application_data` is `false` (default) or `--direct-only` is enabled, TunnelX strictly refuses to open or accept application streams over `/p2p-circuit` connections.
