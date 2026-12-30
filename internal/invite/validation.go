package invite

import (
	"bytes"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

const maxTrackedNonces = 4096

// ParsedInvite contains the validated invitation payload and decoded binary secret.
type ParsedInvite struct {
	Payload     Payload
	HostPeerID  peer.ID
	Addrs       []ma.Multiaddr
	SecretBytes []byte
}

// Parse validates and decodes a tunnelx://invite/v1/... URI against now.
func Parse(rawURI string, now time.Time) (*ParsedInvite, error) {
	trimmed := strings.TrimSpace(rawURI)
	if len(trimmed) == 0 || len(trimmed) > MaxInviteURILength {
		return nil, fmt.Errorf("%w: empty or oversized URI", ErrMalformed)
	}
	if !strings.HasPrefix(trimmed, URIPrefix) {
		return nil, fmt.Errorf("%w: unsupported invitation scheme or version", ErrMalformed)
	}

	encoded := strings.TrimPrefix(trimmed, URIPrefix)
	if encoded == "" {
		return nil, fmt.Errorf("%w: missing invitation payload", ErrMalformed)
	}

	rawJSON, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: malformed base64url payload", ErrMalformed)
	}

	var payload Payload
	dec := json.NewDecoder(bytes.NewReader(rawJSON))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		return nil, fmt.Errorf("%w: malformed JSON payload", ErrMalformed)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: trailing data in payload", ErrMalformed)
	}

	if payload.Version != Version {
		return nil, fmt.Errorf("%w: unsupported payload version %d", ErrMalformed, payload.Version)
	}
	if strings.TrimSpace(payload.ShareID) == "" || len(payload.ShareID) > 128 {
		return nil, fmt.Errorf("%w: invalid share_id", ErrMalformed)
	}
	hostPeerID, err := peer.Decode(payload.HostPeerID)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid host_peer_id", ErrMalformed)
	}

	secretBytes, err := base64.RawURLEncoding.DecodeString(payload.Secret)
	if err != nil || len(secretBytes) != SecretBytes {
		return nil, fmt.Errorf("%w: invalid secret material", ErrMalformed)
	}

	if len(payload.Addrs) > MaxAddrs {
		return nil, fmt.Errorf("%w: too many addresses", ErrMalformed)
	}
	addrs := make([]ma.Multiaddr, 0, len(payload.Addrs))
	for _, s := range payload.Addrs {
		m, err := ma.NewMultiaddr(s)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid multiaddr", ErrMalformed)
		}
		addrs = append(addrs, m)
	}

	if len(payload.Name) > MaxNameLength {
		return nil, fmt.Errorf("%w: share name too long", ErrMalformed)
	}

	if now.IsZero() {
		now = time.Now().UTC()
	}
	if payload.ExpiresAt <= 0 || !now.Before(payload.ExpiresTime()) {
		return nil, ErrExpired
	}

	return &ParsedInvite{
		Payload:     payload,
		HostPeerID:  hostPeerID,
		Addrs:       addrs,
		SecretBytes: secretBytes,
	}, nil
}

// Authorizer validates incoming stream authorization requests on the host.
type Authorizer struct {
	shareID       string
	hostPeerID    peer.ID
	secret        []byte
	expiresAt     time.Time
	singleVisitor bool
	allowedPeers  map[peer.ID]struct{}

	revoked      atomic.Bool
	mu           sync.Mutex
	boundVisitor peer.ID
	usedNonces   map[string]time.Time
}

// AuthorizerConfig configures host-side share authorization.
type AuthorizerConfig struct {
	ShareID       string
	HostPeerID    peer.ID
	Secret        []byte
	ExpiresAt     time.Time
	SingleVisitor bool
	AllowedPeers  []peer.ID
}

// NewAuthorizer creates a thread-safe Authorizer for one active share.
func NewAuthorizer(cfg AuthorizerConfig) (*Authorizer, error) {
	if cfg.ShareID == "" || cfg.HostPeerID == "" || len(cfg.Secret) != SecretBytes {
		return nil, fmt.Errorf("invalid authorizer configuration")
	}
	allowed := make(map[peer.ID]struct{}, len(cfg.AllowedPeers))
	for _, p := range cfg.AllowedPeers {
		if p != "" {
			allowed[p] = struct{}{}
		}
	}
	secretCopy := make([]byte, len(cfg.Secret))
	copy(secretCopy, cfg.Secret)

	return &Authorizer{
		shareID:       cfg.ShareID,
		hostPeerID:    cfg.HostPeerID,
		secret:        secretCopy,
		expiresAt:     cfg.ExpiresAt,
		singleVisitor: cfg.SingleVisitor,
		allowedPeers:  allowed,
		usedNonces:    make(map[string]time.Time),
	}, nil
}

// Revoke immediately invalidates future authorization checks for this share.
func (a *Authorizer) Revoke() {
	a.revoked.Store(true)
}

// IsRevoked reports whether the share has been revoked.
func (a *Authorizer) IsRevoked() bool {
	return a.revoked.Load()
}

// ShareID returns the scoped share identifier.
func (a *Authorizer) ShareID() string {
	return a.shareID
}

// Authorize verifies expiry, revocation, peer allow-list, single-visitor binding,
// nonce uniqueness, and constant-time HMAC proof.
func (a *Authorizer) Authorize(visitor peer.ID, shareID, expectedNonce, gotNonce, op, gotProof string, now time.Time) error {
	if a.revoked.Load() {
		return ErrRevoked
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if !now.Before(a.expiresAt) {
		return ErrExpired
	}
	if shareID != a.shareID {
		return ErrWrongShare
	}
	if visitor == "" {
		return ErrUnauthorized
	}
	if len(a.allowedPeers) > 0 {
		if _, ok := a.allowedPeers[visitor]; !ok {
			return ErrUnauthorized
		}
	}
	if expectedNonce == "" || gotNonce == "" || gotNonce != expectedNonce {
		return ErrUnauthorized
	}

	expectedProof := ComputeProof(a.secret, a.shareID, a.hostPeerID, visitor, expectedNonce, op)
	gotBytes, err1 := base64.RawURLEncoding.DecodeString(gotProof)
	expBytes, err2 := base64.RawURLEncoding.DecodeString(expectedProof)
	if err1 != nil || err2 != nil || !hmac.Equal(gotBytes, expBytes) {
		return ErrUnauthorized
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if a.revoked.Load() {
		return ErrRevoked
	}
	if a.singleVisitor && a.boundVisitor != "" && a.boundVisitor != visitor {
		return ErrAlreadyClaimed
	}
	if _, seen := a.usedNonces[expectedNonce]; seen {
		return ErrReplay
	}
	if len(a.usedNonces) >= maxTrackedNonces {
		cutoff := now.Add(-2 * time.Minute)
		for k, ts := range a.usedNonces {
			if ts.Before(cutoff) {
				delete(a.usedNonces, k)
			}
		}
		if len(a.usedNonces) >= maxTrackedNonces {
			clear(a.usedNonces)
		}
	}
	a.usedNonces[expectedNonce] = now
	if a.singleVisitor && a.boundVisitor == "" {
		a.boundVisitor = visitor
	}
	return nil
}
