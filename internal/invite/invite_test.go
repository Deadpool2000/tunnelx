package invite

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

func testPeerID(t *testing.T) peer.ID {
	t.Helper()
	priv, _, err := crypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id, err := peer.IDFromPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestCreateParseAndAuthorize(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	hostID := testPeerID(t)
	visitorID := testPeerID(t)
	otherID := testPeerID(t)

	addr, err := ma.NewMultiaddr("/ip4/127.0.0.1/udp/4001/quic-v1")
	if err != nil {
		t.Fatal(err)
	}

	inv, err := Create(CreateOptions{
		HostPeerID: hostID,
		Addrs:      []ma.Multiaddr{addr},
		TTL:        15 * time.Minute,
		Name:       "dev-http",
		Now:        now,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if !strings.HasPrefix(inv.URI, URIPrefix) {
		t.Fatalf("unexpected URI prefix: %q", inv.URI)
	}

	parsed, err := Parse(inv.URI, now.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if parsed.HostPeerID != hostID {
		t.Fatalf("host peer ID mismatch")
	}

	auth, err := NewAuthorizer(AuthorizerConfig{
		ShareID:       inv.Payload.ShareID,
		HostPeerID:    hostID,
		Secret:        inv.SecretBytes,
		ExpiresAt:     inv.Payload.ExpiresTime(),
		SingleVisitor: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	nonce1 := "nonce-one"
	proof1 := ComputeProof(parsed.SecretBytes, parsed.Payload.ShareID, hostID, visitorID, nonce1, "open_tcp_stream")
	if err := auth.Authorize(visitorID, parsed.Payload.ShareID, nonce1, nonce1, "open_tcp_stream", proof1, now.Add(time.Minute)); err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}

	// Replaying the same nonce must fail.
	if err := auth.Authorize(visitorID, parsed.Payload.ShareID, nonce1, nonce1, "open_tcp_stream", proof1, now.Add(time.Minute)); !errors.Is(err, ErrReplay) {
		t.Fatalf("expected ErrReplay, got %v", err)
	}

	// A second visitor on a single-visitor invite must be rejected even with the secret.
	nonce2 := "nonce-two"
	proofOther := ComputeProof(parsed.SecretBytes, parsed.Payload.ShareID, hostID, otherID, nonce2, "open_tcp_stream")
	if err := auth.Authorize(otherID, parsed.Payload.ShareID, nonce2, nonce2, "open_tcp_stream", proofOther, now.Add(time.Minute)); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatalf("expected ErrAlreadyClaimed, got %v", err)
	}

	// Expired checks.
	if _, err := Parse(inv.URI, now.Add(16*time.Minute)); !errors.Is(err, ErrExpired) {
		t.Fatalf("expected ErrExpired on Parse, got %v", err)
	}
	nonce3 := "nonce-three"
	proof3 := ComputeProof(parsed.SecretBytes, parsed.Payload.ShareID, hostID, visitorID, nonce3, "open_tcp_stream")
	if err := auth.Authorize(visitorID, parsed.Payload.ShareID, nonce3, nonce3, "open_tcp_stream", proof3, now.Add(16*time.Minute)); !errors.Is(err, ErrExpired) {
		t.Fatalf("expected ErrExpired on Authorize, got %v", err)
	}

	// Revocation checks.
	auth.Revoke()
	if err := auth.Authorize(visitorID, parsed.Payload.ShareID, nonce3, nonce3, "open_tcp_stream", proof3, now.Add(time.Minute)); !errors.Is(err, ErrRevoked) {
		t.Fatalf("expected ErrRevoked, got %v", err)
	}
}

func TestParseRejectsMalformedAndTamperedInvites(t *testing.T) {
	now := time.Now().UTC()
	hostID := testPeerID(t)
	inv, err := Create(CreateOptions{
		HostPeerID: hostID,
		TTL:        10 * time.Minute,
		Now:        now,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Tamper with payload.
	tampered := inv.URI[:len(inv.URI)-4] + "AAAA"
	if _, err := Parse(tampered, now); err == nil {
		t.Fatalf("expected tampered invite to fail")
	}

	badInputs := []string{
		"",
		"http://example.com/invite",
		"tunnelx://invite/v2/abc",
		URIPrefix,
		URIPrefix + "!!!not-base64!!!",
		URIPrefix + base64.RawURLEncoding.EncodeToString([]byte(`{"v":1,"unknown":true}`)),
	}
	for _, bad := range badInputs {
		if _, err := Parse(bad, now); !errors.Is(err, ErrMalformed) {
			t.Fatalf("expected ErrMalformed for %q, got %v", bad, err)
		}
	}
}
