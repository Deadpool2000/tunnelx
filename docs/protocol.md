# TunnelX Wire & Invitation Protocol

## 1. Invitation Format (`v1`)

TunnelX invitations use an opaque, versioned URI:

```text
tunnelx://invite/v1/<base64url-no-padding-json>
```

Decoded JSON payload fields (maximum total URI length: 8,192 bytes):

| Field | Type | Description |
|---|---|---|
| `v` | `int` | Protocol version (`1`) |
| `share_id` | `string` | 16-byte cryptographically random share identifier (base64url) |
| `host_peer_id` | `string` | Host's libp2p Ed25519 Peer ID |
| `addrs` | `[]string` | Prioritized host multiaddresses (up to 16; `/p2p-circuit` excluded unless fallback relay mode is active) |
| `expires_at` | `int64` | Unix expiration timestamp (UTC seconds) |
| `secret` | `string` | 32-byte cryptographically random share secret (base64url) |
| `name` | `string` | Optional share label (max 64 bytes) |

> **Security note:** The `secret` is never transmitted over the wire during stream setup and is never written to logs. It is used solely to derive per-stream HMAC-SHA256 proofs.

## 2. Stream Protocol (`/tunnelx/tcp-forward/1.0.0`)

Each forwarded TCP connection opens a new authenticated libp2p stream using protocol ID `/tunnelx/tcp-forward/1.0.0`.

### 2.1 Framing

Control frames prior to raw byte forwarding use a 2-byte big-endian unsigned length prefix followed by a JSON object:

- Minimum frame size: `1` byte
- Maximum frame size (`MaxControlMessageBytes`): `4096` bytes
- Unknown JSON fields and trailing bytes are rejected.

### 2.2 Handshake Sequence

1. **Peer Authentication (Transport Layer):** libp2p authenticates both Peer IDs using TLS 1.3 or Noise. The visitor verifies the connected Peer ID matches `host_peer_id` from the invitation.
2. **Direct-Path Enforcement:** Unless relayed fallback is explicitly enabled, both visitor and host check `!conn.Stat().Limited` and absence of `/p2p-circuit` before proceeding.
3. **Challenge (`Host -> Visitor`):**
   ```json
   {"v": 1, "nonce": "<16-random-bytes-base64url>"}
   ```
4. **OpenRequest (`Visitor -> Host`):**
   ```json
   {
     "v": 1,
     "share_id": "<share_id>",
     "op": "open_tcp_stream",
     "nonce": "<echoed-nonce>",
     "proof": "<hmac-sha256-base64url>",
     "client_name": "tunnelx-cli"
   }
   ```
   Where `proof` is:
   ```text
   HMAC-SHA256(secret, "tunnelx-auth-v1\n" + share_id + "\n" + host_peer_id + "\n" + visitor_peer_id + "\n" + nonce + "\n" + op)
   ```
5. **Authorization & Local Dial (`Host`):**
   Before dialing the local TCP service, the host verifies:
   - share is not revoked and not expired;
   - `share_id` matches the active share;
   - visitor Peer ID satisfies `--allow-peer` (if set) and single-visitor binding (default);
   - `nonce` matches the issued challenge and has not been replayed;
   - `proof` matches in constant time (`hmac.Equal`).
   Only after authorization passes does the host dial the configured loopback target (`127.0.0.1:<port>`).
6. **OpenResponse (`Host -> Visitor`):**
   ```json
   {"v": 1, "ok": true}
   ```
   Or on failure:
   ```json
   {"v": 1, "ok": false, "code": "<error_code>", "error": "<actionable message>"}
   ```
7. **Bidirectional Forwarding:** Once `ok: true` is exchanged, control framing ends and the stream carries raw bidirectional TCP bytes with half-close propagation and bounded 32 KiB copy buffers.
