package app

import (
	"context"
	"fmt"

	"awg-proxy/internal/guictl"
)

// State is the frontend-shaped state. It is *not* the same as
// guictl.State: it adds derived fields (ConfigName, Running, RunningSince)
// that the GUI needs but the persistent store does not.
type State struct {
	ConfigPath   string  `json:"configPath"`
	ConfigName   string  `json:"configName"`
	RulesCount   int     `json:"rulesCount"`
	Running      bool    `json:"running"`
	RunningSince *string `json:"runningSince,omitempty"`
}

// ManagerBackend is the dependency that App needs. The real implementation
// is *guictl.Manager; tests pass a fake.
type ManagerBackend = guictl.ManagerBackend

// App is the Wails-bindable type. All exported methods become JS bindings.
type App struct {
	backend guictl.ManagerBackend
}

func NewApp(b guictl.ManagerBackend) *App {
	return &App{backend: b}
}

// GetState returns the frontend-shaped state. The mapping from
// guictl.State + count to the App State lives here so the JSON contract
// is owned by the app package.
func (a *App) GetState() (State, error) {
	ms, count, err := a.backend.GetState()
	if err != nil {
		return State{}, err
	}
	name := ""
	if ms.ConfigPath != "" {
		name = baseName(ms.ConfigPath)
	}
	return State{
		ConfigPath:   ms.ConfigPath,
		ConfigName:   name,
		RulesCount:   count,
		Running:      ms.Running,
		RunningSince: ms.RunningSince,
	}, nil
}

func (a *App) ImportConfig(src string) error {
	if src == "" {
		return fmt.Errorf("source path is empty")
	}
	return a.backend.ImportConfig(src)
}

func (a *App) GetRules() ([]guictl.Rule, error) {
	return a.backend.GetRules()
}

func (a *App) AddRule(r guictl.Rule) error {
	return a.backend.AddRule(r)
}

func (a *App) RemoveRule(id string) error {
	return a.backend.RemoveRule(id)
}

func (a *App) ImportRules(src string) (guictl.ImportResult, error) {
	return a.backend.ImportRules(src)
}

func (a *App) StartProxy() error {
	return a.backend.StartProxy(context.Background())
}

func (a *App) StopProxy() error {
	return a.backend.StopProxy(context.Background())
}

func (a *App) GetLogs() (string, error) {
	return a.backend.Logs(100)
}

func baseName(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			return path[i+1:]
		}
	}
	return path
}
