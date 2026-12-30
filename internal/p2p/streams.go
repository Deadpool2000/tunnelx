package p2p

import (
	"context"
	"fmt"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
)

// OpenStream opens an application stream to target and verifies the resulting
// connection path obeys allowRelayedAppData. When allowRelayedAppData is false,
// relayed/limited connections are strictly rejected.
func OpenStream(ctx context.Context, h host.Host, target peer.ID, pid protocol.ID, allowRelayedAppData bool) (network.Stream, ConnInfo, error) {
	streamCtx := ctx
	if allowRelayedAppData {
		streamCtx = network.WithAllowLimitedConn(ctx, "tunnelx-relayed-fallback")
	}

	s, err := h.NewStream(streamCtx, target, pid)
	if err != nil {
		return nil, ConnInfo{}, fmt.Errorf("open stream to %s: %w", target, err)
	}

	if s.Conn().RemotePeer() != target {
		_ = s.Reset()
		return nil, ConnInfo{}, fmt.Errorf("remote peer ID mismatch: got %s, want %s", s.Conn().RemotePeer(), target)
	}

	info := ClassifyConn(s.Conn())
	if !allowRelayedAppData && info.Route != RouteDirect {
		_ = s.Reset()
		return nil, info, ErrDirectRequired
	}
	return s, info, nil
}
