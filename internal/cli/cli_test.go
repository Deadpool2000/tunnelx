package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Deadpool2000/tunnelx/internal/identity"
	"github.com/Deadpool2000/tunnelx/internal/invite"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func writeTestConfig(t *testing.T, dir string) string {
	t.Helper()
	cfgPath := filepath.Join(dir, "config.yaml")
	idPath := filepath.Join(dir, "identity.key")
	content := fmt.Sprintf("identity:\n  path: %q\nnetwork:\n  mdns: false\n", idPath)
	if err := os.WriteFile(cfgPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return cfgPath
}

func TestIdentityConfigPathAndVersionCommands(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)

	var out, errOut bytes.Buffer
	cmd := NewRootCommand(VersionInfo{Version: "0.1.0-test", Commit: "abc123", BuildDate: "2026-12-30"}, &out, &errOut)
	cmd.SetArgs([]string{"version"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("version failed: %v", err)
	}
	if !strings.Contains(out.String(), "tunnelx 0.1.0-test") {
		t.Fatalf("unexpected version output: %s", out.String())
	}

	out.Reset()
	cmd = NewRootCommand(VersionInfo{Version: "0.1.0-test"}, &out, &errOut)
	cmd.SetArgs([]string{"config", "path"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("config path failed: %v", err)
	}
	if !strings.Contains(out.String(), "config.yaml") {
		t.Fatalf("unexpected config path output: %s", out.String())
	}

	out.Reset()
	cmd = NewRootCommand(VersionInfo{Version: "0.1.0-test"}, &out, &errOut)
	cmd.SetArgs([]string{"identity"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("identity failed: %v", err)
	}
	if !strings.Contains(out.String(), "Peer ID:") || !strings.Contains(out.String(), "identity.key") {
		t.Fatalf("unexpected identity output: %s", out.String())
	}
}

func TestShareFailsWhenLocalPortUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()

	cfgPath := writeTestConfig(t, t.TempDir())
	var out, errOut bytes.Buffer
	cmd := NewRootCommand(VersionInfo{Version: "0.1.0-test"}, &out, &errOut)
	cmd.SetArgs([]string{"--config", cfgPath, "share", port})
	err = cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "Cannot reach local service") {
		t.Fatalf("expected unreachable local service error, got: %v", err)
	}
}

func TestConnectRejectsExpiredAndMalformedInvites(t *testing.T) {
	cfgPath := writeTestConfig(t, t.TempDir())
	var out, errOut bytes.Buffer

	cmd := NewRootCommand(VersionInfo{Version: "0.1.0-test"}, &out, &errOut)
	cmd.SetArgs([]string{"--config", cfgPath, "connect", "tunnelx://invite/v1/not-valid"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "Invalid invitation") {
		t.Fatalf("expected malformed invite error, got: %v", err)
	}

	_, hostID, _ := identity.Generate()
	expired, err := invite.Create(invite.CreateOptions{
		HostPeerID: hostID,
		TTL:        time.Second,
		Now:        time.Now().UTC().Add(-time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}

	cmd = NewRootCommand(VersionInfo{Version: "0.1.0-test"}, &out, &errOut)
	cmd.SetArgs([]string{"--config", cfgPath, "connect", expired.URI})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expected expired invite error, got: %v", err)
	}
}

func TestShareAndConnectRejectNonLoopbackWithoutFlag(t *testing.T) {
	cfgPath := writeTestConfig(t, t.TempDir())
	var out, errOut bytes.Buffer

	cmd := NewRootCommand(VersionInfo{Version: "0.1.0-test"}, &out, &errOut)
	cmd.SetArgs([]string{"--config", cfgPath, "share", "8000", "--bind", "0.0.0.0"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "--allow-non-loopback") {
		t.Fatalf("expected non-loopback rejection on share, got: %v", err)
	}

	_, hostID, _ := identity.Generate()
	inv, _ := invite.Create(invite.CreateOptions{HostPeerID: hostID, TTL: 5 * time.Minute})

	cmd = NewRootCommand(VersionInfo{Version: "0.1.0-test"}, &out, &errOut)
	cmd.SetArgs([]string{"--config", cfgPath, "connect", inv.URI, "--local-bind", "0.0.0.0"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "--allow-non-loopback") {
		t.Fatalf("expected non-loopback rejection on connect, got: %v", err)
	}
}

func TestShareAndConnectEndToEndCLI(t *testing.T) {
	// AT-01, AT-07, AT-09, AT-12: Full CLI share -> connect -> HTTP request -> verbose redaction -> clean shutdown.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "hello-from-cli-e2e")
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	hostCfgPath := writeTestConfig(t, t.TempDir())
	visitorCfgPath := writeTestConfig(t, t.TempDir())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var shareOut, shareErr syncBuffer
	shareCmd := NewRootCommand(VersionInfo{Version: "0.1.0-test"}, &shareOut, &shareErr)
	shareCmd.SetArgs([]string{"--config", hostCfgPath, "--verbose", "share", u.Port(), "--expires", "2m"})

	shareDone := make(chan error, 1)
	go func() {
		shareDone <- shareCmd.ExecuteContext(ctx)
	}()

	inviteRe := regexp.MustCompile(`tunnelx://invite/v1/[A-Za-z0-9_-]+`)
	var inviteURI string
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if m := inviteRe.FindString(shareOut.String()); m != "" {
			inviteURI = m
			break
		}
		select {
		case err := <-shareDone:
			t.Fatalf("share exited prematurely: err=%v, out=%s, errOut=%s", err, shareOut.String(), shareErr.String())
		case <-time.After(50 * time.Millisecond):
		}
	}
	if inviteURI == "" {
		t.Fatalf("timed out waiting for invite URI; shareOut=%s", shareOut.String())
	}

	var connOut, connErr syncBuffer
	connCmd := NewRootCommand(VersionInfo{Version: "0.1.0-test"}, &connOut, &connErr)
	connCmd.SetArgs([]string{"--config", visitorCfgPath, "--verbose", "connect", inviteURI})

	connDone := make(chan error, 1)
	go func() {
		connDone <- connCmd.ExecuteContext(ctx)
	}()

	addrRe := regexp.MustCompile(`127\.0\.0\.1:\d+`)
	var localAddr string
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if m := addrRe.FindString(connOut.String()); m != "" && strings.Contains(connOut.String(), "Forwarding traffic") {
			localAddr = m
			break
		}
		select {
		case err := <-connDone:
			t.Fatalf("connect exited prematurely: err=%v, out=%s, errOut=%s", err, connOut.String(), connErr.String())
		case <-time.After(50 * time.Millisecond):
		}
	}
	if localAddr == "" {
		t.Fatalf("timed out waiting for visitor local addr; connOut=%s", connOut.String())
	}
	if !strings.Contains(connOut.String(), "Route:     DIRECT") {
		t.Fatalf("expected Route: DIRECT in output:\n%s", connOut.String())
	}

	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	resp, err := client.Get("http://" + localAddr + "/")
	if err != nil {
		t.Fatalf("HTTP GET via forwarded port failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(body) != "hello-from-cli-e2e" {
		t.Fatalf("unexpected HTTP body: %q", string(body))
	}

	// Clean shutdown (AT-09).
	cancel()
	if err := <-connDone; err != nil {
		t.Fatalf("connect shutdown error: %v", err)
	}
	if err := <-shareDone; err != nil {
		t.Fatalf("share shutdown error: %v", err)
	}

	// AT-12: Verify verbose logs did not leak the invite URI or secret.
	parsed, err := invite.Parse(inviteURI, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	for _, logs := range []string{shareErr.String(), connErr.String()} {
		if strings.Contains(logs, parsed.Payload.Secret) {
			t.Fatalf("verbose logs leaked invite secret")
		}
	}
}
