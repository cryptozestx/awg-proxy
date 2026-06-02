package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"awg-proxy/internal/app"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func main() {
	if shouldRunCLI(os.Args) {
		if err := app.Run(os.Args); err != nil {
			fmt.Fprintf(os.Stderr, "awg-proxy: %v\n", err)
			var usageErr app.UsageError
			if errors.As(err, &usageErr) {
				if usageErr.BlankLineBeforeUsage {
					fmt.Fprintln(os.Stderr)
				}
				app.PrintUsage(os.Stderr)
			}
			os.Exit(1)
		}
		return
	}

	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "awg-proxy gui: locate executable: %v\n", err)
		os.Exit(1)
	}
	mgr, err := newManager(self)
	if err != nil {
		fmt.Fprintf(os.Stderr, "awg-proxy gui: %v\n", err)
		os.Exit(1)
	}
	a := app.NewApp(mgr)
	picker := newPicker()
	err = wails.Run(&options.App{
		Title:            "AWG Proxy",
		Width:            560,
		Height:           640,
		MinWidth:         560,
		MinHeight:        640,
		BackgroundColour: &options.RGBA{R: 24, G: 24, B: 27, A: 1},
		AssetServer:      &assetserver.Options{Assets: assetBundle},
		OnStartup: func(ctx context.Context) {
			picker.attach(ctx)
		},
		OnShutdown: func(ctx context.Context) {
			_ = mgr.StopProxy(ctx)
			wailsruntime.LogInfo(ctx, "awg-proxy GUI stopped")
		},
		Mac: &mac.Options{
			TitleBar:   mac.TitleBarHiddenInset(),
			Appearance: mac.NSAppearanceNameDarkAqua,
		},
		Bind: []interface{}{a, picker},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "awg-proxy gui: wails: %v\n", err)
		os.Exit(1)
	}
}

func shouldRunCLI(args []string) bool {
	if len(args) <= 1 {
		return false
	}
	switch args[1] {
	case "shell", "run", "server", "app", "tunnel":
		return true
	default:
		return false
	}
}
