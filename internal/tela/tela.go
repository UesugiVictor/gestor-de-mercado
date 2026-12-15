// Package tela guarda a tela do app: HTML, CSS e JavaScript em dist/, embutidos no binário.
// É o mesmo padrão do Orby: sem framework, sem build Node.
package tela

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var arquivos embed.FS

// Arquivos devolve a tela com o index.html na raiz.
func Arquivos() fs.FS {
	raiz, err := fs.Sub(arquivos, "dist")
	if err != nil {
		panic(err) // só falharia se dist/ sumisse do código, e aí o programa nem compila
	}
	return raiz
}
