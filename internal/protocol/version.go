package protocol

import "github.com/libp2p/go-libp2p/core/protocol"

const (
	// ProtocolID is the versioned libp2p application stream protocol for TunnelX.
	ProtocolID protocol.ID = "/tunnelx/tcp-forward/1.0.0"

	// Version is the wire envelope version.
	Version = 1

	// OpOpenTCPStream is the sole MVP stream operation.
	OpOpenTCPStream = "open_tcp_stream"

	// MaxControlMessageBytes bounds every control message read from the network.
	MaxControlMessageBytes = 4096

	// MaxClientNameBytes bounds optional client metadata length.
	MaxClientNameBytes = 64

	// NonceBytes is the byte length of the host's per-stream challenge nonce.
	NonceBytes = 16
)
