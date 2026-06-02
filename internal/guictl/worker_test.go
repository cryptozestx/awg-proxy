package guictl

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type recordingElevation struct {
	mu       sync.Mutex
	calls    []string
	failNext error
	pidFile  string
	logFile  string
	logText  string
}

func (r *recordingElevation) RunElevated(_ context.Context, shellCmd, _ string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, shellCmd)
	if r.failNext != nil {
		return r.failNext
	}
	// Simulate the elevated shell writing the PID file. In production, the
	// shell command's `echo $! > <pidfile>` does this; in tests we don't
	// run a real shell, so the stub writes a fake PID.
	if r.pidFile != "" {
		_ = os.WriteFile(r.pidFile, []byte("99999\n"), 0o600)
	}
	if r.logFile != "" {
		_ = os.WriteFile(r.logFile, []byte(r.logText), 0o600)
	}
	return nil
}

func validAWGConf(t *testing.T, path string) {
	t.Helper()
	body := "[Interface]\nPrivateKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\nAddress = 10.0.0.2/32\n\n[Peer]\nPublicKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\nEndpoint = 203.0.113.10:51820\nAllowedIPs = 0.0.0.0/0\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("WriteFile conf: %v", err)
	}
}

func TestWorkerManagerStartComposesDetachedShellCommand(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "current.conf")
	rules := filepath.Join(dir, "rules.conf")
	validAWGConf(t, conf)
	if err := os.WriteFile(rules, []byte(""), 0o600); err != nil {
		t.Fatalf("WriteFile rules: %v", err)
	}
	el := &recordingElevation{pidFile: filepath.Join(dir, "worker.pid")}
	wm := NewWorkerManager(WorkerManagerConfig{
		SelfPath:     "/Applications/AWG Proxy.app/Contents/MacOS/awg-proxy",
		Elevate:      el,
		PIDFile:      filepath.Join(dir, "worker.pid"),
		StopFile:     filepath.Join(dir, "stop"),
		LogFile:      filepath.Join(dir, "worker.log"),
		StateDir:     dir,
		PollInterval: 50 * time.Millisecond,
		PIDAlive:     func(pid int) bool { return true },
	})
	if err := wm.Start(conf, rules); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(el.calls) != 1 {
		t.Fatalf("elevation calls = %d, want 1", len(el.calls))
	}
	cmd := el.calls[0]
	for _, want := range []string{
		"/Applications/AWG Proxy.app/Contents/MacOS/awg-proxy",
		"tunnel",
		"-c", conf,
		"--rules", rules,
		"--stop-file",
		filepath.Join(dir, "stop"),
		"echo $!",
		"exit 0",
	} {
		if !contains(cmd, want) {
			t.Fatalf("shell command missing %q: %s", want, cmd)
		}
	}
	// CRITICAL: the command must NOT contain `nohup`, `disown`, or `wait $!`.
	// `nohup` fails under osascript with "can't detach from console", `disown`
	// is not available in the non-interactive shell, and `wait` would keep
	// osascript blocked until the worker exits.
	if contains(cmd, "nohup") {
		t.Fatalf("shell command must not contain `nohup`: %s", cmd)
	}
	if contains(cmd, "disown") {
		t.Fatalf("shell command must not contain `disown`: %s", cmd)
	}
	if contains(cmd, "wait $!") {
		t.Fatalf("shell command must not contain `wait $!`: %s", cmd)
	}
}

func TestWorkerManagerStartFailsOnElevationError(t *testing.T) {
	dir := t.TempDir()
	el := &recordingElevation{failNext: errors.New("auth required")}
	wm := NewWorkerManager(WorkerManagerConfig{
		SelfPath:     "/usr/bin/awg-proxy",
		Elevate:      el,
		PIDFile:      filepath.Join(dir, "worker.pid"),
		StopFile:     filepath.Join(dir, "stop"),
		LogFile:      filepath.Join(dir, "worker.log"),
		StateDir:     dir,
		PollInterval: 50 * time.Millisecond,
		PIDAlive:     func(int) bool { return true },
	})
	err := wm.Start(filepath.Join(dir, "current.conf"), filepath.Join(dir, "rules.conf"))
	if err == nil {
		t.Fatalf("Start succeeded, want error")
	}
	if wm.Running() {
		t.Fatalf("Running = true, want false")
	}
}

func TestWorkerManagerStartRequiresExistingConfigAndRules(t *testing.T) {
	dir := t.TempDir()
	el := &recordingElevation{}
	wm := NewWorkerManager(WorkerManagerConfig{
		SelfPath:     "/usr/bin/awg-proxy",
		Elevate:      el,
		PIDFile:      filepath.Join(dir, "worker.pid"),
		StopFile:     filepath.Join(dir, "stop"),
		LogFile:      filepath.Join(dir, "worker.log"),
		StateDir:     dir,
		PollInterval: 50 * time.Millisecond,
		PIDAlive:     func(int) bool { return true },
	})
	if err := wm.Start(filepath.Join(dir, "missing.conf"), filepath.Join(dir, "rules.conf")); err == nil {
		t.Fatalf("Start succeeded with missing config, want error")
	}
	if err := wm.Start(filepath.Join(dir, "current.conf"), filepath.Join(dir, "missing.rules")); err == nil {
		t.Fatalf("Start succeeded with missing rules, want error")
	}
}

