package logging

import (
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strings"
)

const redactedValue = "[REDACTED]"

var inviteURIRegex = regexp.MustCompile(`tunnelx://invite/[^\s"'<>]+`)

var sensitiveKeyFragments = []string{
	"token",
	"secret",
	"private_key",
	"privkey",
	"priv_key",
	"proof",
	"invite",
	"authorization",
	"password",
}

// New creates a structured slog.Logger configured at the requested level that
// redacts invitation URIs, secrets, private keys, and authorization proofs.
func New(levelStr string, w io.Writer) (*slog.Logger, error) {
	if w == nil {
		w = io.Discard
	}
	level, err := ParseLevel(levelStr)
	if err != nil {
		return nil, err
	}
	handler := slog.NewTextHandler(w, &slog.HandlerOptions{
		Level:       level,
		ReplaceAttr: redactAttr,
	})
	return slog.New(handler), nil
}

// ParseLevel converts a string log level into slog.Level.
func ParseLevel(levelStr string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(levelStr)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("unknown log level %q", levelStr)
	}
}

// Redact replaces any embedded tunnelx://invite/... URI in s with a redacted placeholder.
func Redact(s string) string {
	return inviteURIRegex.ReplaceAllString(s, "tunnelx://invite/"+redactedValue)
}

func redactAttr(_ []string, a slog.Attr) slog.Attr {
	keyLower := strings.ToLower(a.Key)
	for _, frag := range sensitiveKeyFragments {
		if strings.Contains(keyLower, frag) {
			return slog.String(a.Key, redactedValue)
		}
	}
	if a.Value.Kind() == slog.KindString {
		return slog.String(a.Key, Redact(a.Value.String()))
	}
	if a.Value.Kind() == slog.KindAny {
		if err, ok := a.Value.Any().(error); ok && err != nil {
			return slog.String(a.Key, Redact(err.Error()))
		}
	}
	return a
}
