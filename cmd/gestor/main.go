// O Gestor de Mercado: abre a janela (internal/janelas). Fica só com o que é do executável.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gestor/internal/janelas"
)

// versao é preenchida pelo scripts/build.sh (-ldflags "-X main.versao=...").
var versao = "desenvolvimento"

func opcao(args []string, nome string) string {
	for i, arg := range args {
		if valor, ok := strings.CutPrefix(strings.TrimLeft(arg, "-"), nome+"="); ok && strings.HasPrefix(arg, "-") {
			return valor
		}
		if (arg == "-"+nome || arg == "--"+nome) && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func pastaPadrao() string {
	base, err := os.UserConfigDir() // ~/Library/Application Support no macOS
	if err != nil {
		base = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(base, "GestorDeMercado")
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "-versao" {
		fmt.Println(versao)
		return
	}
	pasta := pastaPadrao()
	caminhoDB := filepath.Join(pasta, "dados.db")
	if banco := opcao(os.Args[1:], "banco"); banco != "" {
		caminhoDB = banco
		pasta = filepath.Dir(banco)
	}
	app, err := janelas.NovoApp(pasta, caminhoDB, versao)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Erro:", err)
		os.Exit(1)
	}
	if err := janelas.Rodar(app); err != nil {
		fmt.Fprintln(os.Stderr, "Erro:", err)
		os.Exit(1)
	}
}
