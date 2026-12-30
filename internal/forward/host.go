package forward

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/network"

	"github.com/Deadpool2000/tunnelx/internal/invite"
	"github.com/Deadpool2000/tunnelx/internal/p2p"
	"github.com/Deadpool2000/tunnelx/internal/protocol"
)

// HostConfig configures host-side forwarding from libp2p streams to a local loopback TCP port.
type HostConfig struct {
	TargetBind          string
	TargetPort          int
	AllowNonLoopback    bool
	Authorizer          *invite.Authorizer
	MaxConnections      int
	AllowRelayedAppData bool
	HandshakeTimeout    time.Duration
	DialTimeout         time.Duration
	IdleTimeout         time.Duration
	Logger              *slog.Logger
	OnPeerConnected     func(p2p.ConnInfo)
}

// HostForwarder handles incoming libp2p tunnel streams on the share host.
type HostForwarder struct {
	ctx        context.Context
	targetAddr string
	cfg        HostConfig
	sem        chan struct{}
	wg         sync.WaitGroup
}

// ValidateTargetBind ensures bind is a valid IP and enforces loopback-only unless allowNonLoopback is true.
func ValidateTargetBind(bind string, port int, allowNonLoopback bool) (string, error) {
	if port < 1 || port > 65535 {
		return "", fmt.Errorf("target port %d must be between 1 and 65535", port)
	}
	trimmed := strings.TrimSpace(bind)
	if trimmed == "" {
		trimmed = "127.0.0.1"
	}
	ip := net.ParseIP(trimmed)
	if ip == nil {
		return "", fmt.Errorf("invalid target bind IP %q", bind)
	}
	if !ip.IsLoopback() && !allowNonLoopback {
		return "", fmt.Errorf("host target bind %q must be a loopback address (127.0.0.1 or ::1) without --allow-non-loopback", bind)
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(port)), nil
}

// ValidateLoopbackTarget ensures bind is a loopback IP and port is in [1, 65535].
func ValidateLoopbackTarget(bind string, port int) (string, error) {
	return ValidateTargetBind(bind, port, false)
}

// ProbeLocalTarget verifies whether a TCP service is currently listening on targetAddr.
func ProbeLocalTarget(ctx context.Context, targetAddr string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(dialCtx, "tcp", targetAddr)
	if err != nil {
		return fmt.Errorf("Cannot reach local service at %s. Is it running?", targetAddr)
	}
	_ = conn.Close()
	return nil
}

// NewHostForwarder creates a validated HostForwarder.
func NewHostForwarder(ctx context.Context, cfg HostConfig) (*HostForwarder, error) {
	targetAddr, err := ValidateTargetBind(cfg.TargetBind, cfg.TargetPort, cfg.AllowNonLoopback)
	if err != nil {
		return nil, err
	}
	if cfg.Authorizer == nil {
		return nil, fmt.Errorf("authorizer is required")
	}
	if cfg.MaxConnections <= 0 {
		cfg.MaxConnections = 5
	}
	if cfg.HandshakeTimeout <= 0 {
		cfg.HandshakeTimeout = 10 * time.Second
	}
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = 5 * time.Second
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = 10 * time.Minute
	}
	return &HostForwarder{
		ctx:        ctx,
		targetAddr: targetAddr,
		cfg:        cfg,
		sem:        make(chan struct{}, cfg.MaxConnections),
	}, nil
}

// TargetAddr returns the validated loopback host:port string.
func (f *HostForwarder) TargetAddr() string {
	return f.targetAddr
}

// StreamHandler returns the libp2p stream handler for protocol.ProtocolID.
func (f *HostForwarder) StreamHandler() network.StreamHandler {
	return func(s network.Stream) {
		f.wg.Add(1)
		go func() {
			defer f.wg.Done()
			f.handleStream(s)
		}()
	}
}

// Wait blocks until all active stream handlers have finished cleaning up.
func (f *HostForwarder) Wait() {
	f.wg.Wait()
}

