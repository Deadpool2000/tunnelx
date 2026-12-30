package p2p

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/peerstore"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/Deadpool2000/tunnelx/internal/config"
)

// RouteKind classifies whether an active connection path is direct or relayed.
type RouteKind string

const (
	RouteDirect  RouteKind = "DIRECT"
	RouteRelayed RouteKind = "RELAYED"
	RouteUnknown RouteKind = "UNKNOWN"
)

// ErrDirectRequired is returned when a direct P2P path could not be established
// and relayed application data is disabled.
var ErrDirectRequired = errors.New("could not establish a direct P2P connection; no relay was used")

// ConnInfo summarizes the verified transport and route of a peer connection.
type ConnInfo struct {
	PeerID     peer.ID
	Transport  string
	Route      RouteKind
	RemoteAddr ma.Multiaddr
}

// ConnectOptions controls how ConnectToPeer establishes and verifies a peer path.
type ConnectOptions struct {
	DirectOnly          bool
	AllowRelayedAppData bool
	RelayMode           string
	Discovery           *Discovery
	DirectUpgradeWait   time.Duration
}

// ClassifyConn inspects a libp2p network.Conn to determine its transport and
// whether traffic is carried directly or via a Circuit Relay.
func ClassifyConn(c network.Conn) ConnInfo {
	if c == nil {
		return ConnInfo{Transport: "Unknown", Route: RouteUnknown}
	}
	remote := c.RemoteMultiaddr()
	route := RouteDirect
	if c.Stat().Limited || isCircuitAddr(remote) {
		route = RouteRelayed
	}

	transport := "Unknown"
	switch {
	case hasProtocol(remote, ma.P_QUIC_V1) || hasProtocol(remote, ma.P_QUIC):
		transport = "QUIC"
	case hasProtocol(remote, ma.P_TCP):
		transport = "TCP"
	}

	return ConnInfo{
		PeerID:     c.RemotePeer(),
		Transport:  transport,
		Route:      route,
		RemoteAddr: remote,
	}
}

// IsDirectConn returns true only when c is confirmed non-limited and non-circuit.
func IsDirectConn(c network.Conn) bool {
	if c == nil {
		return false
	}
	return ClassifyConn(c).Route == RouteDirect
}

// BestPeerConn inspects all active connections to target and selects the best
// connection (direct QUIC > direct TCP > relayed if permitted).
func BestPeerConn(h host.Host, target peer.ID, allowRelayed bool) (ConnInfo, bool) {
	conns := h.Network().ConnsToPeer(target)
	if len(conns) == 0 {
		return ConnInfo{}, false
	}

	var bestDirect *ConnInfo
	var bestRelayed *ConnInfo
	for _, c := range conns {
		info := ClassifyConn(c)
		if info.Route == RouteDirect {
			if bestDirect == nil || (bestDirect.Transport != "QUIC" && info.Transport == "QUIC") {
				cp := info
				bestDirect = &cp
			}
			continue
		}
		if info.Route == RouteRelayed && bestRelayed == nil {
			cp := info
			bestRelayed = &cp
		}
	}

	if bestDirect != nil {
		return *bestDirect, true
	}
	if allowRelayed && bestRelayed != nil {
		return *bestRelayed, true
	}
	return ConnInfo{}, false
}

// ConnectToPeer connects to target using invitation addresses (and optional mDNS
// discovery), verifies the remote Peer ID, and enforces the direct/relay policy.
func ConnectToPeer(ctx context.Context, h host.Host, target peer.ID, inviteAddrs []ma.Multiaddr, opts ConnectOptions) (ConnInfo, error) {
	if target == "" {
		return ConnInfo{}, fmt.Errorf("target peer ID is required")
	}

	allowRelayedAppData := opts.AllowRelayedAppData && !opts.DirectOnly && opts.RelayMode == config.RelayModeFallback

	directAddrs := make([]ma.Multiaddr, 0, len(inviteAddrs))
	allAddrs := make([]ma.Multiaddr, 0, len(inviteAddrs))
	for _, a := range inviteAddrs {
		if a == nil {
			continue
		}
		if isCircuitAddr(a) {
			if opts.RelayMode != config.RelayModeDisabled {
				allAddrs = append(allAddrs, a)
			}
			continue
		}
		directAddrs = append(directAddrs, a)
		allAddrs = append(allAddrs, a)
	}

	addrsToTry := directAddrs
	if opts.RelayMode != config.RelayModeDisabled && len(allAddrs) > len(directAddrs) {
		addrsToTry = allAddrs
	}
	if len(addrsToTry) > 0 {
		h.Peerstore().AddAddrs(target, addrsToTry, peerstore.TempAddrTTL)
	}

	var dialErr error
	if len(addrsToTry) > 0 || len(h.Peerstore().Addrs(target)) > 0 {
		dialErr = h.Connect(ctx, peer.AddrInfo{
			ID:    target,
			Addrs: addrsToTry,
		})
	}

	// If initial dial didn't connect and mDNS is running, wait for mDNS discovery.
	if dialErr != nil || len(h.Network().ConnsToPeer(target)) == 0 {
		if ch := opts.Discovery.TargetFound(); ch != nil {
			select {
			case pi := <-ch:
				h.Peerstore().AddAddrs(pi.ID, pi.Addrs, peerstore.TempAddrTTL)
				dialErr = h.Connect(ctx, pi)
			case <-ctx.Done():
				return ConnInfo{}, ctx.Err()
			}
		}
	}

	if len(h.Network().ConnsToPeer(target)) == 0 {
		if dialErr != nil {
			return ConnInfo{}, fmt.Errorf("connect to host %s: %w", target, dialErr)
		}
		return ConnInfo{}, fmt.Errorf("no reachable addresses found for host %s", target)
	}

	if info, ok := BestPeerConn(h, target, false); ok {
		return info, nil
	}

	// Connected only via relay so far. If coordination-only hole punching is
	// active, give DCUtR a short window to upgrade to a direct connection.
	if opts.RelayMode == config.RelayModeCoordinationOnly || (opts.RelayMode == config.RelayModeFallback && !allowRelayedAppData) {
		waitDur := opts.DirectUpgradeWait
		if waitDur <= 0 {
			waitDur = 3 * time.Second
		}
		deadline := time.Now().Add(waitDur)
		for time.Now().Before(deadline) {
			if info, ok := BestPeerConn(h, target, false); ok {
				return info, nil
			}
			select {
			case <-ctx.Done():
				return ConnInfo{}, ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}

	if allowRelayedAppData {
		if info, ok := BestPeerConn(h, target, true); ok {
			return info, nil
		}
	}

	// Close any limited/relayed connections so nothing continues using them.
	_ = h.Network().ClosePeer(target)
	return ConnInfo{}, ErrDirectRequired
}
