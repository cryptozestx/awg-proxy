package app

import (
	"awg-proxy/internal/config"
	"fmt"
	"io"
	"os"
)

type UsageError struct {
	Err                  error
	BlankLineBeforeUsage bool
}

func (e UsageError) Error() string {
	return e.Err.Error()
}

func (e UsageError) Unwrap() error {
	return e.Err
}

type GUILauncher interface {
	LaunchGUI(opts Options) error
}

type Runtime struct {
	Stdout     io.Writer
	Stderr     io.Writer
	GUILauncher GUILauncher
}

func Run(args []string) error {
	return Runtime{}.Run(args)
}

func (r Runtime) Run(args []string) error {
	stdout := r.stdout()

	opts, err := ParseCLI(args)
	if err != nil {
		return UsageError{Err: err, BlankLineBeforeUsage: true}
	}

	if opts.Command == "gui" {
		return r.runGUIMode(opts)
	}

	if opts.ConfigPath == "" {
		return UsageError{Err: fmt.Errorf("configuration file path is required")}
	}

	fmt.Fprintf(stdout, "[awg-proxy] Parsing configuration: %s...\n", opts.ConfigPath)
	cfg, err := config.Parse(opts.ConfigPath)
	if err != nil {
		return fmt.Errorf("configuration parse error: %w", err)
	}
	fmt.Fprintln(stdout, "[awg-proxy] Configuration parsed successfully.")

	if opts.Command == "tunnel" {
		return r.runTunnelMode(cfg, opts)
	}

	return r.runProxyMode(cfg, opts)
}

func (r Runtime) runGUIMode(opts Options) error {
	if r.GUILauncher == nil {
		return fmt.Errorf("gui mode requires a GUI launcher (binary was not built with the gui tag)")
	}
	return r.GUILauncher.LaunchGUI(opts)
}

func (r Runtime) stdout() io.Writer {
	if r.Stdout != nil {
		return r.Stdout
	}
	return os.Stdout
}

func (r Runtime) stderr() io.Writer {
	if r.Stderr != nil {
		return r.Stderr
	}
	return os.Stderr
}
