package guictl

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"awg-proxy/internal/config"
)

// Worker is the part of WorkerManager that Manager depends on.
type Worker interface {
	Start(configPath, rulesPath string) error
	Stop() error
	Running() bool
}

// Events is the Wails-independent event sink. The Wails adapter will pass a
// closure that calls runtime.EventsEmit.
type Events func(name string, data map[string]any)

// ManagerConfig is the production configuration for Manager.
type ManagerConfig struct {
	StatePath string
	RulesPath string
	SelfPath  string
	Elevate   Elevator
	Worker    Worker
	Events    Events
}

// NewManager wires the stores and worker. The Worker field may be nil; in
// that case the manager creates a default WorkerManager from the other
// fields so the GUI works out of the box.
func NewManager(cfg ManagerConfig) (*Manager, error) {
	if cfg.Events == nil {
		cfg.Events = func(string, map[string]any) {}
	}
	if cfg.StatePath == "" || cfg.RulesPath == "" {
		return nil, fmt.Errorf("StatePath and RulesPath are required")
	}
	stateDir := filepath.Dir(cfg.StatePath)
	mgr := &Manager{
		state:     NewStateStore(cfg.StatePath),
		rules:     NewRulesStore(cfg.RulesPath),
		events:    cfg.Events,
		stateDir:  stateDir,
		rulesPath: cfg.RulesPath,
	}
	if cfg.Worker != nil {
		mgr.worker = cfg.Worker
	} else if cfg.Elevate != nil {
		mgr.worker = NewWorkerManager(WorkerManagerConfig{
			SelfPath: cfg.SelfPath,
			Elevate:  cfg.Elevate,
			PIDFile:  filepath.Join(stateDir, "worker.pid"),
			StopFile: filepath.Join(stateDir, "stop"),
			LogFile:  filepath.Join(stateDir, "worker.log"),
			StateDir: stateDir,
		})
	} else {
		return nil, fmt.Errorf("ManagerConfig needs either Worker or Elevate")
	}
	return mgr, nil
}

// ManagerBackend is the interface the Wails App depends on. It is
// implemented by *Manager and by test fakes.
type ManagerBackend interface {
	ImportConfig(src string) error
	GetState() (State, int, error)
	GetRules() ([]Rule, error)
	AddRule(r Rule) error
	RemoveRule(id string) error
	ImportRules(src string) (ImportResult, error)
	StartProxy(ctx context.Context) error
	StopProxy(ctx context.Context) error
	Logs(n int) (string, error)
}

// Manager is the public façade used by the Wails App.
type Manager struct {
	state        *StateStore
	rules        *RulesStore
	worker       Worker
	events       Events
	stateDir     string
	rulesPath    string
	mu           sync.Mutex
	runningSince *string
}

// ImportConfig validates the .conf, copies it into the state dir, and
// persists the path. It returns only an error; callers that need the new
// state call GetState afterwards.
func (m *Manager) ImportConfig(src string) error {
	if _, err := config.Parse(src); err != nil {
		return fmt.Errorf("parse config: %w", err)
	}
	state, err := m.state.Load()
	if err != nil {
		return err
	}
	dest := filepath.Join(m.stateDir, "current.conf")
	if err := copyFile(src, dest, 0o600); err != nil {
		return fmt.Errorf("copy config: %w", err)
	}
	state.ConfigPath = dest
	state.ConfigImportedAt = time.Now().UTC()
	return m.state.Save(state)
}

// GetState returns the current state plus the live rules count. The two
// are returned together so the GUI can paint the status card and the rules
// count in a single round trip.
func (m *Manager) GetState() (State, int, error) {
	state, err := m.state.Load()
	if err != nil {
		return State{}, 0, err
	}
	rules, err := m.rules.List()
	if err != nil {
		return State{}, 0, err
	}
	if m.worker.Running() {
		m.mu.Lock()
		runningSince := m.runningSince
		m.mu.Unlock()
		state.Running = true
		state.RunningSince = runningSince
	}
	return state, len(rules), nil
}

// GetRules returns the current rule list.
func (m *Manager) GetRules() ([]Rule, error) {
	return m.rules.List()
}

// AddRule appends a rule after validation.
func (m *Manager) AddRule(r Rule) error {
	if err := m.rules.Add(r); err != nil {
		return err
	}
	m.events("rulesChanged", map[string]any{})
	return nil
}

// RemoveRule removes a rule by ID.
func (m *Manager) RemoveRule(id string) error {
	if err := m.rules.Remove(id); err != nil {
		return err
	}
	m.events("rulesChanged", map[string]any{})
	return nil
}

// ImportRules merges a user-picked rules file into the existing rules.
func (m *Manager) ImportRules(src string) (ImportResult, error) {
	added, skipped, errs, err := m.rules.ImportFile(src)
	if err != nil {
		return ImportResult{}, err
	}
	m.events("rulesChanged", map[string]any{})
	return ImportResult{Added: added, Skipped: skipped, Errors: errs}, nil
}

// StartProxy starts the worker.
func (m *Manager) StartProxy(ctx context.Context) error {
	state, err := m.state.Load()
	if err != nil {
		return err
	}
	if state.ConfigPath == "" {
		return fmt.Errorf("import a configuration first")
	}
	if m.worker.Running() {
		return fmt.Errorf("proxy is already running")
	}
	if err := m.worker.Start(state.ConfigPath, m.rulesPath); err != nil {
		return err
	}
	since := time.Now().UTC().Format(time.RFC3339)
	m.mu.Lock()
	m.runningSince = &since
	m.mu.Unlock()
	m.events("proxyStateChanged", map[string]any{
		"running": true,
		"since":   since,
	})
	return nil
}

// StopProxy stops the worker.
func (m *Manager) StopProxy(ctx context.Context) error {
	if !m.worker.Running() {
		return fmt.Errorf("proxy is not running")
	}
	if err := m.worker.Stop(); err != nil {
		return err
	}
	m.mu.Lock()
	m.runningSince = nil
	m.mu.Unlock()
	m.events("proxyStateChanged", map[string]any{"running": false})
	return nil
}

// Logs returns the last N log lines from the worker log file.
func (m *Manager) Logs(n int) (string, error) {
	tail := NewLogTail(filepath.Join(m.stateDir, "worker.log"), n)
	return tail.Snapshot()
}

func copyFile(src, dest string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dest, data, mode)
}
