package guictl

import (
	"path/filepath"
	"testing"
	"time"
)

func TestStateStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store := NewStateStore(filepath.Join(dir, "state.json"))
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	if err := store.Save(State{ConfigPath: "/tmp/vpn.conf", ConfigImportedAt: now}); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if got.ConfigPath != "/tmp/vpn.conf" {
		t.Fatalf("ConfigPath = %q", got.ConfigPath)
	}
	if !got.ConfigImportedAt.Equal(now) {
		t.Fatalf("ConfigImportedAt = %v, want %v", got.ConfigImportedAt, now)
	}
}

func TestStateStoreMissingFileReturnsEmpty(t *testing.T) {
	store := NewStateStore(filepath.Join(t.TempDir(), "state.json"))
	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if got.ConfigPath != "" {
		t.Fatalf("ConfigPath = %q, want empty", got.ConfigPath)
	}
}

func TestStateStoreWritesAtomically(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	store := NewStateStore(path)
	if err := store.Save(State{ConfigPath: "a"}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := store.Save(State{ConfigPath: "b"}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.ConfigPath != "b" {
		t.Fatalf("ConfigPath = %q, want b", got.ConfigPath)
	}
}
