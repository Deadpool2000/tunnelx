package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	// AppDirName is the directory name under the OS user config directory.
	AppDirName = "tunnelx"

	// RelayModeDisabled disables Circuit Relay transport completely.
	RelayModeDisabled = "disabled"
	// RelayModeCoordinationOnly enables relay signalling for DCUtR hole punching
	// while strictly forbidding application data over relayed connections.
	RelayModeCoordinationOnly = "coordination-only"
	// RelayModeFallback allows relayed application data when explicitly opted in.
	RelayModeFallback = "fallback"

	// MaxShareExpiry is the maximum allowed invitation expiry duration in MVP.
	MaxShareExpiry = 24 * time.Hour
	// MaxShareConnections is the upper bound for concurrent visitor connections.
	MaxShareConnections = 100
)

// Config holds the user and runtime configuration for TunnelX.
type Config struct {
	Identity IdentityConfig `yaml:"identity"`
	Network  NetworkConfig  `yaml:"network"`
	Share    ShareConfig    `yaml:"share"`
	Connect  ConnectConfig  `yaml:"connect"`
	Logging  LoggingConfig  `yaml:"logging"`
}

// IdentityConfig controls peer key storage.
type IdentityConfig struct {
	Path string `yaml:"path"`
}

// NetworkConfig configures libp2p transports, discovery, and relay behaviour.
type NetworkConfig struct {
	QUIC              bool        `yaml:"quic"`
	TCP               bool        `yaml:"tcp"`
	MDNS              bool        `yaml:"mdns"`
	BootstrapPeers    []string    `yaml:"bootstrap_peers"`
	RendezvousPeers   []string    `yaml:"rendezvous_peers"`
	Relay             RelayConfig `yaml:"relay"`
	ConnectionTimeout string      `yaml:"connection_timeout"`
}

// RelayConfig configures Circuit Relay v2 participation.
type RelayConfig struct {
	Mode  string   `yaml:"mode"`
	Peers []string `yaml:"peers"`
}

// ShareConfig configures host-side share defaults.
type ShareConfig struct {
	DefaultBind    string `yaml:"default_bind"`
	DefaultExpiry  string `yaml:"default_expiry"`
	MaxConnections int    `yaml:"max_connections"`
}

// ConnectConfig configures visitor-side connection defaults.
type ConnectConfig struct {
	DefaultLocalBind            string `yaml:"default_local_bind"`
	PreferDirect                bool   `yaml:"prefer_direct"`
	AllowRelayedApplicationData bool   `yaml:"allow_relayed_application_data"`
}

// LoggingConfig configures structured logging.
type LoggingConfig struct {
	Level string `yaml:"level"`
}

// Default returns the secure, direct-first default configuration.
func Default() Config {
	return Config{
		Identity: IdentityConfig{
			Path: "",
		},
		Network: NetworkConfig{
			QUIC:            true,
			TCP:             true,
			MDNS:            true,
			BootstrapPeers:  []string{},
			RendezvousPeers: []string{},
			Relay: RelayConfig{
				Mode:  RelayModeDisabled,
				Peers: []string{},
			},
			ConnectionTimeout: "20s",
		},
		Share: ShareConfig{
			DefaultBind:    "127.0.0.1",
			DefaultExpiry:  "15m",
			MaxConnections: 5,
		},
		Connect: ConnectConfig{
			DefaultLocalBind:            "127.0.0.1",
			PreferDirect:                true,
			AllowRelayedApplicationData: false,
		},
		Logging: LoggingConfig{
			Level: "info",
		},
	}
}

// Dir returns the platform-appropriate configuration directory for TunnelX:
//   - Linux:   $XDG_CONFIG_HOME/tunnelx or ~/.config/tunnelx
//   - macOS:   ~/Library/Application Support/tunnelx
//   - Windows: %AppData%\tunnelx
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	return filepath.Join(base, AppDirName), nil
}

// FilePath returns the default config.yaml path for the current OS.
func FilePath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.yaml"), nil
}

// IdentityPath returns the default identity.key path for the current OS.
func IdentityPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "identity.key"), nil
}

// StateDir returns the default local state directory for the current OS.
func StateDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "state"), nil
}

// Load loads configuration from path, or from the default config.yaml path when
// path is empty. If the default config file does not exist, Default() is returned.
func Load(path string) (Config, error) {
	cfg := Default()
	explicit := path != ""
	if !explicit {
		var err error
		path, err = FilePath()
		if err != nil {
			return cfg, err
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !explicit {
			if err := cfg.Validate(); err != nil {
				return cfg, err
			}
			return cfg, nil
		}
		return cfg, fmt.Errorf("read config %q: %w", path, err)
	}

	if len(bytes.TrimSpace(data)) > 0 {
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
			return cfg, fmt.Errorf("parse config %q: %w", path, err)
		}
	}

	if err := cfg.Validate(); err != nil {
		return cfg, fmt.Errorf("invalid config %q: %w", path, err)
	}
	return cfg, nil
}

// ResolvedIdentityPath returns the configured identity file path or the OS default.
func (c Config) ResolvedIdentityPath() (string, error) {
	if c.Identity.Path != "" {
		return c.Identity.Path, nil
	}
	return IdentityPath()
}

// ParsedConnectionTimeout returns Network.ConnectionTimeout as a time.Duration.
func (c Config) ParsedConnectionTimeout() time.Duration {
	d, err := time.ParseDuration(c.Network.ConnectionTimeout)
	if err != nil || d <= 0 {
		return 20 * time.Second
	}
	return d
}

// ParsedDefaultExpiry returns Share.DefaultExpiry as a time.Duration.
func (c Config) ParsedDefaultExpiry() time.Duration {
	d, err := time.ParseDuration(c.Share.DefaultExpiry)
	if err != nil || d <= 0 {
		return 15 * time.Minute
	}
	return d
}
