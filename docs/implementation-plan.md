# TunnelX Implementation Plan

This document outlines the phased implementation plan for TunnelX, a cross-platform, CLI-only, peer-to-peer TCP tunnelling CLI built in Go on top of `go-libp2p`.

## Architecture & Directory Layout

```text
tunnelx/
├── cmd/tunnelx/            # CLI entrypoint
├── internal/
│   ├── cli/                # Cobra commands (root, share, connect, identity, config, version)
│   ├── config/             # Cross-platform YAML configuration & validation
│   ├── forward/            # Loopback-safe TCP forwarding, limits, half-close copying
│   ├── identity/           # Ed25519 peer identity generation & restrictive storage
│   ├── invite/             # Versioned tunnelx://invite/v1/... creation, parsing, validation, revocation
│   ├── logging/            # Structured slog logging with secret redaction
│   ├── p2p/                # go-libp2p host, QUIC/TCP transports, mDNS, direct/relay detection, hole punching
│   └── protocol/           # Length-prefixed versioned stream handshake (/tunnelx/tcp-forward/1.0.0)
├── docs/                   # Research, architecture, protocol, security, troubleshooting
├── examples/               # Example YAML configuration
├── scripts/                # Cross-compilation and verification scripts
└── .github/workflows/      # CI & release workflows
```

## Phases

1. **Phase 0 — Networking Research Spike**
   - Verify `go-libp2p` QUIC (`quic-v1`) and TCP transport initialization on Go 1.22+.
   - Prototype two local libp2p peers exchanging bytes over a custom stream protocol.
   - Verify mDNS LAN discovery, AutoNAT, and `EnableHolePunching` (DCUtR) behaviour and relay dependencies.
   - Confirm direct vs. relayed connection inspection (`network.Conn.Stat().Limited` and `/p2p-circuit` multiaddr check).
   - Document findings in `docs/networking-research.md`.

2. **Phase 1 — Core Modules & Local/LAN MVP**
   - Persistent Ed25519 identity (`internal/identity`) with OS-appropriate restrictive permissions (`0600` on Unix).
   - Cross-platform configuration (`internal/config`) using `os.UserConfigDir()` and strict YAML validation.
   - Secret-redacting `slog` wrapper (`internal/logging`).
   - Versioned stream protocol (`internal/protocol`) with bounded length-prefixed JSON envelopes and nonce-bound HMAC-SHA256 challenge/response proof.
   - Invitation token creation, validation, expiry, and revocation (`internal/invite`).
   - Loopback-safe TCP forwarders (`internal/forward`) with bounded concurrency, timeouts, and deterministic half-close cleanup.

3. **Phase 2 — CLI, Connectivity, & Direct-Only Enforcement**
   - Cobra CLI (`internal/cli`) implementing `share`, `connect`, `identity`, `config path`, and `version`.
   - Direct-first connection handling: verify host Peer ID, wait for direct upgrade if applicable, enforce `--direct-only` / `allow_relayed_application_data: false` so application data never silently traverses a relay.
   - Graceful `SIGINT`/`SIGTERM` shutdown.

4. **Phase 3 — Security Review, Cross-Platform Validation & Docs**
   - Comprehensive unit and integration tests covering AT-01 through AT-12 (loopback forwarding, multi-client concurrency, expiry, tampering, identity mismatch, bind safety, direct route detection, no silent relay, clean shutdown, log redaction).
   - Cross-compilation verification for Linux (`amd64`, `arm64`), macOS (`amd64`, `arm64`), and Windows (`amd64`, `arm64`).
   - Complete documentation (`README.md`, `docs/architecture.md`, `docs/protocol.md`, `docs/security.md`, `docs/troubleshooting.md`, `CONTRIBUTING.md`), `Makefile`, and GitHub Actions CI.
