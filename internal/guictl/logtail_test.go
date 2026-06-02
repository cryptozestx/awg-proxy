package guictl

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestRingBufferRetainsLastNLines(t *testing.T) {
	buf := newRingBuffer(3)
	buf.push("a")
	buf.push("b")
	buf.push("c")
	buf.push("d")
	got := buf.snapshot()
	want := []string{"b", "c", "d"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("snapshot[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestTailReaderStreamsNewLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "worker.log")
	if err := os.WriteFile(path, []byte("first\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	buf := newRingBuffer(100)
	var mu sync.Mutex
	stop := make(chan struct{})
	tail := newTailer(path, buf)
	tail.start(stop)

	if err := os.WriteFile(path, []byte("first\nsecond\nthird\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		snap := buf.snapshot()
		return len(snap) >= 3 && snap[2] == "third"
	})
	close(stop)
}

func waitFor(t *testing.T, pred func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if pred() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("condition not met within 2s")
}
