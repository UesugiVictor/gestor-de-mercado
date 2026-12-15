package janelas

import (
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"

	"gestor/internal/tela"
)

// Rodar abre a janela e só volta quando ela fecha.
func Rodar(app *App) error {
	return wails.Run(&options.App{
		Title:     "Gestor de Mercado",
		Width:     1360,
		Height:    860,
		MinWidth:  1024,
		MinHeight: 680,
		AssetServer: &assetserver.Options{
			Assets: tela.Arquivos(),
		},
		BackgroundColour: &options.RGBA{R: 38, G: 44, B: 56, A: 1},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind: []interface{}{
			app,
		},
		Mac: &mac.Options{
			TitleBar: &mac.TitleBar{
				TitlebarAppearsTransparent: true,
				HideTitle:                  true,
				HideTitleBar:               false,
				FullSizeContent:            true,
				UseToolbar:                 false,
			},
			Appearance:           mac.NSAppearanceNameDarkAqua,
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			About: &mac.AboutInfo{
				Title:   "Gestor de Mercado",
				Message: "Gestor de Mercado, versão " + app.versao + "\nCompras de mercado a partir da foto da nota fiscal",
			},
		},
	})
}