// WireLens for the desktop: the dashboard of scripts/wirelens over SSH.
package main

import (
	"embed"
	"io/fs"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
)

//go:embed frontend/src
var files embed.FS

func main() {
	assets, err := fs.Sub(files, "frontend/src")
	if err != nil {
		log.Fatal(err)
	}
	app := &App{}
	err = wails.Run(&options.App{
		Title:            "WireLens Network TAP",
		Width:            1080,
		Height:           800,
		MinWidth:         760,
		MinHeight:        520,
		BackgroundColour: options.NewRGB(27, 29, 31), // The page is always dark
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind:             []any{app},
		Mac:              &mac.Options{TitleBar: mac.TitleBarHiddenInset(), Appearance: mac.NSAppearanceNameDarkAqua},
	})
	if err != nil {
		log.Fatal(err)
	}
}
