package main

import (
	"log"
	"os"
	"slices"

	"usage-stats/internal/config"
)

func main() {
	// `usage-stats status` and `usage-stats help` print and exit without
	// starting the app.
	if handled, code := runCLI(os.Args[1:], os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}
	store, err := config.Load()
	if err != nil {
		log.Printf("config: %v (using defaults)", err)
	}
	if err := runApp(store, slices.Contains(os.Args[1:], "--autostart")); err != nil {
		log.Fatal(err)
	}
}
