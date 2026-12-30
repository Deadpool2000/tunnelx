package cli

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/spf13/cobra"

	"github.com/Deadpool2000/tunnelx/internal/config"
	"github.com/Deadpool2000/tunnelx/internal/forward"
	"github.com/Deadpool2000/tunnelx/internal/identity"
	"github.com/Deadpool2000/tunnelx/internal/invite"
	"github.com/Deadpool2000/tunnelx/internal/p2p"
	"github.com/Deadpool2000/tunnelx/internal/protocol"
)

func newShareCommand(g *globalOpts) *cobra.Command {
	var (
		bindAddr         string
		allowNonLoopback bool
		name             string
		expiresStr       string
		maxConns         int
		bootstrapAddrs   []string
		relayMode        string
		allowPeers       []string
		multiVisitor     bool
	)

	cmd := &cobra.Command{
		Use:   "share <port>",
		Short: "Share a local TCP service via an encrypted P2P invitation",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			port, err := strconv.Atoi(args[0])
			if err != nil || port < 1 || port > 65535 {
				return fmt.Errorf("invalid port %q: must be an integer between 1 and 65535", args[0])
			}

			cfg, logger, err := g.loadConfigAndLogger()
			if err != nil {
				return err
			}

			if bindAddr == "" {
				bindAddr = cfg.Share.DefaultBind
			}
			ip := net.ParseIP(strings.TrimSpace(bindAddr))
			if ip == nil {
				return fmt.Errorf("invalid --bind address %q", bindAddr)
			}
			if !ip.IsLoopback() && !allowNonLoopback {
				return fmt.Errorf("refusing non-loopback --bind %q without explicit --allow-non-loopback", bindAddr)
			}
			if !ip.IsLoopback() && allowNonLoopback {
				fmt.Fprintf(g.errOut, "WARNING: Target bind %s is not loopback. Ensure you intend to forward to a non-loopback destination.\n", ip.String())
			}

			if expiresStr == "" {
				expiresStr = cfg.Share.DefaultExpiry
			}
			ttl, err := time.ParseDuration(expiresStr)
			if err != nil {
				return fmt.Errorf("invalid --expires duration %q: %w", expiresStr, err)
			}
			if ttl <= 0 || ttl > config.MaxShareExpiry {
				return fmt.Errorf("--expires must be > 0 and <= %s", config.MaxShareExpiry)
			}

			if maxConns <= 0 {
				maxConns = cfg.Share.MaxConnections
			}
			if maxConns < 1 || maxConns > config.MaxShareConnections {
				return fmt.Errorf("--max-connections must be between 1 and %d", config.MaxShareConnections)
			}

			if relayMode == "" {
				relayMode = cfg.Network.Relay.Mode
			}
			switch relayMode {
			case config.RelayModeDisabled, config.RelayModeCoordinationOnly, config.RelayModeFallback:
			default:
				return fmt.Errorf("invalid --relay-mode %q: must be disabled, coordination-only, or fallback", relayMode)
			}

			allowedPeerIDs := make([]peer.ID, 0, len(allowPeers))
			for _, raw := range allowPeers {
				pid, err := peer.Decode(strings.TrimSpace(raw))
				if err != nil {
					return fmt.Errorf("invalid --allow-peer %q: %w", raw, err)
				}
				allowedPeerIDs = append(allowedPeerIDs, pid)
			}

			rawBootstrap := cfg.Network.BootstrapPeers
			if len(bootstrapAddrs) > 0 {
				rawBootstrap = bootstrapAddrs
			}
			bootstrapInfos, err := config.ParsePeerAddrs(rawBootstrap)
			if err != nil {
				return fmt.Errorf("invalid bootstrap peer: %w", err)
			}
			rendezvousInfos, err := config.ParsePeerAddrs(cfg.Network.RendezvousPeers)
			if err != nil {
				return fmt.Errorf("invalid rendezvous peer: %w", err)
			}
			relayInfos, err := config.ParsePeerAddrs(cfg.Network.Relay.Peers)
			if err != nil {
				return fmt.Errorf("invalid relay peer: %w", err)
			}

			targetAddr, err := forward.ValidateTargetBind(ip.String(), port, allowNonLoopback)
			if err != nil {
				return err
			}
			if err := forward.ProbeLocalTarget(cmd.Context(), targetAddr, 2*time.Second); err != nil {
				return err
			}

			idPath, err := cfg.ResolvedIdentityPath()
			if err != nil {
				return err
			}
			priv, hostID, _, err := identity.LoadOrCreate(idPath)
			if err != nil {
				return err
			}

			h, err := p2p.NewHost(p2p.HostOptions{
				PrivKey:            priv,
				EnableQUIC:         cfg.Network.QUIC,
				EnableTCP:          cfg.Network.TCP,
				RelayMode:          relayMode,
				RelayPeers:         relayInfos,
				EnableHolePunching: relayMode != config.RelayModeDisabled,
				DialTimeout:        cfg.ParsedConnectionTimeout(),
			})
			if err != nil {
				return err
			}
			defer h.Close()

			disc := p2p.StartDiscovery(cmd.Context(), h, p2p.DiscoveryConfig{
				EnableMDNS:      cfg.Network.MDNS,
				BootstrapPeers:  bootstrapInfos,
				RendezvousPeers: rendezvousInfos,
				RelayPeers:      relayInfos,
			}, logger)
			defer disc.Close()

			includeRelayAddrs := relayMode == config.RelayModeFallback
			advAddrs := p2p.AdvertisableAddrs(h, includeRelayAddrs)
			inv, err := invite.Create(invite.CreateOptions{
				HostPeerID: hostID,
				Addrs:      advAddrs,
				TTL:        ttl,
				Name:       name,
			})
			if err != nil {
				return err
			}

			auth, err := invite.NewAuthorizer(invite.AuthorizerConfig{
				ShareID:       inv.Payload.ShareID,
				HostPeerID:    hostID,
				Secret:        inv.SecretBytes,
				ExpiresAt:     inv.Payload.ExpiresTime(),
				SingleVisitor: !multiVisitor,
				AllowedPeers:  allowedPeerIDs,
			})
			if err != nil {
				return err
			}

			var oncePrint sync.Once
			hf, err := forward.NewHostForwarder(cmd.Context(), forward.HostConfig{
				TargetBind:          ip.String(),
				TargetPort:          port,
				AllowNonLoopback:    allowNonLoopback,
				Authorizer:          auth,
				MaxConnections:      maxConns,
				AllowRelayedAppData: relayMode == config.RelayModeFallback,
				Logger:              logger,
				OnPeerConnected: func(info p2p.ConnInfo) {
					oncePrint.Do(func() {
						fmt.Fprintf(g.out, "\nPeer connected: %s (%s, %s)\n",
							info.PeerID.String(), info.Transport, info.Route)
					})
				},
			})
			if err != nil {
				return err
			}
			h.SetStreamHandler(protocol.ProtocolID, hf.StreamHandler())

			networkSummary := "direct + LAN discovery"
			if !cfg.Network.MDNS && len(bootstrapInfos) == 0 && len(rendezvousInfos) == 0 {
				networkSummary = "direct addresses only (no discovery peers configured)"
			} else if len(bootstrapInfos) > 0 {
				networkSummary = fmt.Sprintf("direct + %d bootstrap peer(s)", len(bootstrapInfos))
			}

			fmt.Fprintf(g.out, "TunnelX %s\n\n", g.version.Version)
			fmt.Fprintf(g.out, "Share active\n")
			if name != "" {
				fmt.Fprintf(g.out, "  Name:           %s\n", name)
			}
			fmt.Fprintf(g.out, "  Local service:  %s\n", targetAddr)
			fmt.Fprintf(g.out, "  Peer ID:        %s\n", hostID.String())
			fmt.Fprintf(g.out, "  Share expires:  %s\n", ttl.Round(time.Second))
			fmt.Fprintf(g.out, "  Network:        %s\n\n", networkSummary)
			fmt.Fprintf(g.out, "Invitation:\n  %s\n\n", inv.URI)
			fmt.Fprintf(g.out, "Connect command:\n  tunnelx connect '%s'\n\n", inv.URI)
			fmt.Fprintf(g.out, "Waiting for an authorized peer...  (Ctrl+C to stop)\n")

			expTimer := time.NewTimer(ttl)
			defer expTimer.Stop()

			select {
			case <-cmd.Context().Done():
				fmt.Fprintf(g.out, "\nShutting down share...\n")
			case <-expTimer.C:
				fmt.Fprintf(g.out, "\nShare expired after %s. Stopping...\n", ttl)
			}

			auth.Revoke()
			_ = h.Close()
			hf.Wait()
			return nil
		},
	}

	cmd.Flags().StringVar(&bindAddr, "bind", "", "local target bind IP (default 127.0.0.1)")
	cmd.Flags().BoolVar(&allowNonLoopback, "allow-non-loopback", false, "acknowledge non-loopback target bind")
	cmd.Flags().StringVar(&name, "name", "", "optional human-readable share label")
	cmd.Flags().StringVar(&expiresStr, "expires", "", "invitation expiry duration (default 15m, max 24h)")
	cmd.Flags().IntVar(&maxConns, "max-connections", 0, "maximum concurrent forwarded TCP connections")
	cmd.Flags().StringArrayVar(&bootstrapAddrs, "bootstrap", nil, "bootstrap peer multiaddress override (repeatable)")
	cmd.Flags().StringVar(&relayMode, "relay-mode", "", "relay mode: disabled, coordination-only, or fallback")
	cmd.Flags().StringArrayVar(&allowPeers, "allow-peer", nil, "restrict access to specific Peer ID(s) (repeatable)")
	cmd.Flags().BoolVar(&multiVisitor, "multi-visitor", false, "allow multiple distinct visitor Peer IDs to use this invite")

	return cmd
}
