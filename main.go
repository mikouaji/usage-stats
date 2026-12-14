package main

import (
	"embed"
	"log"
	"os"
	"slices"

	"github.com/wailsapp/wails/v3/pkg/application"

	"usage-stats/internal/config"
	"usage-stats/internal/usage"
)

//go:embed all:frontend/dist
var assets embed.FS

func init() {
	application.RegisterEvent[usage.Snapshot](eventUsage)
	application.RegisterEvent[config.Settings](eventSettings)
	application.RegisterEvent[application.Void](eventFit)
}

func main() {
	// `usage-stats status` and `usage-stats help` print and exit without
	// starting the app.
	if handled, code := runCLI(os.Args[1:], os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}
	autostarted := slices.Contains(os.Args[1:], "--autostart")

	store, err := config.Load()
	if err != nil {
		log.Printf("config: %v (using defaults)", err)
	}
	svc := NewAppService(store)

	app := application.New(application.Options{
		Name:        "usage-stats",
		Description: "Usage limits and resets for Claude Code and OpenCode",
		Services:    []application.Service{application.NewService(svc)},
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Linux: application.LinuxOptions{
			ProgramName:                   "usage-stats",
			ApplicationID:                 "local.usagestats.UsageStats",
			DisableQuitOnLastWindowClosed: true,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "local.usagestats.app",
			// Launching the app again (for example from the launcher) shows
			// the window.
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				go svc.show() // waits for KWin, so not on the GTK main loop
			},
		},
		OnShutdown: svc.onShutdown,
	})

	svc.attach(app, autostarted)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
