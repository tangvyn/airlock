package main

import (
	"embed"

	"airlock/internal/tray"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed assets/icons/tray_idle.ico
var trayIconIdle []byte

//go:embed assets/icons/tray_green.ico
var trayIconGreen []byte

//go:embed assets/icons/tray_amber.ico
var trayIconAmber []byte

//go:embed assets/icons/tray_red.ico
var trayIconRed []byte

func main() {
	app := NewApp(tray.Icons{
		Idle:  trayIconIdle,
		Green: trayIconGreen,
		Amber: trayIconAmber,
		Red:   trayIconRed,
	})

	err := wails.Run(&options.App{
		Title:         "Airlock v" + AppVersion,
		Width:         900,
		Height:        640,
		DisableResize: true,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 246, G: 245, B: 240, A: 1},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "airlock-antigravity-isolated-gateway-v1",
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				app.ShowWindow()
			},
		},
		OnStartup:     app.startup,
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.Light,
			CustomTheme: &windows.ThemeSettings{
				LightModeTitleBar:          windows.RGB(246, 245, 240),
				LightModeTitleBarInactive:  windows.RGB(246, 245, 240),
				LightModeTitleText:         windows.RGB(31, 30, 27),
				LightModeTitleTextInactive: windows.RGB(120, 116, 107),
				LightModeBorder:            windows.RGB(231, 228, 220),
				LightModeBorderInactive:    windows.RGB(231, 228, 220),
			},
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
