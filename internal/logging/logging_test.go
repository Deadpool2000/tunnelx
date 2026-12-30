package logging

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestLoggerRedactsSecretsAndInvites(t *testing.T) {
	var buf bytes.Buffer
	log, err := New("debug", &buf)
	if err != nil {
		t.Fatalf("New logger failed: %v", err)
	}

	rawInvite := "tunnelx://invite/v1/supersecretpayload123456"
	rawSecret := "my-raw-secret-value"
	rawProof := "deadbeefproof"

	log.Info("connecting",
		"invite", rawInvite,
		"token_secret", rawSecret,
		"auth_proof", rawProof,
		"msg", "parsed "+rawInvite,
		"err", errors.New("failed on "+rawInvite),
	)

	out := buf.String()
	for _, leaked := range []string{"supersecretpayload123456", rawSecret, rawProof} {
		if strings.Contains(out, leaked) {
			t.Fatalf("log output leaked sensitive value %q: %s", leaked, out)
		}
	}
	if !strings.Contains(out, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] marker in log output: %s", out)
	}
}
