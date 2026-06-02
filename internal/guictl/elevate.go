package guictl

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
)

// ErrElevationCancelled is returned when the user dismisses the macOS
// administrator password prompt.
var ErrElevationCancelled = errors.New("elevation cancelled by user")

// Elevation runs shell commands with administrator privileges through
// osascript's Apple Events bridge.
type Elevation struct {
	binPath string
	// observe is called with the osascript argv in tests. nil in production.
	observe func(argv []string)
}

// NewElevation constructs a production Elevation that invokes /usr/bin/osascript.
func NewElevation() *Elevation {
	return &Elevation{binPath: "osascript"}
}

// NewElevationWithBinary is the test constructor.
func NewElevationWithBinary(binPath string, observe func(argv []string)) *Elevation {
	return &Elevation{binPath: binPath, observe: observe}
}

// RunElevated executes shellCmd inside a root-elevated Apple Events shell.
// The prompt is shown to the user in the macOS authentication dialog.
func (e *Elevation) RunElevated(ctx context.Context, shellCmd, prompt string) error {
	script := fmt.Sprintf(
		`do shell script %q with administrator privileges with prompt %q`,
		shellCmd, prompt,
	)
	args := []string{"-e", script}
	if e.observe != nil {
		e.observe(args)
	}
	cmd := exec.CommandContext(ctx, e.binPath, args...)
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return ErrElevationCancelled
		}
		return fmt.Errorf("elevation failed: %w", err)
	}
	return nil
}
