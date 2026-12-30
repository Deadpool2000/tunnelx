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

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"

	"github.com/Deadpool2000/tunnelx/internal/invite"
	"github.com/Deadpool2000/tunnelx/internal/p2p"
	"github.com/Deadpool2000/tunnelx/internal/protocol"
)

// VisitorConfig configures the visitor-side local TCP listener and P2P forwarding.
type VisitorConfig struct {
	Host                host.Host
	TargetPeer          peer.ID
	ShareID             string
	Secret              []byte
	ListenBind          string
	ListenPort          int
	AllowNonLoopback    bool
	AllowRelayedAppData bool
	ClientName          string
	HandshakeTimeout    time.Duration
	IdleTimeout         time.Duration
	Logger              *slog.Logger
}

// VisitorForwarder accepts local TCP connections and forwards each over an
// authenticated libp2p stream to the host peer.
type VisitorForwarder struct {
	cfg      VisitorConfig
	listener net.Listener
	wg       sync.WaitGroup
}

// ValidateListenBind validates the local listener IP and enforces loopback-only
// binding unless allowNonLoopback is explicitly true.
func ValidateListenBind(bind string, allowNonLoopback bool) (net.IP, error) {
	trimmed := strings.TrimSpace(bind)
	if trimmed == "" {
		trimmed = "127.0.0.1"
	}
	ip := net.ParseIP(trimmed)
	if ip == nil {
		return nil, fmt.Errorf("invalid local bind IP %q", bind)
	}
	if !ip.IsLoopback() && !allowNonLoopback {
		return nil, fmt.Errorf("refusing non-loopback bind %q without --allow-non-loopback", ip.String())
	}
	return ip, nil
}

// StartVisitor binds the local TCP listener and returns a ready VisitorForwarder.
func StartVisitor(cfg VisitorConfig) (*VisitorForwarder, error) {
	if cfg.Host == nil {
		return nil, fmt.Errorf("libp2p host is required")
	}
	if cfg.TargetPeer == "" {
		return nil, fmt.Errorf("target host peer ID is required")
	}
	if cfg.ShareID == "" || len(cfg.Secret) != invite.SecretBytes {
		return nil, fmt.Errorf("valid share ID and secret are required")
	}
	if cfg.ListenPort < 0 || cfg.ListenPort > 65535 {
		return nil, fmt.Errorf("local port %d must be between 0 and 65535", cfg.ListenPort)
	}
	ip, err := ValidateListenBind(cfg.ListenBind, cfg.AllowNonLoopback)
	if err != nil {
		return nil, err
	}

	if cfg.HandshakeTimeout <= 0 {
		cfg.HandshakeTimeout = 10 * time.Second
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = 10 * time.Minute
	}

	addr := net.JoinHostPort(ip.String(), strconv.Itoa(cfg.ListenPort))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if cfg.ListenPort > 0 {
			return nil, fmt.Errorf("Local port %d is already in use or unavailable (%w). Choose another with --local-port.", cfg.ListenPort, err)
		}
		return nil, fmt.Errorf("listen on %s: %w", addr, err)
	}

	return &VisitorForwarder{
		cfg:      cfg,
		listener: ln,
	}, nil
}

// ListenAddr returns the actual bound local TCP address (e.g. 127.0.0.1:9000).
func (v *VisitorForwarder) ListenAddr() string {
	return v.listener.Addr().String()
}

// Close closes the local TCP listener.
func (v *VisitorForwarder) Close() error {
	return v.listener.Close()
}

// Serve accepts incoming local TCP connections until ctx is cancelled or listener closes.
func (v *VisitorForwarder) Serve(ctx context.Context) error {
	go func() {
		<-ctx.Done()
		_ = v.listener.Close()
	}()

	for {
		conn, err := v.listener.Accept()
		if err != nil {
			v.wg.Wait()
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("accept local TCP connection: %w", err)
		}

		v.wg.Add(1)
		go func(c net.Conn) {
			defer v.wg.Done()
			v.handleLocalConn(ctx, c)
		}(conn)
	}
}

func (v *VisitorForwarder) handleLocalConn(ctx context.Context, localConn net.Conn) {
	defer localConn.Close()

	dialCtx, cancelDial := context.WithTimeout(ctx, v.cfg.HandshakeTimeout)
	stream, info, err := p2p.OpenStream(dialCtx, v.cfg.Host, v.cfg.TargetPeer, protocol.ProtocolID, v.cfg.AllowRelayedAppData)
	cancelDial()
	if err != nil {
		if v.cfg.Logger != nil {
			v.cfg.Logger.Warn("failed to open P2P stream to host", "err", err)
		}
		return
	}
	defer stream.Close()

	if err := stream.SetDeadline(time.Now().Add(v.cfg.HandshakeTimeout)); err != nil {
		return
	}

	var challenge protocol.Challenge
	if err := protocol.ReadMessage(stream, &challenge); err != nil {
		if v.cfg.Logger != nil {
			v.cfg.Logger.Warn("failed to read host challenge", "err", err)
		}
		return
	}
	if challenge.Version != protocol.Version || challenge.Nonce == "" {
		return
	}

	proof := invite.ComputeProof(
		v.cfg.Secret,
		v.cfg.ShareID,
		v.cfg.TargetPeer,
		v.cfg.Host.ID(),
		challenge.Nonce,
		protocol.OpOpenTCPStream,
	)

	req := protocol.OpenRequest{
		Version:    protocol.Version,
		ShareID:    v.cfg.ShareID,
		Op:         protocol.OpOpenTCPStream,
		Nonce:      challenge.Nonce,
		Proof:      proof,
		ClientName: v.cfg.ClientName,
	}
	if err := protocol.WriteMessage(stream, req); err != nil {
		return
	}

	var resp protocol.OpenResponse
	if err := protocol.ReadMessage(stream, &resp); err != nil {
		if v.cfg.Logger != nil {
			v.cfg.Logger.Warn("failed to read host stream response", "err", err)
		}
		return
	}
	if !resp.OK {
		if v.cfg.Logger != nil {
			v.cfg.Logger.Warn("host rejected stream request", "code", resp.Code, "reason", resp.Error)
		}
		return
	}

	_ = stream.SetDeadline(time.Time{})

	if v.cfg.Logger != nil {
		v.cfg.Logger.Debug("local connection forwarded",
			"transport", info.Transport,
			"route", string(info.Route),
		)
	}

	_ = BidirectionalCopy(ctx, localConn, stream, v.cfg.IdleTimeout)
}
