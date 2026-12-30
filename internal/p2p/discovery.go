package p2p

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/peerstore"
	"github.com/libp2p/go-libp2p/p2p/discovery/mdns"
)

// MDNSServiceTag is the local-network discovery service name used by TunnelX.
const MDNSServiceTag = "_tunnelx._udp"

// DiscoveryConfig configures LAN and bootstrap peer discovery.
type DiscoveryConfig struct {
	EnableMDNS      bool
	BootstrapPeers  []peer.AddrInfo
	RendezvousPeers []peer.AddrInfo
	RelayPeers      []peer.AddrInfo
	TargetPeer      peer.ID
}

// Discovery manages optional mDNS and bootstrap peer connections.
type Discovery struct {
	mdnsSvc   mdns.Service
	targetCh  chan peer.AddrInfo
	closeOnce sync.Once
}

// TargetFound returns a channel notified when mDNS discovers the requested TargetPeer.
func (d *Discovery) TargetFound() <-chan peer.AddrInfo {
	if d == nil {
		return nil
	}
	return d.targetCh
}

// Close shuts down mDNS and discovery background resources.
func (d *Discovery) Close() error {
	if d == nil {
		return nil
	}
	var err error
	d.closeOnce.Do(func() {
		if d.mdnsSvc != nil {
			err = d.mdnsSvc.Close()
		}
	})
	return err
}

// StartDiscovery initializes LAN mDNS (if enabled) and connects best-effort to
// configured bootstrap, rendezvous, and relay peers. mDNS failure on restricted
// network interfaces is logged and treated as non-fatal.
func StartDiscovery(ctx context.Context, h host.Host, cfg DiscoveryConfig, log *slog.Logger) *Discovery {
	d := &Discovery{
		targetCh: make(chan peer.AddrInfo, 4),
	}

	if cfg.EnableMDNS {
		notifee := &mdnsNotifee{
			host:       h,
			targetPeer: cfg.TargetPeer,
			targetCh:   d.targetCh,
			log:        log,
		}
		svc := mdns.NewMdnsService(h, MDNSServiceTag, notifee)
		if err := svc.Start(); err != nil {
			if log != nil {
				log.Debug("mDNS discovery unavailable on this host", "err", err)
			}
		} else {
			d.mdnsSvc = svc
			if log != nil {
				log.Debug("mDNS discovery started", "service", MDNSServiceTag)
			}
		}
	}

	allPeers := make([]peer.AddrInfo, 0, len(cfg.BootstrapPeers)+len(cfg.RendezvousPeers)+len(cfg.RelayPeers))
	allPeers = append(allPeers, cfg.BootstrapPeers...)
	allPeers = append(allPeers, cfg.RendezvousPeers...)
	allPeers = append(allPeers, cfg.RelayPeers...)

	if len(allPeers) > 0 {
		connectConfiguredPeers(ctx, h, allPeers, log)
	}

	return d
}

func connectConfiguredPeers(ctx context.Context, h host.Host, peers []peer.AddrInfo, log *slog.Logger) {
	var wg sync.WaitGroup
	for _, pi := range peers {
		if pi.ID == "" || pi.ID == h.ID() {
			continue
		}
		h.Peerstore().AddAddrs(pi.ID, pi.Addrs, peerstore.PermanentAddrTTL)
		wg.Add(1)
		go func(info peer.AddrInfo) {
			defer wg.Done()
			dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if err := h.Connect(dialCtx, info); err != nil {
				if log != nil {
					log.Warn("configured coordination peer unreachable", "peer_id", info.ID.String(), "err", err)
				}
				return
			}
			if log != nil {
				log.Debug("connected to configured coordination peer", "peer_id", info.ID.String())
			}
		}(pi)
	}
	wg.Wait()
}

type mdnsNotifee struct {
	host       host.Host
	targetPeer peer.ID
	targetCh   chan peer.AddrInfo
	log        *slog.Logger
}

func (n *mdnsNotifee) HandlePeerFound(pi peer.AddrInfo) {
	if pi.ID == "" || pi.ID == n.host.ID() {
		return
	}
	n.host.Peerstore().AddAddrs(pi.ID, pi.Addrs, peerstore.TempAddrTTL)
	if n.log != nil {
		n.log.Debug("mDNS discovered peer", "peer_id", pi.ID.String(), "addrs_count", len(pi.Addrs))
	}
	if n.targetPeer != "" && pi.ID == n.targetPeer {
		select {
		case n.targetCh <- pi:
		default:
		}
	}
}