func (f *HostForwarder) handleStream(s network.Stream) {
	defer s.Close()

	connInfo := p2p.ClassifyConn(s.Conn())
	if !f.cfg.AllowRelayedAppData && connInfo.Route != p2p.RouteDirect {
		if f.cfg.Logger != nil {
			f.cfg.Logger.Warn("rejected non-direct stream when relayed application data is disabled",
				"peer_id", s.Conn().RemotePeer().String(),
				"route", string(connInfo.Route),
			)
		}
		_ = s.Reset()
		return
	}

	select {
	case f.sem <- struct{}{}:
		defer func() { <-f.sem }()
	default:
		_ = s.SetDeadline(time.Now().Add(2 * time.Second))
		_ = protocol.WriteMessage(s, protocol.OpenResponse{
			Version: protocol.Version,
			OK:      false,
			Code:    "limit_reached",
			Error:   "host maximum concurrent connections reached",
		})
		return
	}

	if err := s.SetDeadline(time.Now().Add(f.cfg.HandshakeTimeout)); err != nil {
		return
	}

	nonce, err := protocol.NewNonce()
	if err != nil {
		return
	}
	if err := protocol.WriteMessage(s, protocol.Challenge{
		Version: protocol.Version,
		Nonce:   nonce,
	}); err != nil {
		return
	}

	var req protocol.OpenRequest
	if err := protocol.ReadMessage(s, &req); err != nil {
		if f.cfg.Logger != nil {
			f.cfg.Logger.Warn("malformed stream open request", "peer_id", s.Conn().RemotePeer().String(), "err", err)
		}
		_ = protocol.WriteMessage(s, protocol.OpenResponse{
			Version: protocol.Version,
			OK:      false,
			Code:    "bad_request",
			Error:   "invalid open stream request",
		})
		return
	}

	if err := protocol.ValidateOpenRequest(req); err != nil {
		_ = protocol.WriteMessage(s, protocol.OpenResponse{
			Version: protocol.Version,
			OK:      false,
			Code:    "bad_request",
			Error:   err.Error(),
		})
		return
	}

	authErr := f.cfg.Authorizer.Authorize(
		s.Conn().RemotePeer(),
		req.ShareID,
		nonce,
		req.Nonce,
		req.Op,
		req.Proof,
		time.Now().UTC(),
	)
	if authErr != nil {
		code, msg := classifyAuthError(authErr)
		if f.cfg.Logger != nil {
			f.cfg.Logger.Warn("stream authorization failed",
				"peer_id", s.Conn().RemotePeer().String(),
				"code", code,
			)
		}
		_ = protocol.WriteMessage(s, protocol.OpenResponse{
			Version: protocol.Version,
			OK:      false,
			Code:    code,
			Error:   msg,
		})
		return
	}

	dialCtx, cancelDial := context.WithTimeout(f.ctx, f.cfg.DialTimeout)
	var d net.Dialer
	localConn, err := d.DialContext(dialCtx, "tcp", f.targetAddr)
	cancelDial()
	if err != nil {
		if f.cfg.Logger != nil {
			f.cfg.Logger.Warn("failed to reach local target service", "target", f.targetAddr, "err", err)
		}
		_ = protocol.WriteMessage(s, protocol.OpenResponse{
			Version: protocol.Version,
			OK:      false,
			Code:    "target_unreachable",
			Error:   fmt.Sprintf("Cannot reach local service at %s. Is it running?", f.targetAddr),
		})
		return
	}
	defer localConn.Close()

	if err := protocol.WriteMessage(s, protocol.OpenResponse{
		Version: protocol.Version,
		OK:      true,
	}); err != nil {
		return
	}

	// Clear handshake deadline for long-lived TCP forwarding; idle timeout governs forwarding.
	_ = s.SetDeadline(time.Time{})

	if f.cfg.OnPeerConnected != nil {
		f.cfg.OnPeerConnected(connInfo)
	}
	if f.cfg.Logger != nil {
		f.cfg.Logger.Debug("forwarding TCP stream",
			"peer_id", s.Conn().RemotePeer().String(),
			"transport", connInfo.Transport,
			"route", string(connInfo.Route),
		)
	}

	_ = BidirectionalCopy(f.ctx, localConn, s, f.cfg.IdleTimeout)
}

func classifyAuthError(err error) (code string, msg string) {
	switch {
	case errors.Is(err, invite.ErrExpired):
		return "expired", "This invitation has expired. Ask the host to create a new one."
	case errors.Is(err, invite.ErrRevoked):
		return "revoked", "The host revoked this share."
	case errors.Is(err, invite.ErrWrongShare):
		return "wrong_share", "Invitation share ID does not match active share."
	case errors.Is(err, invite.ErrAlreadyClaimed):
		return "already_claimed", "This invitation is already in use by another visitor."
	case errors.Is(err, invite.ErrReplay):
		return "replay", "Duplicate authentication nonce rejected."
	default:
		return "unauthorized", "Authorization failed for this share."
	}
}
