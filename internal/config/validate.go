package config

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
)

// Validate verifies all fields in Config and returns an actionable error if invalid.
func (c Config) Validate() error {
	if !c.Network.QUIC && !c.Network.TCP {
		return fmt.Errorf("at least one transport (network.quic or network.tcp) must be enabled")
	}

	switch c.Network.Relay.Mode {
	case RelayModeDisabled, RelayModeCoordinationOnly, RelayModeFallback:
	default:
		return fmt.Errorf("network.relay.mode %q must be one of %q, %q, or %q",
			c.Network.Relay.Mode, RelayModeDisabled, RelayModeCoordinationOnly, RelayModeFallback)
	}

	if err := validatePeerAddrs("network.bootstrap_peers", c.Network.BootstrapPeers); err != nil {
		return err
	}
	if err := validatePeerAddrs("network.rendezvous_peers", c.Network.RendezvousPeers); err != nil {
		return err
	}
	if err := validatePeerAddrs("network.relay.peers", c.Network.Relay.Peers); err != nil {
		return err
	}

	connTimeout, err := time.ParseDuration(c.Network.ConnectionTimeout)
	if err != nil {
		return fmt.Errorf("network.connection_timeout %q is invalid: %w", c.Network.ConnectionTimeout, err)
	}
	if connTimeout <= 0 || connTimeout > 5*time.Minute {
		return fmt.Errorf("network.connection_timeout must be between 1ms and 5m (got %s)", connTimeout)
	}

	if net.ParseIP(strings.TrimSpace(c.Share.DefaultBind)) == nil {
		return fmt.Errorf("share.default_bind %q is not a valid IP address", c.Share.DefaultBind)
	}

	expiry, err := time.ParseDuration(c.Share.DefaultExpiry)
	if err != nil {
		return fmt.Errorf("share.default_expiry %q is invalid: %w", c.Share.DefaultExpiry, err)
	}
	if expiry <= 0 || expiry > MaxShareExpiry {
		return fmt.Errorf("share.default_expiry must be > 0 and <= %s (got %s)", MaxShareExpiry, expiry)
	}

	if c.Share.MaxConnections < 1 || c.Share.MaxConnections > MaxShareConnections {
		return fmt.Errorf("share.max_connections must be between 1 and %d (got %d)",
			MaxShareConnections, c.Share.MaxConnections)
	}

	if net.ParseIP(strings.TrimSpace(c.Connect.DefaultLocalBind)) == nil {
		return fmt.Errorf("connect.default_local_bind %q is not a valid IP address", c.Connect.DefaultLocalBind)
	}

	switch strings.ToLower(strings.TrimSpace(c.Logging.Level)) {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("logging.level %q must be one of debug, info, warn, error", c.Logging.Level)
	}

	return nil
}

// ParsePeerAddrs parses a list of /.../p2p/<PeerID> multiaddresses into peer.AddrInfo values.
func ParsePeerAddrs(addrs []string) ([]peer.AddrInfo, error) {
	infos := make([]peer.AddrInfo, 0, len(addrs))
	for _, raw := range addrs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil, fmt.Errorf("empty peer multiaddress; expected format like /ip4/203.0.113.10/udp/4001/quic-v1/p2p/<PeerID>")
		}
		info, err := peer.AddrInfoFromString(trimmed)
		if err != nil {
			return nil, fmt.Errorf("malformed peer multiaddress %q (%w); expected a multiaddr ending in /p2p/<PeerID>", trimmed, err)
		}
		if info.ID == "" {
			return nil, fmt.Errorf("peer multiaddress %q is missing /p2p/<PeerID>", trimmed)
		}
		infos = append(infos, *info)
	}
	return infos, nil
}

func validatePeerAddrs(field string, addrs []string) error {
	if _, err := ParsePeerAddrs(addrs); err != nil {
		return fmt.Errorf("%s: %w", field, err)
	}
	return nil
}
