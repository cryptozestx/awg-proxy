package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"awg-proxy/internal/app"
	"awg-proxy/internal/guictl"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// newManager constructs the production guictl.Manager pinned to
// ~/Library/Application Support/awg-proxy.
func newManager(selfPath string) (*guictl.Manager, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("locate home: %w", err)
	}
	stateDir := filepath.Join(home, "Library", "Application Support", "awg-proxy")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, fmt.Errorf("create state dir: %w", err)
	}
	return guictl.NewManager(guictl.ManagerConfig{
		StatePath: filepath.Join(stateDir, "state.json"),
		RulesPath: filepath.Join(stateDir, "rules.conf"),
		SelfPath:  selfPath,
		Elevate:   guictl.NewElevation(),
		Events: func(name string, data map[string]any) {
			wailsruntime.EventsEmit(context.Background(), name, data)
		},
	})
}

// Compile-time assertion: *guictl.Manager must satisfy app.ManagerBackend.
var _ app.ManagerBackend = (*guictl.Manager)(nil)
