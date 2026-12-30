package p2p

import (
	"fmt"
	"strings"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/muxer/yamux"
	"github.com/libp2p/go-libp2p/p2p/security/noise"
	tls "github.com/libp2p/go-libp2p/p2p/security/tls"
	quic "github.com/libp2p/go-libp2p/p2p/transport/quic"
	"github.com/libp2p/go-libp2p/p2p/transport/tcp"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/Deadpool2000/tunnelx/internal/config"
)

// HostOptions configures a TunnelX libp2p host.
type HostOptions struct {
	PrivKey            crypto.PrivKey
	EnableQUIC         bool
	EnableTCP          bool
	ListenAddrs        []string
	RelayMode          string
	RelayPeers         []peer.AddrInfo
	EnableHolePunching bool
	DialTimeout        time.Duration
}

// NewHost builds a configured go-libp2p Host with QUIC and/or TCP transports,
// TLS 1.3 and Noise security, yamux multiplexing, and explicit relay/hole-punch policy.
func NewHost(opts HostOptions) (host.Host, error) {
	if opts.PrivKey == nil {
		return nil, fmt.Errorf("private key is required")
	}
	if !opts.EnableQUIC && !opts.EnableTCP {
		return nil, fmt.Errorf("at least one transport (QUIC or TCP) must be enabled")
	}

	relayMode := opts.RelayMode
	if relayMode == "" {
		relayMode = config.RelayModeDisabled
	}

	libp2pOpts := []libp2p.Option{
		libp2p.Identity(opts.PrivKey),
		libp2p.Security(tls.ID, tls.New),
		libp2p.Security(noise.ID, noise.New),
		libp2p.Muxer(yamux.ID, yamux.DefaultTransport),
		libp2p.UserAgent("tunnelx/0.1"),
		libp2p.DisableMetrics(),
	}

	if opts.DialTimeout > 0 {
		libp2pOpts = append(libp2pOpts, libp2p.WithDialTimeout(opts.DialTimeout))
	}

	listenAddrs := append([]string(nil), opts.ListenAddrs...)
	if opts.EnableQUIC {
		libp2pOpts = append(libp2pOpts, libp2p.Transport(quic.NewTransport))
		if len(opts.ListenAddrs) == 0 {
			listenAddrs = append(listenAddrs,
				"/ip4/0.0.0.0/udp/0/quic-v1",
				"/ip6/::/udp/0/quic-v1",
			)
		}
	}
	if opts.EnableTCP {
		libp2pOpts = append(libp2pOpts, libp2p.Transport(tcp.NewTCPTransport))
		if len(opts.ListenAddrs) == 0 {
			listenAddrs = append(listenAddrs,
				"/ip4/0.0.0.0/tcp/0",
				"/ip6/::/tcp/0",
			)
		}
	}

	libp2pOpts = append(libp2pOpts, libp2p.ListenAddrStrings(listenAddrs...))

	switch relayMode {
	case config.RelayModeDisabled:
		libp2pOpts = append(libp2pOpts, libp2p.DisableRelay())
	case config.RelayModeCoordinationOnly, config.RelayModeFallback:
		libp2pOpts = append(libp2pOpts, libp2p.EnableRelay())
		if opts.EnableHolePunching {
			libp2pOpts = append(libp2pOpts, libp2p.EnableHolePunching())
		}
		if len(opts.RelayPeers) > 0 {
			libp2pOpts = append(libp2pOpts, libp2p.EnableAutoRelayWithStaticRelays(opts.RelayPeers))
		}
	default:
		return nil, fmt.Errorf("unsupported relay mode %q", relayMode)
	}

	h, err := libp2p.New(libp2pOpts...)
	if err != nil {
		return nil, fmt.Errorf("create libp2p host: %w", err)
	}
	return h, nil
}

// AdvertisableAddrs returns the host's listen multiaddresses prioritized for
// direct connectivity (non-loopback QUIC first, then non-loopback TCP, then loopback).
func AdvertisableAddrs(h host.Host, includeRelay bool) []ma.Multiaddr {
	if h == nil {
		return nil
	}
	raw := h.Addrs()
	var nonLoopQUIC, nonLoopTCP, loopQUIC, loopTCP, relayAddrs []ma.Multiaddr
	for _, a := range raw {
		if isCircuitAddr(a) {
			if includeRelay {
				relayAddrs = append(relayAddrs, a)
			}
			continue
		}
		isLoop := isLoopbackAddr(a)
		isQUIC := hasProtocol(a, ma.P_QUIC_V1) || hasProtocol(a, ma.P_QUIC)
		switch {
		case !isLoop && isQUIC:
			nonLoopQUIC = append(nonLoopQUIC, a)
		case !isLoop:
			nonLoopTCP = append(nonLoopTCP, a)
		case isLoop && isQUIC:
			loopQUIC = append(loopQUIC, a)
		default:
			loopTCP = append(loopTCP, a)
		}
	}
	out := make([]ma.Multiaddr, 0, len(raw))
	out = append(out, nonLoopQUIC...)
	out = append(out, nonLoopTCP...)
	out = append(out, loopQUIC...)
	out = append(out, loopTCP...)
	out = append(out, relayAddrs...)
	return out
}

func isCircuitAddr(a ma.Multiaddr) bool {
	return hasProtocol(a, ma.P_CIRCUIT)
}

func hasProtocol(a ma.Multiaddr, code int) bool {
	if a == nil {
		return false
	}
	_, err := a.ValueForProtocol(code)
	return err == nil
}

func isLoopbackAddr(a ma.Multiaddr) bool {
	s := a.String()
	return strings.HasPrefix(s, "/ip4/127.") || strings.HasPrefix(s, "/ip6/::1/")
}
