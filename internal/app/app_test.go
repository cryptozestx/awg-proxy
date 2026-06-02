package app

import (
	"bytes"
	"errors"
	"testing"
)

func TestRunReturnsUsageErrorForInvalidCLI(t *testing.T) {
	var stderr bytes.Buffer
	err := Runtime{Stderr: &stderr}.Run([]string{"awg-proxy"})
	if err == nil {
		t.Fatalf("Run succeeded, want error")
	}

	var usageErr UsageError
	if !errors.As(err, &usageErr) {
		t.Fatalf("Run error = %T, want UsageError", err)
	}
	if !usageErr.BlankLineBeforeUsage {
		t.Fatalf("BlankLineBeforeUsage = false, want true")
	}
	if stderr.Len() != 0 {
		t.Fatalf("Run wrote usage directly to stderr; entrypoint should order error before usage")
	}
}

func TestRunReturnsUsageErrorForMissingConfig(t *testing.T) {
	err := Runtime{}.Run([]string{"awg-proxy", "shell", "-c", ""})
	if err == nil {
		t.Fatalf("Run succeeded, want error")
	}

	var usageErr UsageError
	if !errors.As(err, &usageErr) {
		t.Fatalf("Run error = %T, want UsageError", err)
	}
	if usageErr.BlankLineBeforeUsage {
		t.Fatalf("BlankLineBeforeUsage = true, want false")
	}
}

type stubGUILauncher struct {
	called bool
	opts   Options
	err    error
}

func (s *stubGUILauncher) LaunchGUI(opts Options) error {
	s.called = true
	s.opts = opts
	return s.err
}

func TestRunDispatchesGUIWithoutConfigParse(t *testing.T) {
	launcher := &stubGUILauncher{}
	err := Runtime{GUILauncher: launcher}.Run([]string{"awg-proxy", "gui"})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if !launcher.called {
		t.Fatalf("GUILauncher.LaunchGUI was not called")
	}
	if launcher.opts.Command != "gui" {
		t.Fatalf("opts.Command = %q, want gui", launcher.opts.Command)
	}
}

func TestRunReturnsLauncherError(t *testing.T) {
	launcher := &stubGUILauncher{err: errors.New("boom")}
	err := Runtime{GUILauncher: launcher}.Run([]string{"awg-proxy", "gui"})
	if err == nil || err.Error() != "boom" {
		t.Fatalf("Run error = %v, want boom", err)
	}
}
