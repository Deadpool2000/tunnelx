# Contributing to TunnelX

Thank you for your interest in contributing to TunnelX.

## Development Setup

1. Install Go `1.22` or newer.
2. Clone the repository and fetch dependencies:
   ```bash
   go mod download
   ```
3. Run formatting, static checks, and race-enabled tests:
   ```bash
   gofmt -s -w cmd internal
   go vet ./...
   go test -race ./...
   ```

## Engineering Guidelines

- **No mandatory hosted infrastructure:** Never introduce dependencies on a central TunnelX account service, API, or maintainer-operated relay.
- **Direct-first and truthful reporting:** Do not bypass `allow_relayed_application_data` checks or label a `/p2p-circuit` connection as `DIRECT`.
- **Safe defaults:** Local targets and listeners must remain loopback-only (`127.0.0.1` / `::1`) unless the user passes `--allow-non-loopback`.
- **Logging hygiene:** Never log private keys, raw invitation URIs, secrets, or authorization proofs. Use `internal/logging`.
- **Cross-platform compatibility:** Avoid OS-specific shell commands in runtime code paths and verify builds with `./scripts/build-all.sh`.

## Pull Requests

- Keep changes focused and accompanied by unit/integration tests.
- Ensure `gofmt`, `go vet ./...`, `go test -race ./...`, and cross-compilation checks pass before opening a PR.
