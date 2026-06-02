package guictl

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Elevator is the part of Elevation used by WorkerManager. Defined as an
// interface so the test stub does not need to import the real Elevation.
type Elevator interface {
	RunElevated(ctx context.Context, shellCmd, prompt string) error
}

// WorkerManagerConfig describes the worker subprocess wiring.
type WorkerManagerConfig struct {
	SelfPath     string
	Elevate      Elevator
	PIDFile      string
	StopFile     string
	LogFile      string
	StateDir     string
	PollInterval time.Duration
	PIDAlive     func(pid int) bool
}

func (c *WorkerManagerConfig) withDefaults() {
	if c.PollInterval <= 0 {
		c.PollInterval = 2 * time.Second
	}
	if c.PIDAlive == nil {
		c.PIDAlive = defaultPIDAlive
	}
}

func defaultPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscallKill0(pid)
	return err == nil
}

// syscallKill0 is syscall.Kill(pid, 0) wrapped so tests can substitute it.
var syscallKill0 = func(pid int) error {
	return rawKill(pid, 0)
}

// WorkerManager spawns and supervises the elevated tunnel subprocess.
type WorkerManager struct {
	cfg WorkerManagerConfig

	mu      sync.Mutex
	running bool
	pid     int
	stopped chan struct{}
}

// NewWorkerManager constructs a WorkerManager. The config is copied with
// defaults applied.
func NewWorkerManager(cfg WorkerManagerConfig) *WorkerManager {
	cfg.withDefaults()
	return &WorkerManager{cfg: cfg}
}

// Running reports whether the worker is currently considered running.
func (w *WorkerManager) Running() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.running
}

func (w *WorkerManager) markRunning(pid int) {
	w.mu.Lock()
	w.running = true
	w.pid = pid
	w.stopped = make(chan struct{})
	w.mu.Unlock()
	go w.supervise(pid)
}

func (w *WorkerManager) markStopped() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.running {
		return
	}
	w.running = false
	if w.stopped != nil {
		close(w.stopped)
		w.stopped = nil
	}
	w.pid = 0
}

// Start validates that config and rules exist, asks Elevation to launch the
// detached worker, and reads the PID that the elevated shell wrote to the
// PID file. The elevated shell exits immediately after writing the PID, so
// Start returns while the worker is still running.
func (w *WorkerManager) Start(configPath, rulesPath string) error {
	if w.Running() {
		return errors.New("worker is already running")
	}
	if _, err := os.Stat(configPath); err != nil {
		return fmt.Errorf("config not found: %w", err)
	}
	if _, err := os.Stat(rulesPath); err != nil {
		return fmt.Errorf("rules not found: %w", err)
	}
	if err := os.MkdirAll(w.cfg.StateDir, 0o700); err != nil {
		return fmt.Errorf("create state dir: %w", err)
	}
	if err := os.Remove(w.cfg.StopFile); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("clear stale stop file: %w", err)
	}
	if err := os.Remove(w.cfg.PIDFile); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("clear stale pid file: %w", err)
	}
	if err := os.Remove(w.cfg.LogFile); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("clear stale worker log: %w", err)
	}

	shellCmd := fmt.Sprintf(
		`%q tunnel -c %q --rules %q --stop-file %q </dev/null >%q 2>&1 & echo $! > %q; exit 0`,
		w.cfg.SelfPath, configPath, rulesPath, w.cfg.StopFile, w.cfg.LogFile, w.cfg.PIDFile,
	)
	if err := w.cfg.Elevate.RunElevated(context.Background(), shellCmd, "awg-proxy wants to configure the VPN tunnel."); err != nil {
		return fmt.Errorf("elevate worker: %w", err)
	}

	pid, err := readPIDFile(w.cfg.PIDFile)
	if err != nil {
		return fmt.Errorf("worker did not write pid: %w", err)
	}
	if !w.cfg.PIDAlive(pid) {
		return w.workerExitedError(pid)
	}
	w.markRunning(pid)
	return nil
}

func (w *WorkerManager) workerExitedError(pid int) error {
	var tail string
	for attempt := 0; attempt < 10; attempt++ {
		logText, err := os.ReadFile(w.cfg.LogFile)
		if err == nil {
			tail = strings.TrimSpace(string(logText))
			if tail != "" {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if tail == "" {
		return fmt.Errorf("worker pid %d is not alive", pid)
	}

	const maxLogChars = 400
	if len(tail) > maxLogChars {
		tail = tail[len(tail)-maxLogChars:]
	}
	return fmt.Errorf("worker exited during startup (pid %d): %s", pid, tail)
}

// Stop signals the worker to exit by creating the stop file (a sentinel
// the worker polls) and waits up to 5s for the worker to die. SIGINT is
// NOT used: the worker is root-owned and the GUI process is unprivileged,
// so kill(2) is denied. The stop-file mechanism is a contract the worker
// implements (see Task 8b).
func (w *WorkerManager) Stop() error {
	w.mu.Lock()
	if !w.running {
		w.mu.Unlock()
		return errors.New("worker is not running")
	}
	stopped := w.stopped
	w.mu.Unlock()

	if err := os.WriteFile(w.cfg.StopFile, []byte("stop\n"), 0o600); err != nil {
		return fmt.Errorf("write stop file: %w", err)
	}

	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		// Last-resort escalation. The worker is root-owned; we still try
		// SIGKILL in case macOS policies allow it for the user's own
		// elevated process. If it fails, we report the error.
		if err := rawKill(w.pid, 9); err != nil {
			return fmt.Errorf("worker did not exit after 5s; SIGKILL also failed: %w", err)
		}
		select {
		case <-stopped:
		case <-time.After(2 * time.Second):
			return errors.New("worker did not exit after SIGKILL")
		}
	}
	_ = os.Remove(w.cfg.PIDFile)
	w.markStopped()
	return nil
}

// supervise polls PIDAlive at cfg.PollInterval. When the worker exits, it
// marks the manager as stopped.
func (w *WorkerManager) supervise(pid int) {
	ticker := time.NewTicker(w.cfg.PollInterval)
	defer ticker.Stop()
	for {
		w.mu.Lock()
		stopped := w.stopped
		w.mu.Unlock()
		if stopped == nil {
			return
		}
		if !w.cfg.PIDAlive(pid) {
			_ = os.Remove(w.cfg.PIDFile)
			w.markStopped()
			return
		}
		select {
		case <-stopped:
			return
		case <-ticker.C:
		}
	}
}

func readPIDFile(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(string(trimNewline(data)))
	if err != nil {
		return 0, fmt.Errorf("parse pid: %w", err)
	}
	if pid <= 0 {
		return 0, fmt.Errorf("invalid pid %d", pid)
	}
	return pid, nil
}

func trimNewline(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r' || b[len(b)-1] == ' ') {
		b = b[:len(b)-1]
	}
	return b
}
