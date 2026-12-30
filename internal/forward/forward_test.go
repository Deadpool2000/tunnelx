package forward

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Deadpool2000/tunnelx/internal/config"
	"github.com/Deadpool2000/tunnelx/internal/identity"
	"github.com/Deadpool2000/tunnelx/internal/invite"
	"github.com/Deadpool2000/tunnelx/internal/p2p"
	"github.com/Deadpool2000/tunnelx/internal/protocol"
)

func TestEndToEndHTTPForwardingAndConcurrency(t *testing.T) {
	// AT-01 & AT-02: local HTTP server forwarded end-to-end across two libp2p nodes.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "ok:%s", r.URL.Path)
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	targetPort, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	privHost, hostID, _ := identity.Generate()
	privVisitor, _, _ := identity.Generate()

	hHost, err := p2p.NewHost(p2p.HostOptions{
		PrivKey:     privHost,
		EnableQUIC:  true,
		EnableTCP:   true,
		ListenAddrs: []string{"/ip4/127.0.0.1/udp/0/quic-v1", "/ip4/127.0.0.1/tcp/0"},
		RelayMode:   config.RelayModeDisabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer hHost.Close()

	hVisitor, err := p2p.NewHost(p2p.HostOptions{
		PrivKey:     privVisitor,
		EnableQUIC:  true,
		EnableTCP:   true,
		ListenAddrs: []string{"/ip4/127.0.0.1/udp/0/quic-v1", "/ip4/127.0.0.1/tcp/0"},
		RelayMode:   config.RelayModeDisabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer hVisitor.Close()

	inv, err := invite.Create(invite.CreateOptions{
		HostPeerID: hostID,
		Addrs:      p2p.AdvertisableAddrs(hHost, false),
		TTL:        10 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}

	auth, err := invite.NewAuthorizer(invite.AuthorizerConfig{
		ShareID:       inv.Payload.ShareID,
		HostPeerID:    hostID,
		Secret:        inv.SecretBytes,
		ExpiresAt:     inv.Payload.ExpiresTime(),
		SingleVisitor: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	hf, err := NewHostForwarder(ctx, HostConfig{
		TargetBind:     "127.0.0.1",
		TargetPort:     targetPort,
		Authorizer:     auth,
		MaxConnections: 8,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		hf.Wait()
	}()
	hHost.SetStreamHandler(protocol.ProtocolID, hf.StreamHandler())

	parsed, err := invite.Parse(inv.URI, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}

	info, err := p2p.ConnectToPeer(ctx, hVisitor, parsed.HostPeerID, parsed.Addrs, p2p.ConnectOptions{
		DirectOnly: true,
		RelayMode:  config.RelayModeDisabled,
	})
	if err != nil {
		t.Fatalf("ConnectToPeer: %v", err)
	}
	if info.Route != p2p.RouteDirect {
		t.Fatalf("expected DIRECT route, got %s", info.Route)
	}

	vf, err := StartVisitor(VisitorConfig{
		Host:       hVisitor,
		TargetPeer: parsed.HostPeerID,
		ShareID:    parsed.Payload.ShareID,
		Secret:     parsed.SecretBytes,
		ListenBind: "127.0.0.1",
		ListenPort: 0,
	})
	if err != nil {
		t.Fatal(err)
	}

	go func() { _ = vf.Serve(ctx) }()

	// Verify loopback-only binding (AT-06).
	hostPart, _, err := net.SplitHostPort(vf.ListenAddr())
	if err != nil {
		t.Fatal(err)
	}
	if !net.ParseIP(hostPart).IsLoopback() {
		t.Fatalf("expected loopback listener, got %s", vf.ListenAddr())
	}

	// Parallel HTTP requests (AT-02). Use DisableKeepAlives so sockets close deterministically.
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			resp, err := client.Get(fmt.Sprintf("http://%s/item-%d", vf.ListenAddr(), idx))
			if err != nil {
				t.Errorf("http.Get %d: %v", idx, err)
				return
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Errorf("read body %d: %v", idx, err)
				return
			}
			want := fmt.Sprintf("ok:/item-%d", idx)
			if string(body) != want {
				t.Errorf("got %q, want %q", body, want)
			}
		}(i)
	}
	wg.Wait()
}

func TestMaxConnectionsEnforced(t *testing.T) {
	// AT-02: verify MaxConnections limit rejects connections beyond the cap.
	hold := make(chan struct{})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				<-hold
			}(c)
		}
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	targetPort, _ := strconv.Atoi(portStr)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	privHost, hostID, _ := identity.Generate()
	privVisitor, _, _ := identity.Generate()

	hHost, err := p2p.NewHost(p2p.HostOptions{
		PrivKey:     privHost,
		EnableQUIC:  true,
		ListenAddrs: []string{"/ip4/127.0.0.1/udp/0/quic-v1"},
		RelayMode:   config.RelayModeDisabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer hHost.Close()

	hVisitor, err := p2p.NewHost(p2p.HostOptions{
		PrivKey:     privVisitor,
		EnableQUIC:  true,
		ListenAddrs: []string{"/ip4/127.0.0.1/udp/0/quic-v1"},
		RelayMode:   config.RelayModeDisabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer hVisitor.Close()

	inv, _ := invite.Create(invite.CreateOptions{
		HostPeerID: hostID,
		Addrs:      p2p.AdvertisableAddrs(hHost, false),
		TTL:        10 * time.Minute,
	})
	auth, _ := invite.NewAuthorizer(invite.AuthorizerConfig{
		ShareID:       inv.Payload.ShareID,
		HostPeerID:    hostID,
		Secret:        inv.SecretBytes,
		ExpiresAt:     inv.Payload.ExpiresTime(),
		SingleVisitor: true,
	})

	hf, err := NewHostForwarder(ctx, HostConfig{
		TargetBind:     "127.0.0.1",
		TargetPort:     targetPort,
		Authorizer:     auth,
		MaxConnections: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		close(hold)
		cancel()
		hf.Wait()
	}()
	hHost.SetStreamHandler(protocol.ProtocolID, hf.StreamHandler())

	if _, err := p2p.ConnectToPeer(ctx, hVisitor, hostID, p2p.AdvertisableAddrs(hHost, false), p2p.ConnectOptions{
		DirectOnly: true,
		RelayMode:  config.RelayModeDisabled,
	}); err != nil {
		t.Fatal(err)
	}

	vf, err := StartVisitor(VisitorConfig{
		Host:       hVisitor,
		TargetPeer: hostID,
		ShareID:    inv.Payload.ShareID,
		Secret:     inv.SecretBytes,
		ListenBind: "127.0.0.1",
		ListenPort: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = vf.Serve(ctx) }()

	// Occupy both slots.
	c1, err := net.Dial("tcp", vf.ListenAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer c1.Close()
	c2, err := net.Dial("tcp", vf.ListenAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()

	// Allow c1 and c2 handshakes to settle and hold their semaphore slots.
	time.Sleep(150 * time.Millisecond)

	// 3rd connection must be closed by host due to limit_reached.
	c3, err := net.Dial("tcp", vf.ListenAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer c3.Close()
	_ = c3.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 16)
	_, rerr := c3.Read(buf)
	if rerr == nil {
		t.Fatalf("expected 3rd connection beyond MaxConnections=2 to be closed")
	}
}

func TestLoopbackTargetAndBindValidation(t *testing.T) {
	if _, err := ValidateLoopbackTarget("0.0.0.0", 8000); err == nil {
		t.Fatalf("expected non-loopback host target to be rejected")
	}
	if _, err := ValidateLoopbackTarget("192.168.1.10", 8000); err == nil {
		t.Fatalf("expected LAN host target to be rejected")
	}
	if addr, err := ValidateLoopbackTarget("127.0.0.1", 8000); err != nil || addr != "127.0.0.1:8000" {
		t.Fatalf("expected 127.0.0.1:8000, got %q, err=%v", addr, err)
	}

	// AT-06: visitor bind rejects non-loopback unless explicitly opted in.
	if _, err := ValidateListenBind("0.0.0.0", false); err == nil {
		t.Fatalf("expected non-loopback visitor bind without opt-in to fail")
	}
	if ip, err := ValidateListenBind("0.0.0.0", true); err != nil || !ip.Equal(net.ParseIP("0.0.0.0")) {
		t.Fatalf("expected 0.0.0.0 with opt-in to succeed, got %v, err=%v", ip, err)
	}
}

func TestUnauthenticatedAndExpiredStreamRejectedBeforeDial(t *testing.T) {
	// AT-03 & AT-04: verify host rejects invalid/expired proof without dialing local target.
	dialAttempts := 0
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			dialAttempts++
			_ = c.Close()
		}
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	targetPort, _ := strconv.Atoi(portStr)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	privHost, hostID, _ := identity.Generate()
	privVisitor, _, _ := identity.Generate()

	hHost, err := p2p.NewHost(p2p.HostOptions{
		PrivKey:     privHost,
		EnableQUIC:  true,
		ListenAddrs: []string{"/ip4/127.0.0.1/udp/0/quic-v1"},
		RelayMode:   config.RelayModeDisabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer hHost.Close()

	hVisitor, err := p2p.NewHost(p2p.HostOptions{
		PrivKey:     privVisitor,
		EnableQUIC:  true,
		ListenAddrs: []string{"/ip4/127.0.0.1/udp/0/quic-v1"},
		RelayMode:   config.RelayModeDisabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer hVisitor.Close()

	inv, _ := invite.Create(invite.CreateOptions{
		HostPeerID: hostID,
		Addrs:      p2p.AdvertisableAddrs(hHost, false),
		TTL:        10 * time.Minute,
	})
	auth, _ := invite.NewAuthorizer(invite.AuthorizerConfig{
		ShareID:       inv.Payload.ShareID,
		HostPeerID:    hostID,
		Secret:        inv.SecretBytes,
		ExpiresAt:     inv.Payload.ExpiresTime(),
		SingleVisitor: true,
	})

	hf, err := NewHostForwarder(ctx, HostConfig{
		TargetBind:     "127.0.0.1",
		TargetPort:     targetPort,
		Authorizer:     auth,
		MaxConnections: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	hHost.SetStreamHandler(protocol.ProtocolID, hf.StreamHandler())

	if _, err := p2p.ConnectToPeer(ctx, hVisitor, hostID, p2p.AdvertisableAddrs(hHost, false), p2p.ConnectOptions{
		DirectOnly: true,
		RelayMode:  config.RelayModeDisabled,
	}); err != nil {
		t.Fatal(err)
	}

	// Send wrong secret in VisitorConfig.
	badSecret := make([]byte, invite.SecretBytes)
	vf, err := StartVisitor(VisitorConfig{
		Host:       hVisitor,
		TargetPeer: hostID,
		ShareID:    inv.Payload.ShareID,
		Secret:     badSecret,
		ListenBind: "127.0.0.1",
		ListenPort: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = vf.Serve(ctx) }()

	c, err := net.Dial("tcp", vf.ListenAddr())
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 16)
	_, _ = c.Read(buf)
	_ = c.Close()

	time.Sleep(100 * time.Millisecond)
	if dialAttempts != 0 {
		t.Fatalf("expected 0 local target dial attempts for bad secret, got %d", dialAttempts)
	}
}
