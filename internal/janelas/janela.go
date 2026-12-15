package janelas

import (
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/runtime"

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
		// Instância única: duas janelas no mesmo SQLite/config.json/backups disputariam
		// escrita (config sobrescrito, banco travado). A segunda abertura só traz a
		// janela existente para frente.
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "br.gestordemercado.app",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				if app.ctx == nil {
					return // ainda no startup: a janela já vai aparecer
				}
				runtime.WindowUnminimise(app.ctx)
				runtime.Show(app.ctx)
			},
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
