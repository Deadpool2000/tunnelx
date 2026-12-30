package identity

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLoadOrCreatePersistenceAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "identity.key")

	priv1, id1, created1, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("LoadOrCreate create failed: %v", err)
	}
	if !created1 {
		t.Fatalf("expected created=true on first call")
	}
	if priv1 == nil || id1 == "" {
		t.Fatalf("expected non-empty key and peer ID")
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat identity file: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("expected 0600 permissions, got %o", perm)
		}
	}

	_, id2, created2, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("LoadOrCreate reload failed: %v", err)
	}
	if created2 {
		t.Fatalf("expected created=false on second call")
	}
	if id1 != id2 {
		t.Fatalf("peer ID changed across reload: %s != %s", id1, id2)
	}
}

func TestLoadRejectsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.key")
	if err := os.WriteFile(path, []byte("corrupt-key-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := LoadOrCreate(path); err == nil {
		t.Fatalf("expected error loading corrupt identity file")
	}
}
