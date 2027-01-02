//go:build windows

package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	winopt "github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()

	err := wails.Run(&options.App{
		Title:            "CleanWin Explorer",
		Width:            1240,
		Height:           780,
		MinWidth:         880,
		MinHeight:        540,
		Frameless:        true,
		BackgroundColour: &options.RGBA{R: 32, G: 32, B: 32, A: 255},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: false,
			CSSDropProperty:    "--wails-drop-target",
			CSSDropValue:       "drop",
		},
		Bind: []any{
			app,
		},
		Windows: &winopt.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                winopt.SystemDefault,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
