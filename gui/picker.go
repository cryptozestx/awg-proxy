package main

import (
	"context"
	"fmt"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Picker exposes native macOS file-picker dialogs to the frontend. It is
// bound separately from App because it depends on the Wails runtime,
// which the App struct (in internal/app) cannot import.
type Picker struct {
	ctx context.Context
}

func newPicker() *Picker {
	return &Picker{}
}

// attach stores the Wails startup context for later use in file dialogs.
// Called from main.go's OnStartup hook.
func (p *Picker) attach(ctx context.Context) {
	p.ctx = ctx
}

// PickConfigFile opens a native dialog for selecting an AmneziaWG .conf
// file. Returns the absolute path or an empty string if the user
// cancelled.
func (p *Picker) PickConfigFile() (string, error) {
	if p.ctx == nil {
		return "", fmt.Errorf("picker not initialised")
	}
	return wailsruntime.OpenFileDialog(p.ctx, wailsruntime.OpenDialogOptions{
		Title: "Select AmneziaWG configuration",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "AmneziaWG config (*.conf)", Pattern: "*.conf"},
			{DisplayName: "All files", Pattern: "*.*"},
		},
	})
}

// PickRulesFile opens a native dialog for selecting a bypass-rules file.
func (p *Picker) PickRulesFile() (string, error) {
	if p.ctx == nil {
		return "", fmt.Errorf("picker not initialised")
	}
	return wailsruntime.OpenFileDialog(p.ctx, wailsruntime.OpenDialogOptions{
		Title: "Select bypass rules file",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Rules files (*.rules *.conf *.txt)", Pattern: "*.rules;*.conf;*.txt"},
			{DisplayName: "All files", Pattern: "*.*"},
		},
	})
}
