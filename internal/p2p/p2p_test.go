package p2p

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
	"github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/client"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/Deadpool2000/tunnelx/internal/config"
	"github.com/Deadpool2000/tunnelx/internal/identity"
)

func TestHostDirectQUICAndTCPClassification(t *testing.T) {
	for _, tc := range []struct {
		name      string
		quic      bool
		tcp       bool
		wantTrans string
	}{
		{name: "QUIC", quic: true, tcp: false, wantTrans: "QUIC"},
		{name: "TCP", quic: false, tcp: true, wantTrans: "TCP"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			priv1, _, _ := identity.Generate()
			priv2, _, _ := identity.Generate()

			var addrs []string
			if tc.quic {
				addrs = append(addrs, "/ip4/127.0.0.1/udp/0/quic-v1")
			}
			if tc.tcp {
				addrs = append(addrs, "/ip4/127.0.0.1/tcp/0")
			}

			h1, err := NewHost(HostOptions{
				PrivKey:     priv1,
				EnableQUIC:  tc.quic,
				EnableTCP:   tc.tcp,
				ListenAddrs: addrs,
				RelayMode:   config.RelayModeDisabled,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer h1.Close()

			h2, err := NewHost(HostOptions{
				PrivKey:     priv2,
				EnableQUIC:  tc.quic,
				EnableTCP:   tc.tcp,
				ListenAddrs: addrs,
				RelayMode:   config.RelayModeDisabled,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer h2.Close()

			const pid = protocol.ID("/tunnelx/test/1.0.0")
			h1.SetStreamHandler(pid, func(s network.Stream) {
				defer s.Close()
				_, _ = io.Copy(s, s)
			})

			info, err := ConnectToPeer(ctx, h2, h1.ID(), AdvertisableAddrs(h1, false), ConnectOptions{
				DirectOnly: true,
				RelayMode:  config.RelayModeDisabled,
			})
			if err != nil {
				t.Fatalf("ConnectToPeer failed: %v", err)
			}
			if info.Route != RouteDirect {
				t.Fatalf("expected DIRECT route, got %s", info.Route)
			}
			if info.Transport != tc.wantTrans {
				t.Fatalf("expected transport %s, got %s", tc.wantTrans, info.Transport)
			}

			s, sInfo, err := OpenStream(ctx, h2, h1.ID(), pid, false)
			if err != nil {
				t.Fatalf("OpenStream failed: %v", err)
			}
			defer s.Close()
			if sInfo.Route != RouteDirect {
				t.Fatalf("expected DIRECT stream, got %s", sInfo.Route)
			}

			want := []byte("ping-pong")
			if _, err := s.Write(want); err != nil {
				t.Fatal(err)
			}
			if err := s.CloseWrite(); err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(s)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(want) {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

func TestConnectToPeerRejectsWrongPeerID(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	priv1, _, _ := identity.Generate()
	priv2, _, _ := identity.Generate()
	_, wrongID, _ := identity.Generate()

	h1, err := NewHost(HostOptions{
		PrivKey:     priv1,
		EnableQUIC:  true,
		ListenAddrs: []string{"/ip4/127.0.0.1/udp/0/quic-v1"},
		RelayMode:   config.RelayModeDisabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h1.Close()

	h2, err := NewHost(HostOptions{
		PrivKey:     priv2,
		EnableQUIC:  true,
		ListenAddrs: []string{"/ip4/127.0.0.1/udp/0/quic-v1"},
		RelayMode:   config.RelayModeDisabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h2.Close()

	_, err = ConnectToPeer(ctx, h2, wrongID, AdvertisableAddrs(h1, false), ConnectOptions{
		DirectOnly: true,
		RelayMode:  config.RelayModeDisabled,
	})
	if err == nil {
		t.Fatalf("expected error connecting to wrong Peer ID")
	}
}

func TestNoSilentRelayOverCircuitRelay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	privRelay, _, _ := identity.Generate()
	privHost, _, _ := identity.Generate()
	privVisitor, _, _ := identity.Generate()

	// Simulated third-party Circuit Relay v2 node (used only in tests for AT-08).
	relayHost, err := libp2p.New(
		libp2p.Identity(privRelay),
		libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"),
		libp2p.EnableRelayService(),
		libp2p.ForceReachabilityPublic(),
		libp2p.DisableMetrics(),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer relayHost.Close()

	relayInfo := peer.AddrInfo{ID: relayHost.ID(), Addrs: relayHost.Addrs()}

	targetHost, err := NewHost(HostOptions{
		PrivKey:     privHost,
		EnableTCP:   true,
		ListenAddrs: []string{"/ip4/127.0.0.1/tcp/0"},
		RelayMode:   config.RelayModeCoordinationOnly,
		RelayPeers:  []peer.AddrInfo{relayInfo},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer targetHost.Close()

	if err := targetHost.Connect(ctx, relayInfo); err != nil {
		t.Fatalf("targetHost connect to relay: %v", err)
	}
	if _, err := client.Reserve(ctx, targetHost, relayInfo); err != nil {
		t.Fatalf("targetHost reserve on relay: %v", err)
	}

	// Construct ONLY a /p2p-circuit address for targetHost so no direct address is given.
	circuitAddr, err := ma.NewMultiaddr(relayHost.Addrs()[0].String() + "/p2p/" + relayHost.ID().String() + "/p2p-circuit/p2p/" + targetHost.ID().String())
	if err != nil {
		t.Fatal(err)
	}

	visitorHost, err := NewHost(HostOptions{
		PrivKey:     privVisitor,
		EnableTCP:   true,
		ListenAddrs: []string{"/ip4/127.0.0.1/tcp/0"},
		RelayMode:   config.RelayModeCoordinationOnly,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer visitorHost.Close()

	// With DirectOnly=true and AllowRelayedAppData=false, ConnectToPeer must refuse
	// to use the relayed path for application traffic once direct upgrade doesn't happen.
	_, err = ConnectToPeer(ctx, visitorHost, targetHost.ID(), []ma.Multiaddr{circuitAddr}, ConnectOptions{
		DirectOnly:          true,
		AllowRelayedAppData: false,
		RelayMode:           config.RelayModeCoordinationOnly,
		DirectUpgradeWait:   300 * time.Millisecond,
	})
	if !errors.Is(err, ErrDirectRequired) {
		t.Fatalf("expected ErrDirectRequired when only relay path exists, got: %v", err)
	}
}
