package guictl

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// fakeOsascript is a small shell script that prints its arguments so tests
// can observe the exact osascript invocation produced by Elevation.
func writeFakeOsascript(t *testing.T, exitCode int, stderr string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "osascript")
	script := "#!/bin/sh\n"
	if stderr != "" {
		script += "echo \"" + stderr + "\" 1>&2\n"
	}
	script += "printf '%s\\n' \"$@\"\n"
	script += "exit " + itoa(exitCode) + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	negative := n < 0
	if negative {
		n = -n
	}
	digits := []byte{}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	if negative {
		digits = append([]byte{'-'}, digits...)
	}
	return string(digits)
}

func TestElevationRunSuccessInvokesOsascript(t *testing.T) {
	path := writeFakeOsascript(t, 0, "")
	var captured [][]string
	el := NewElevationWithBinary(path, func(argv []string) { captured = append(captured, argv) })
	if err := el.RunElevated(context.Background(), "echo hi", "test prompt"); err != nil {
		t.Fatalf("RunElevated: %v", err)
	}
	if len(captured) != 1 {
		t.Fatalf("captured = %d invocations, want 1", len(captured))
	}
	args := captured[0]
	if len(args) < 2 || args[0] != "-e" {
		t.Fatalf("args = %v, want at least -e <script>", args)
	}
	script := args[1]
	for _, want := range []string{
		"do shell script",
		"echo hi",
		"with administrator privileges",
		"with prompt",
		"test prompt",
	} {
		if !contains(script, want) {
			t.Fatalf("script missing %q: %s", want, script)
		}
	}
}

func TestElevationRunCancelledByUser(t *testing.T) {
	path := writeFakeOsascript(t, 1, "")
	el := NewElevationWithBinary(path, nil)
	err := el.RunElevated(context.Background(), "echo hi", "prompt")
	if err == nil {
		t.Fatalf("RunElevated succeeded, want error")
	}
	if !errors.Is(err, ErrElevationCancelled) {
		t.Fatalf("error = %v, want ErrElevationCancelled", err)
	}
}

func TestElevationRunOsascriptMissing(t *testing.T) {
	el := NewElevationWithBinary(filepath.Join(t.TempDir(), "no-such-binary"), nil)
	err := el.RunElevated(context.Background(), "echo hi", "prompt")
	if err == nil {
		t.Fatalf("RunElevated succeeded, want error")
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
