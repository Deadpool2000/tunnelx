package invite

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

// CreateOptions configures invitation generation.
type CreateOptions struct {
	HostPeerID peer.ID
	Addrs      []ma.Multiaddr
	TTL        time.Duration
	Name       string
	Now        time.Time
}

// Invite holds a generated invitation URI and its decoded payload.
type Invite struct {
	URI         string
	Payload     Payload
	SecretBytes []byte
}

// Create generates a cryptographically random, expiring v1 TunnelX invitation.
func Create(opts CreateOptions) (*Invite, error) {
	if opts.HostPeerID == "" {
		return nil, fmt.Errorf("host peer ID is required")
	}
	if opts.TTL <= 0 {
		return nil, fmt.Errorf("invitation TTL must be positive")
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	shareIDRaw := make([]byte, ShareIDBytes)
	if _, err := rand.Read(shareIDRaw); err != nil {
		return nil, fmt.Errorf("generate share ID: %w", err)
	}
	secretRaw := make([]byte, SecretBytes)
	if _, err := rand.Read(secretRaw); err != nil {
		return nil, fmt.Errorf("generate secret: %w", err)
	}

	addrStrs := make([]string, 0, len(opts.Addrs))
	seen := make(map[string]struct{}, len(opts.Addrs))
	for _, a := range opts.Addrs {
		if a == nil {
			continue
		}
		s := a.String()
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		addrStrs = append(addrStrs, s)
		if len(addrStrs) >= MaxAddrs {
			break
		}
	}

	name := strings.TrimSpace(opts.Name)
	if len(name) > MaxNameLength {
		name = name[:MaxNameLength]
	}

	payload := Payload{
		Version:    Version,
		ShareID:    base64.RawURLEncoding.EncodeToString(shareIDRaw),
		HostPeerID: opts.HostPeerID.String(),
		Addrs:      addrStrs,
		ExpiresAt:  now.Add(opts.TTL).Unix(),
		Secret:     base64.RawURLEncoding.EncodeToString(secretRaw),
		Name:       name,
	}

	rawJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode invitation payload: %w", err)
	}
	uri := URIPrefix + base64.RawURLEncoding.EncodeToString(rawJSON)
	if len(uri) > MaxInviteURILength {
		return nil, fmt.Errorf("encoded invitation exceeds maximum length (%d bytes)", MaxInviteURILength)
	}

	return &Invite{
		URI:         uri,
		Payload:     payload,
		SecretBytes: secretRaw,
	}, nil
}

// ComputeProof computes a domain-separated HMAC-SHA256 authorization proof
// bound to the share ID, authenticated peer IDs, per-stream nonce, and operation.
func ComputeProof(secret []byte, shareID string, hostPeerID, visitorPeerID peer.ID, nonce, op string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("tunnelx-auth-v1\n"))
	mac.Write([]byte(shareID))
	mac.Write([]byte{'\n'})
	mac.Write([]byte(hostPeerID.String()))
	mac.Write([]byte{'\n'})
	mac.Write([]byte(visitorPeerID.String()))
	mac.Write([]byte{'\n'})
	mac.Write([]byte(nonce))
	mac.Write([]byte{'\n'})
	mac.Write([]byte(op))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
