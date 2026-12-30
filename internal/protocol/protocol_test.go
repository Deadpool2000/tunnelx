package protocol

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func TestRoundTripControlMessages(t *testing.T) {
	nonce, err := NewNonce()
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	want := Challenge{Version: Version, Nonce: nonce}
	if err := WriteMessage(&buf, want); err != nil {
		t.Fatalf("WriteMessage failed: %v", err)
	}
	var got Challenge
	if err := ReadMessage(&buf, &got); err != nil {
		t.Fatalf("ReadMessage failed: %v", err)
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestReadMessageRejectsOversizedAndMalformed(t *testing.T) {
	var hdr [2]byte
	binary.BigEndian.PutUint16(hdr[:], MaxControlMessageBytes+1)
	var out Challenge
	if err := ReadMessage(bytes.NewReader(hdr[:]), &out); err == nil {
		t.Fatalf("expected oversized frame to be rejected")
	}

	var zeroHdr [2]byte
	if err := ReadMessage(bytes.NewReader(zeroHdr[:]), &out); err == nil {
		t.Fatalf("expected zero-length frame to be rejected")
	}

	// Unknown JSON field must be rejected.
	raw := []byte(`{"v":1,"nonce":"abc","extra":123}`)
	var buf bytes.Buffer
	binary.BigEndian.PutUint16(hdr[:], uint16(len(raw)))
	buf.Write(hdr[:])
	buf.Write(raw)
	if err := ReadMessage(&buf, &out); err == nil {
		t.Fatalf("expected unknown field to be rejected")
	}
}

func TestValidateOpenRequest(t *testing.T) {
	valid := OpenRequest{
		Version:    Version,
		ShareID:    "share-1",
		Op:         OpOpenTCPStream,
		Nonce:      "nonce-1",
		Proof:      "proof-1",
		ClientName: "cli",
	}
	if err := ValidateOpenRequest(valid); err != nil {
		t.Fatalf("valid request failed: %v", err)
	}

	badOp := valid
	badOp.Op = "exec_shell"
	if err := ValidateOpenRequest(badOp); err == nil {
		t.Fatalf("expected unsupported op to fail")
	}

	oversizedName := valid
	oversizedName.ClientName = strings.Repeat("a", MaxClientNameBytes+1)
	if err := ValidateOpenRequest(oversizedName); err == nil {
		t.Fatalf("expected oversized client_name to fail")
	}
}
