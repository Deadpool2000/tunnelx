package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultConfigValid(t *testing.T) {
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Default().Validate() failed: %v", err)
	}
	if cfg.Network.Relay.Mode != RelayModeDisabled {
		t.Fatalf("expected relay disabled by default, got %q", cfg.Network.Relay.Mode)
	}
	if cfg.Connect.AllowRelayedApplicationData {
		t.Fatalf("expected AllowRelayedApplicationData false by default")
	}
	if cfg.Share.DefaultBind != "127.0.0.1" || cfg.Connect.DefaultLocalBind != "127.0.0.1" {
		t.Fatalf("expected loopback defaults")
	}
}

func TestConfigPathsUseUserConfigDir(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)

	dir, err := Dir()
	if err != nil {
		t.Fatalf("Dir(): %v", err)
	}
	if !strings.HasSuffix(dir, AppDirName) {
		t.Fatalf("Dir() = %q, expected suffix %q", dir, AppDirName)
	}

	cfgPath, err := FilePath()
	if err != nil {
		t.Fatalf("FilePath(): %v", err)
	}
	if filepath.Base(cfgPath) != "config.yaml" {
		t.Fatalf("unexpected FilePath %q", cfgPath)
	}

	idPath, err := IdentityPath()
	if err != nil {
		t.Fatalf("IdentityPath(): %v", err)
	}
	if filepath.Base(idPath) != "identity.key" {
		t.Fatalf("unexpected IdentityPath %q", idPath)
	}
}

func TestLoadMissingDefaultReturnsDefaults(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load(\"\") failed: %v", err)
	}
	if !cfg.Network.QUIC || !cfg.Network.TCP {
		t.Fatalf("expected QUIC and TCP enabled by default")
	}
}

func TestLoadRejectsInvalidConfig(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{
			name: "no_transports",
			yaml: "network:\n  quic: false\n  tcp: false\n",
		},
		{
			name: "malformed_bootstrap_multiaddr",
			yaml: "network:\n  bootstrap_peers:\n    - \"not-a-multiaddr\"\n",
		},
		{
			name: "missing_p2p_peer_id",
			yaml: "network:\n  bootstrap_peers:\n    - \"/ip4/127.0.0.1/tcp/4001\"\n",
		},
		{
			name: "invalid_relay_mode",
			yaml: "network:\n  relay:\n    mode: open-proxy\n",
		},
		{
			name: "excessive_expiry",
			yaml: "share:\n  default_expiry: 72h\n",
		},
		{
			name: "unknown_field",
			yaml: "unknown_section:\n  foo: bar\n",
		},
		{
			name: "invalid_bind_ip",
			yaml: "connect:\n  default_local_bind: not-an-ip\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(p, []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(p); err == nil {
				t.Fatalf("expected Load to fail for %s", tc.name)
			}
		})
	}
}

func TestLoadValidConfigWithBootstrapPeer(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	yamlData := `
network:
  quic: true
  tcp: true
  mdns: false
  bootstrap_peers:
    - "/ip4/127.0.0.1/tcp/4001/p2p/12D3KooWDpJ7As7BWAwRMfu1VU2WCqNjvq387JEYKDBj4kx6nXTN"
  relay:
    mode: coordination-only
share:
  default_expiry: "10m"
  max_connections: 3
logging:
  level: "debug"
`
	if err := os.WriteFile(p, []byte(yamlData), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load valid config failed: %v", err)
	}
	if cfg.Network.MDNS {
		t.Fatalf("expected mdns false")
	}
	if cfg.Network.Relay.Mode != RelayModeCoordinationOnly {
		t.Fatalf("expected coordination-only relay mode, got %q", cfg.Network.Relay.Mode)
	}
	if cfg.Share.MaxConnections != 3 {
		t.Fatalf("expected max_connections 3, got %d", cfg.Share.MaxConnections)
	}
}
