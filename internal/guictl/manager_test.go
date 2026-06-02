package guictl

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func writeValidAWGConf(t *testing.T, path string) {
	t.Helper()
	body := "[Interface]\nPrivateKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\nAddress = 10.0.0.2/32\n\n[Peer]\nPublicKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\nEndpoint = 203.0.113.10:51820\nAllowedIPs = 0.0.0.0/0\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("WriteFile conf: %v", err)
	}
}

type fakeWorker struct {
	mu      sync.Mutex
	started []startCall
	stopped int
	err     error
	running bool
}

type startCall struct {
	config string
	rules  string
}

func (f *fakeWorker) Start(config, rules string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, startCall{config, rules})
	if f.err == nil {
		f.running = true
	}
	return f.err
}

func (f *fakeWorker) Stop() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped++
	if f.err == nil {
		f.running = false
	}
	return f.err
}

func (f *fakeWorker) Running() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}

type capturingEvents struct {
	mu     sync.Mutex
	events []eventCall
}

type eventCall struct {
	name string
	data map[string]any
}

func (c *capturingEvents) Emit(name string, data map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, eventCall{name: name, data: data})
}

func setupManager(t *testing.T) (*Manager, *fakeWorker, *capturingEvents, string) {
	t.Helper()
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	rulesPath := filepath.Join(dir, "rules.conf")
	confPath := filepath.Join(dir, "current.conf")
	worker := &fakeWorker{}
	events := &capturingEvents{}
	mgr, err := NewManager(ManagerConfig{
		StatePath: statePath,
		RulesPath: rulesPath,
		SelfPath:  "/usr/bin/awg-proxy",
		Elevate:   &recordingElevation{},
		Worker:    worker,
		Events:    events.Emit,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return mgr, worker, events, confPath
}

func TestManagerImportConfigCopiesAndPersists(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source.conf")
	writeValidAWGConf(t, src)
	mgr, _, _, _ := setupManager(t)
	if err := mgr.ImportConfig(src); err != nil {
		t.Fatalf("ImportConfig: %v", err)
	}
	state, count, err := mgr.GetState()
	if err != nil {
		t.Fatalf("GetState: %v", err)
	}
	if state.ConfigPath == "" {
		t.Fatalf("ConfigPath empty after import")
	}
	if _, err := os.Stat(state.ConfigPath); err != nil {
		t.Fatalf("copied config not present: %v", err)
	}
	_ = count
}

func TestManagerImportConfigRejectsInvalidSource(t *testing.T) {
	mgr, _, _, _ := setupManager(t)
	bad := filepath.Join(t.TempDir(), "bad.conf")
	if err := os.WriteFile(bad, []byte("not a real config"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := mgr.ImportConfig(bad); err == nil {
		t.Fatalf("ImportConfig on invalid source succeeded, want error")
	}
}

func TestManagerAddAndRemoveRuleEmitsEvents(t *testing.T) {
	mgr, _, events, _ := setupManager(t)
	if err := mgr.AddRule(Rule{Type: "ip", Value: "10.0.0.1"}); err != nil {
		t.Fatalf("AddRule: %v", err)
	}
	if err := mgr.AddRule(Rule{Type: "ip", Value: "10.0.0.1"}); err != nil {
		t.Fatalf("AddRule duplicate: %v", err)
	}
	rules, err := mgr.GetRules()
	if err != nil {
		t.Fatalf("GetRules: %v", err)
	}
	if len(rules) != 1 {
		t.Fatalf("len(rules) = %d, want 1", len(rules))
	}
	if err := mgr.RemoveRule(rules[0].ID); err != nil {
		t.Fatalf("RemoveRule: %v", err)
	}
	events.mu.Lock()
	defer events.mu.Unlock()
	if len(events.events) < 2 {
		t.Fatalf("expected at least 2 events, got %d", len(events.events))
	}
}

func TestManagerStartProxyDelegatesToWorker(t *testing.T) {
	mgr, worker, events, confPath := setupManager(t)
	writeValidAWGConf(t, confPath)
	if err := mgr.ImportConfig(confPath); err != nil {
		t.Fatalf("ImportConfig: %v", err)
	}
	if err := mgr.AddRule(Rule{Type: "ip", Value: "10.0.0.1"}); err != nil {
		t.Fatalf("AddRule: %v", err)
	}
	if err := mgr.StartProxy(context.Background()); err != nil {
		t.Fatalf("StartProxy: %v", err)
	}
	worker.mu.Lock()
	defer worker.mu.Unlock()
	if len(worker.started) != 1 {
		t.Fatalf("worker.started = %d, want 1", len(worker.started))
	}
	if worker.started[0].config == "" {
		t.Fatalf("worker received empty config path")
	}
	events.mu.Lock()
	defer events.mu.Unlock()
	if len(events.events) == 0 || events.events[len(events.events)-1].name != "proxyStateChanged" {
		t.Fatalf("last event = %+v, want proxyStateChanged", events.events)
	}
}

func TestManagerGetStateIncludesLiveWorkerState(t *testing.T) {
	mgr, worker, _, confPath := setupManager(t)
	writeValidAWGConf(t, confPath)
	if err := mgr.ImportConfig(confPath); err != nil {
		t.Fatalf("ImportConfig: %v", err)
	}
	if err := mgr.StartProxy(context.Background()); err != nil {
		t.Fatalf("StartProxy: %v", err)
	}

	state, _, err := mgr.GetState()
	if err != nil {
		t.Fatalf("GetState: %v", err)
	}
	if !state.Running {
		t.Fatalf("state.Running = false, want true")
	}
	if state.RunningSince == nil {
		t.Fatalf("state.RunningSince is nil, want start time")
	}

	if err := mgr.StopProxy(context.Background()); err != nil {
		t.Fatalf("StopProxy: %v", err)
	}
	if worker.Running() {
		t.Fatalf("worker still running after StopProxy")
	}
	state, _, err = mgr.GetState()
	if err != nil {
		t.Fatalf("GetState after stop: %v", err)
	}
	if state.Running {
		t.Fatalf("state.Running = true after stop, want false")
	}
	if state.RunningSince != nil {
		t.Fatalf("state.RunningSince = %v after stop, want nil", state.RunningSince)
	}
}

func TestManagerStartProxyRefusesWithoutConfig(t *testing.T) {
	mgr, _, _, _ := setupManager(t)
	if err := mgr.StartProxy(context.Background()); err == nil {
		t.Fatalf("StartProxy without config succeeded, want error")
	}
}

func TestManagerStartProxyReturnsElevationError(t *testing.T) {
	dir := t.TempDir()
	confPath := filepath.Join(dir, "current.conf")
	writeValidAWGConf(t, confPath)
	mgr, _, _, _ := setupManager(t)
	if err := mgr.ImportConfig(confPath); err != nil {
		t.Fatalf("ImportConfig: %v", err)
	}
	mgr.worker = failingWorker{err: errors.New("auth required")}
	err := mgr.StartProxy(context.Background())
	if err == nil {
		t.Fatalf("StartProxy succeeded with failing worker, want error")
	}
}

type failingWorker struct{ err error }

func (f failingWorker) Start(string, string) error { return f.err }
func (f failingWorker) Stop() error                { return f.err }
func (f failingWorker) Running() bool              { return false }
