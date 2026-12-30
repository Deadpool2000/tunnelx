package protocol

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Challenge is sent by the host immediately after accepting a stream.
type Challenge struct {
	Version int    `json:"v"`
	Nonce   string `json:"nonce"`
}

// OpenRequest is sent by the visitor to authorize and open a TCP stream.
type OpenRequest struct {
	Version    int    `json:"v"`
	ShareID    string `json:"share_id"`
	Op         string `json:"op"`
	Nonce      string `json:"nonce"`
	Proof      string `json:"proof"`
	ClientName string `json:"client_name,omitempty"`
}

// OpenResponse is sent by the host after authorization and local dial validation.
type OpenResponse struct {
	Version int    `json:"v"`
	OK      bool   `json:"ok"`
	Code    string `json:"code,omitempty"`
	Error   string `json:"error,omitempty"`
}

// NewNonce generates a cryptographically random challenge nonce.
func NewNonce() (string, error) {
	buf := make([]byte, NonceBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// WriteMessage writes a length-prefixed JSON control message bounded by MaxControlMessageBytes.
func WriteMessage(w io.Writer, msg any) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal control message: %w", err)
	}
	if len(payload) == 0 || len(payload) > MaxControlMessageBytes {
		return fmt.Errorf("control message size %d exceeds bounds [1, %d]", len(payload), MaxControlMessageBytes)
	}
	var hdr [2]byte
	binary.BigEndian.PutUint16(hdr[:], uint16(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return fmt.Errorf("write control header: %w", err)
	}
	if _, err := w.Write(payload); err != nil {
		return fmt.Errorf("write control payload: %w", err)
	}
	return nil
}

// ReadMessage reads a bounded length-prefixed JSON control message into dst.
func ReadMessage(r io.Reader, dst any) error {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return fmt.Errorf("read control header: %w", err)
	}
	n := int(binary.BigEndian.Uint16(hdr[:]))
	if n == 0 || n > MaxControlMessageBytes {
		return fmt.Errorf("control message size %d exceeds bounds [1, %d]", n, MaxControlMessageBytes)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return fmt.Errorf("read control payload: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(buf))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("decode control message: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("unexpected trailing data in control message")
	}
	return nil
}

// ValidateOpenRequest checks structural bounds and version/op constraints.
func ValidateOpenRequest(req OpenRequest) error {
	if req.Version != Version {
		return fmt.Errorf("unsupported protocol version %d", req.Version)
	}
	if req.Op != OpOpenTCPStream {
		return fmt.Errorf("unsupported operation %q", req.Op)
	}
	if req.ShareID == "" || len(req.ShareID) > 128 {
		return fmt.Errorf("invalid share_id")
	}
	if req.Nonce == "" || len(req.Nonce) > 128 {
		return fmt.Errorf("invalid nonce")
	}
	if req.Proof == "" || len(req.Proof) > 128 {
		return fmt.Errorf("invalid proof")
	}
	if len(req.ClientName) > MaxClientNameBytes {
		return fmt.Errorf("client_name exceeds %d bytes", MaxClientNameBytes)
	}
	return nil
}
