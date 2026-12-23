// Command genicon writes build/appicon.png from the tray icon drawing.
//
//	go run ./tools/genicon
package main

import (
	"image/png"
	"log"
	"os"

	"usage-stats/internal/icon"
)

func main() {
	f, err := os.Create("build/appicon.png")
	if err != nil {
		log.Fatal(err)
	}
	if err := png.Encode(f, icon.Rings(512, icon.Ring{Fraction: 0.62}, icon.Ring{Fraction: 0.35})); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
}
