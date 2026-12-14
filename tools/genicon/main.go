// Command genicon writes build/appicon.png from the tray icon drawing.
//
//	go run ./tools/genicon
package main

import (
	"log"
	"os"

	"usage-stats/internal/icon"
)

func main() {
	png := icon.Rings(512, icon.Ring{Fraction: 0.62}, icon.Ring{Fraction: 0.35})
	if err := os.WriteFile("build/appicon.png", png, 0o644); err != nil {
		log.Fatal(err)
	}
}