func TestWorkerManagerStartRejectsSecondStart(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "current.conf")
	validAWGConf(t, conf)
	if err := os.WriteFile(filepath.Join(dir, "rules.conf"), []byte(""), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	wm := NewWorkerManager(WorkerManagerConfig{
		SelfPath:     "/usr/bin/awg-proxy",
		Elevate:      &recordingElevation{pidFile: filepath.Join(dir, "worker.pid")},
		PIDFile:      filepath.Join(dir, "worker.pid"),
		StopFile:     filepath.Join(dir, "stop"),
		LogFile:      filepath.Join(dir, "worker.log"),
		StateDir:     dir,
		PollInterval: 50 * time.Millisecond,
		PIDAlive:     func(int) bool { return true },
	})
	if err := wm.Start(conf, filepath.Join(dir, "rules.conf")); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := wm.Start(conf, filepath.Join(dir, "rules.conf")); err == nil {
		t.Fatalf("second Start succeeded, want error")
	}
}

func TestWorkerManagerStartReportsStartupLogWhenWorkerDies(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "current.conf")
	rules := filepath.Join(dir, "rules.conf")
	logFile := filepath.Join(dir, "worker.log")
	validAWGConf(t, conf)
	if err := os.WriteFile(rules, []byte(""), 0o600); err != nil {
		t.Fatalf("WriteFile rules: %v", err)
	}
	if err := os.WriteFile(logFile, []byte("configuration parse error: bad endpoint\n"), 0o600); err != nil {
		t.Fatalf("WriteFile log: %v", err)
	}

	wm := NewWorkerManager(WorkerManagerConfig{
		SelfPath:     "/usr/bin/awg-proxy",
		Elevate:      &recordingElevation{pidFile: filepath.Join(dir, "worker.pid"), logFile: logFile, logText: "configuration parse error: bad endpoint\n"},
		PIDFile:      filepath.Join(dir, "worker.pid"),
		StopFile:     filepath.Join(dir, "stop"),
		LogFile:      logFile,
		StateDir:     dir,
		PollInterval: 50 * time.Millisecond,
		PIDAlive:     func(int) bool { return false },
	})

	err := wm.Start(conf, rules)
	if err == nil {
		t.Fatalf("Start succeeded, want error")
	}
	if !contains(err.Error(), "worker exited during startup") || !contains(err.Error(), "bad endpoint") {
		t.Fatalf("Start error = %q, want startup log excerpt", err)
	}
}

func TestWorkerManagerStartClearsStalePIDAndLogBeforeLaunch(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "current.conf")
	rules := filepath.Join(dir, "rules.conf")
	pidFile := filepath.Join(dir, "worker.pid")
	logFile := filepath.Join(dir, "worker.log")
	validAWGConf(t, conf)
	if err := os.WriteFile(rules, []byte(""), 0o600); err != nil {
		t.Fatalf("WriteFile rules: %v", err)
	}
	if err := os.WriteFile(pidFile, []byte("12345\n"), 0o600); err != nil {
		t.Fatalf("WriteFile stale pid: %v", err)
	}
	if err := os.WriteFile(logFile, []byte("nohup: can't detach from console\n"), 0o600); err != nil {
		t.Fatalf("WriteFile stale log: %v", err)
	}

	wm := NewWorkerManager(WorkerManagerConfig{
		SelfPath:     "/usr/bin/awg-proxy",
		Elevate:      &recordingElevation{},
		PIDFile:      pidFile,
		StopFile:     filepath.Join(dir, "stop"),
		LogFile:      logFile,
		StateDir:     dir,
		PollInterval: 50 * time.Millisecond,
		PIDAlive:     func(int) bool { return false },
	})

	err := wm.Start(conf, rules)
	if err == nil {
		t.Fatalf("Start succeeded, want error")
	}
	if contains(err.Error(), "nohup") {
		t.Fatalf("Start error reused stale log: %q", err)
	}
	if !contains(err.Error(), "worker did not write pid") {
		t.Fatalf("Start error = %q, want missing fresh pid error", err)
	}
	if _, err := os.Stat(pidFile); !os.IsNotExist(err) {
		t.Fatalf("stale pid file still exists: %v", err)
	}
	if _, err := os.Stat(logFile); !os.IsNotExist(err) {
		t.Fatalf("stale log file still exists: %v", err)
	}
}

func TestWorkerManagerStopWritesControlFile(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "worker.pid")
	stopFile := filepath.Join(dir, "stop")
	if err := os.WriteFile(pidFile, []byte("1234"), 0o600); err != nil {
		t.Fatalf("WriteFile pid: %v", err)
	}
	// PIDAlive returns true at first, false after a tick. This simulates
	// the worker reading the control file and exiting.
	calls := 0
	wm := NewWorkerManager(WorkerManagerConfig{
		SelfPath:     "/usr/bin/awg-proxy",
		Elevate:      &recordingElevation{},
		PIDFile:      pidFile,
		StopFile:     stopFile,
		LogFile:      filepath.Join(dir, "worker.log"),
		StateDir:     dir,
		PollInterval: 20 * time.Millisecond,
		PIDAlive:     func(int) bool { calls++; return calls == 1 },
	})
	wm.markRunning(1234)
	if err := wm.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if _, err := os.Stat(stopFile); err != nil {
		t.Fatalf("stop file was not created: %v", err)
	}
	if _, err := os.Stat(pidFile); !os.IsNotExist(err) {
		t.Fatalf("pid file still present: %v", err)
	}
}

func TestWorkerManagerStopRefusesIfNotRunning(t *testing.T) {
	dir := t.TempDir()
	wm := NewWorkerManager(WorkerManagerConfig{
		SelfPath:     "/usr/bin/awg-proxy",
		Elevate:      &recordingElevation{},
		PIDFile:      filepath.Join(dir, "worker.pid"),
		StopFile:     filepath.Join(dir, "stop"),
		LogFile:      filepath.Join(dir, "worker.log"),
		StateDir:     dir,
		PollInterval: 20 * time.Millisecond,
		PIDAlive:     func(int) bool { return true },
	})
	if err := wm.Stop(); err == nil {
		t.Fatalf("Stop on a non-running worker succeeded, want error")
	}
}
