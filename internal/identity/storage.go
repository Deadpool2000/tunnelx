package identity

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

const (
	dirPerm  = 0o700
	filePerm = 0o600
)

// LoadOrCreate loads an existing libp2p private key from path, or creates and
// persists a new Ed25519 key if the file does not exist yet.
// The boolean return value is true when a new identity was created.
func LoadOrCreate(path string) (crypto.PrivKey, peer.ID, bool, error) {
	if path == "" {
		return nil, "", false, fmt.Errorf("identity path must not be empty")
	}

	priv, id, err := Load(path)
	if err == nil {
		return priv, id, false, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, "", false, err
	}

	priv, id, err = Generate()
	if err != nil {
		return nil, "", false, err
	}
	if err := Save(path, priv); err != nil {
		return nil, "", false, err
	}
	return priv, id, true, nil
}

// Load reads and validates a persisted libp2p private key from path.
func Load(path string) (crypto.PrivKey, peer.ID, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", fmt.Errorf("read identity file %q: %w", path, err)
	}
	if len(data) == 0 {
		return nil, "", fmt.Errorf("identity file %q is empty", path)
	}
	priv, err := crypto.UnmarshalPrivateKey(data)
	if err != nil {
		return nil, "", fmt.Errorf("parse identity file %q: %w", path, err)
	}
	id, err := peer.IDFromPrivateKey(priv)
	if err != nil {
		return nil, "", fmt.Errorf("derive peer ID from %q: %w", path, err)
	}
	return priv, id, nil
}

// Save writes priv atomically to path with restrictive permissions (0600 on Unix).
func Save(path string, priv crypto.PrivKey) error {
	if priv == nil {
		return fmt.Errorf("private key must not be nil")
	}
	raw, err := crypto.MarshalPrivateKey(priv)
	if err != nil {
		return fmt.Errorf("marshal private key: %w", err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return fmt.Errorf("create identity directory %q: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".identity-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary identity file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}

	if err := tmp.Chmod(filePerm); err != nil {
		cleanup()
		return fmt.Errorf("restrict identity file permissions: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		cleanup()
		return fmt.Errorf("write identity file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync identity file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temporary identity file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("persist identity file %q: %w", path, err)
	}
	_ = os.Chmod(path, filePerm)
	return nil
}
