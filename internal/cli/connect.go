package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/network"
	ma "github.com/multiformats/go-multiaddr"
	"github.com/spf13/cobra"

	"github.com/Deadpool2000/tunnelx/internal/config"
	"github.com/Deadpool2000/tunnelx/internal/forward"
	"github.com/Deadpool2000/tunnelx/internal/identity"
	"github.com/Deadpool2000/tunnelx/internal/invite"
	"github.com/Deadpool2000/tunnelx/internal/p2p"
)

func newConnectCommand(g *globalOpts) *cobra.Command {
	var (
		localPort        int
		localBind        string
		allowNonLoopback bool
		directOnly       bool
		bootstrapAddrs   []string
		relayMode        string
		timeoutStr       string
	)

	cmd := &cobra.Command{
		Use:   "connect <invite>",
		Short: "Connect to a TunnelX invitation and expose the service locally",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			parsed, err := invite.Parse(args[0], time.Now().UTC())
			if err != nil {
				switch {
				case errors.Is(err, invite.ErrExpired):
					return errors.New("This invitation has expired. Ask the host to create a new one.")
				case errors.Is(err, invite.ErrMalformed):
					return errors.New("Invalid invitation. Check that you copied the complete TunnelX invite.")
				default:
					return err
				}
			}

			cfg, logger, err := g.loadConfigAndLogger()
			if err != nil {
				return err
			}

			if localBind == "" {
				localBind = cfg.Connect.DefaultLocalBind
			}
			bindIP, err := forward.ValidateListenBind(localBind, allowNonLoopback)
			if err != nil {
				return err
			}
			if !bindIP.IsLoopback() && allowNonLoopback {
				fmt.Fprintf(g.errOut, "WARNING: Visitor listener is bound to non-loopback address %s. Local LAN peers may reach the tunnel.\n", bindIP.String())
			}

			if relayMode == "" {
				relayMode = cfg.Network.Relay.Mode
			}
			switch relayMode {
			case config.RelayModeDisabled, config.RelayModeCoordinationOnly, config.RelayModeFallback:
			default:
				return fmt.Errorf("invalid --relay-mode %q: must be disabled, coordination-only, or fallback", relayMode)
			}

			effectiveDirectOnly := !cfg.Connect.AllowRelayedApplicationData
			if cmd.Flags().Changed("direct-only") {
				effectiveDirectOnly = directOnly
			}
			allowRelayedAppData := !effectiveDirectOnly && cfg.Connect.AllowRelayedApplicationData && relayMode == config.RelayModeFallback

			timeout := cfg.ParsedConnectionTimeout()
			if timeoutStr != "" {
				timeout, err = time.ParseDuration(timeoutStr)
				if err != nil || timeout <= 0 {
					return fmt.Errorf("invalid --timeout %q", timeoutStr)
				}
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

			if len(bootstrapInfos) == 0 && len(rendezvousInfos) == 0 && logger != nil {
				logger.Info("No discovery peers are configured. Direct addresses and LAN discovery may still work.")
			}

			idPath, err := cfg.ResolvedIdentityPath()
			if err != nil {
				return err
			}
			priv, _, _, err := identity.LoadOrCreate(idPath)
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
				DialTimeout:        timeout,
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
				TargetPeer:      parsed.HostPeerID,
			}, logger)
			defer disc.Close()

			fmt.Fprintf(g.out, "Connecting to host...\n")
			dialCtx, cancelDial := context.WithTimeout(cmd.Context(), timeout)
			defer cancelDial()

			connInfo, err := p2p.ConnectToPeer(dialCtx, h, parsed.HostPeerID, parsed.Addrs, p2p.ConnectOptions{
				DirectOnly:          effectiveDirectOnly,
				AllowRelayedAppData: allowRelayedAppData,
				RelayMode:           relayMode,
				Discovery:           disc,
			})
			if err != nil {
				if errors.Is(err, p2p.ErrDirectRequired) {
					return errors.New("Could not establish a direct P2P connection. This network may block NAT traversal. No relay was used.")
				}
				return err
			}

			vf, err := forward.StartVisitor(forward.VisitorConfig{
				Host:                h,
				TargetPeer:          parsed.HostPeerID,
				ShareID:             parsed.Payload.ShareID,
				Secret:              parsed.SecretBytes,
				ListenBind:          bindIP.String(),
				ListenPort:          localPort,
				AllowNonLoopback:    allowNonLoopback,
				AllowRelayedAppData: allowRelayedAppData,
				ClientName:          "tunnelx-cli",
				Logger:              logger,
			})
			if err != nil {
				return err
			}

			sessionCtx, cancelSession := context.WithCancel(cmd.Context())
			defer cancelSession()

			var hostClosedOnce sync.Once
			hostClosed := false
			h.Network().Notify(&network.NotifyBundle{
				DisconnectedF: func(n network.Network, c network.Conn) {
					if c.RemotePeer() == parsed.HostPeerID && len(n.ConnsToPeer(parsed.HostPeerID)) == 0 {
						hostClosedOnce.Do(func() {
							hostClosed = true
							cancelSession()
						})
					}
				},
			})

			fmt.Fprintf(g.out, "  Host peer: %s\n", parsed.HostPeerID.String())
			fmt.Fprintf(g.out, "  Transport: %s\n", connInfo.Transport)
			fmt.Fprintf(g.out, "  Route:     %s\n\n", connInfo.Route)
			fmt.Fprintf(g.out, "Remote service is available locally:\n")
			fmt.Fprintf(g.out, "  http://%s  (TCP: %s)\n\n", vf.ListenAddr(), vf.ListenAddr())
			fmt.Fprintf(g.out, "Forwarding traffic... (Ctrl+C to stop)\n")

			serveErr := vf.Serve(sessionCtx)
			if hostClosed && cmd.Context().Err() == nil {
				fmt.Fprintf(g.out, "\nThe host closed the share. Forwarding has stopped.\n")
			} else if cmd.Context().Err() != nil {
				fmt.Fprintf(g.out, "\nStopping forwarding...\n")
			}
			_ = vf.Close()
			return serveErr
		},
	}

	cmd.Flags().IntVar(&localPort, "local-port", 0, "local TCP port to listen on (default chooses an available port)")
	cmd.Flags().StringVar(&localBind, "local-bind", "", "local listener bind IP (default 127.0.0.1)")
	cmd.Flags().BoolVar(&allowNonLoopback, "allow-non-loopback", false, "acknowledge non-loopback local listener bind")
	cmd.Flags().BoolVar(&directOnly, "direct-only", true, "refuse to carry application data over a relay")
	cmd.Flags().StringArrayVar(&bootstrapAddrs, "bootstrap", nil, "bootstrap peer multiaddress override (repeatable)")
	cmd.Flags().StringVar(&relayMode, "relay-mode", "", "relay mode: disabled, coordination-only, or fallback")
	cmd.Flags().StringVar(&timeoutStr, "timeout", "", "connection deadline (e.g. 20s)")

	// Keep unused import guard clean if net/strings/ma are referenced via helpers.
	_ = net.IPv4len
	_ = strings.TrimSpace
	_ = ma.P_TCP

	return cmd
}
