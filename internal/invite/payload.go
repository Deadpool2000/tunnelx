package invite

import (
	"errors"
	"time"
)

const (
	// Version is the current TunnelX invitation format version.
	Version = 1
	// URIPrefix is the versioned invitation URI prefix.
	URIPrefix = "tunnelx://invite/v1/"
	// MaxInviteURILength caps invitation input size before decoding.
	MaxInviteURILength = 8192
	// SecretBytes is the required cryptographic entropy length for share secrets.
	SecretBytes = 32
	// ShareIDBytes is the random byte length for share identifiers.
	ShareIDBytes = 16
	// MaxNameLength caps the optional human-readable share name.
	MaxNameLength = 64
	// MaxAddrs caps the number of multiaddresses embedded in an invitation.
	MaxAddrs = 16
)

var (
	// ErrMalformed indicates the invitation URI or payload is syntactically invalid.
	ErrMalformed = errors.New("invalid invitation")
	// ErrExpired indicates the invitation has passed its expiry time.
	ErrExpired = errors.New("invitation expired")
	// ErrRevoked indicates the host revoked the active share.
	ErrRevoked = errors.New("invitation revoked")
	// ErrWrongShare indicates the request targeted an unknown or mismatched share ID.
	ErrWrongShare = errors.New("wrong share ID")
	// ErrUnauthorized indicates cryptographic proof or peer allow-list validation failed.
	ErrUnauthorized = errors.New("unauthorized peer or proof")
	// ErrAlreadyClaimed indicates a single-visitor invitation is already bound to another peer.
	ErrAlreadyClaimed = errors.New("invitation already claimed by another peer")
	// ErrReplay indicates a duplicate handshake nonce was presented.
	ErrReplay = errors.New("replayed handshake nonce")
)

// Payload represents the decoded fields of a v1 TunnelX invitation.
type Payload struct {
	Version    int      `json:"v"`
	ShareID    string   `json:"share_id"`
	HostPeerID string   `json:"host_peer_id"`
	Addrs      []string `json:"addrs,omitempty"`
	ExpiresAt  int64    `json:"expires_at"`
	Secret     string   `json:"secret"`
	Name       string   `json:"name,omitempty"`
}

// ExpiresTime returns ExpiresAt as a UTC time.Time.
func (p Payload) ExpiresTime() time.Time {
	return time.Unix(p.ExpiresAt, 0).UTC()
}
