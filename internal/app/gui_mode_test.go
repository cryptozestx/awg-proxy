package app

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"awg-proxy/internal/guictl"
)

type fakeManager struct {
	mu          sync.Mutex
	imported    []string
	addCalled   int
	removeArg   string
	started     int
	stopped     int
	logsCalls   int
	startErr    error
	importState guictl.State
	importCount int
	rules       []guictl.Rule
}

func (f *fakeManager) ImportConfig(src string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.imported = append(f.imported, src)
	return nil
}

func (f *fakeManager) GetState() (guictl.State, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.importState, f.importCount, nil
}

func (f *fakeManager) GetRules() ([]guictl.Rule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rules, nil
}

func (f *fakeManager) AddRule(r guictl.Rule) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addCalled++
	return nil
}

func (f *fakeManager) RemoveRule(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removeArg = id
	return nil
}

func (f *fakeManager) ImportRules(src string) (guictl.ImportResult, error) {
	return guictl.ImportResult{Added: 1}, nil
}

func (f *fakeManager) StartProxy(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started++
	return f.startErr
}

func (f *fakeManager) StopProxy(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped++
	return nil
}

func (f *fakeManager) Logs(n int) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logsCalls++
	return "log", nil
}

func TestAppGetStateReturnsWailsShape(t *testing.T) {
	confPath := filepath.Join(t.TempDir(), "x.conf")
	since := "2026-06-02T12:00:00Z"
	mgr := &fakeManager{
		importState: guictl.State{ConfigPath: confPath, Running: true, RunningSince: &since},
		importCount: 3,
	}
	a := NewApp(mgr)
	st, err := a.GetState()
	if err != nil {
		t.Fatalf("GetState: %v", err)
	}
	if st.ConfigPath != confPath {
		t.Fatalf("ConfigPath = %q, want %q", st.ConfigPath, confPath)
	}
	if st.ConfigName != "x.conf" {
		t.Fatalf("ConfigName = %q, want x.conf", st.ConfigName)
	}
	if st.RulesCount != 3 {
		t.Fatalf("RulesCount = %d, want 3", st.RulesCount)
	}
	if !st.Running {
		t.Fatalf("Running = false, want true")
	}
	if st.RunningSince == nil || *st.RunningSince != since {
		t.Fatalf("RunningSince = %v, want %s", st.RunningSince, since)
	}
}

func TestAppStartProxyForwardsError(t *testing.T) {
	mgr := &fakeManager{startErr: errors.New("boom")}
	a := NewApp(mgr)
	if err := a.StartProxy(); err == nil {
		t.Fatalf("StartProxy succeeded, want error")
	}
}

func TestAppStopProxyForwardsSuccess(t *testing.T) {
	mgr := &fakeManager{}
	a := NewApp(mgr)
	if err := a.StopProxy(); err != nil {
		t.Fatalf("StopProxy: %v", err)
	}
	if mgr.stopped != 1 {
		t.Fatalf("stopped = %d, want 1", mgr.stopped)
	}
}

func TestAppAddAndRemoveRuleForwardToManager(t *testing.T) {
	mgr := &fakeManager{}
	a := NewApp(mgr)
	if err := a.AddRule(guictl.Rule{Type: "ip", Value: "10.0.0.1"}); err != nil {
		t.Fatalf("AddRule: %v", err)
	}
	if err := a.RemoveRule("ip:10.0.0.1"); err != nil {
		t.Fatalf("RemoveRule: %v", err)
	}
	if mgr.addCalled != 1 {
		t.Fatalf("addCalled = %d, want 1", mgr.addCalled)
	}
	if mgr.removeArg != "ip:10.0.0.1" {
		t.Fatalf("removeArg = %q", mgr.removeArg)
	}
}

type recordingLauncher struct {
	opts Options
	err  error
}

func (r *recordingLauncher) LaunchGUI(opts Options) error {
	r.opts = opts
	return r.err
}

func TestRunGUIModeLaunchesWailsApp(t *testing.T) {
	rec := &recordingLauncher{}
	r := Runtime{GUILauncher: rec}
	if err := r.runGUIMode(Options{Command: "gui"}); err != nil {
		t.Fatalf("runGUIMode: %v", err)
	}
	if rec.opts.Command != "gui" {
		t.Fatalf("launcher received opts = %+v", rec.opts)
	}
}

func TestRunGUIModeReturnsLauncherError(t *testing.T) {
	rec := &recordingLauncher{err: errors.New("wails crashed")}
	r := Runtime{GUILauncher: rec}
	if err := r.runGUIMode(Options{Command: "gui"}); err == nil {
		t.Fatalf("runGUIMode succeeded with crashing launcher, want error")
	}
}
