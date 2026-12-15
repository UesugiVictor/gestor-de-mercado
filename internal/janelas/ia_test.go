package janelas

import (
	"path/filepath"
	"testing"

	"gestor/internal/compras"
	"gestor/internal/extracao"
)

func novoAppTeste(t *testing.T) *App {
	t.Helper()
	pasta := t.TempDir()
	app, err := NovoApp(pasta, filepath.Join(pasta, "dados.db"), "teste")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.db.Fechar() })
	return app
}

func TestPortaoDeOrcamento(t *testing.T) {
	app := novoAppTeste(t)
	if !app.iaDentroDoOrcamento() {
		t.Fatal("com orçamento padrão e uso zero deveria estar dentro")
	}
	// Estoura o orçamento do mês: 3 US$ de custo registrado vs 2 US$ de limite.
	app.registrarUsoIA(extracao.Uso{TokensEntrada: 2_000_000, TokensSaida: 0}) // 2M × 1,5 = 3 US$
	if app.iaDentroDoOrcamento() {
		t.Fatal("orçamento estourado deveria bloquear novas chamadas")
	}
	u, err := app.ObterUsoIA()
	if err != nil {
		t.Fatal(err)
	}
	if u.Chamadas != 1 || u.CustoMicroUSD != 3_000_000 {
		t.Fatalf("uso registrado errado: %+v", u)
	}
}

func TestStatusIAVisivel(t *testing.T) {
	app := novoAppTeste(t)
	// Sem chave: o status precisa dizer o motivo, nunca falhar em silêncio.
	app.cfg.ChaveAPI = ""
	c := compras.Compra{Itens: []compras.Item{{NomeBruto: "ITEM DESCONHECIDO"}}}
	status := app.sugerirClassificacao(&c)
	if status == "" {
		t.Fatal("status vazio: a tela não mostraria o motivo")
	}
	u, _ := app.ObterUsoIA()
	if u.UltimoStatus == "" {
		t.Fatal("ia_status não registrou a tentativa")
	}
	// Com orçamento estourado, o motivo também aparece.
	app.cfg.ChaveAPI = "chave-falsa"
	app.registrarUsoIA(extracao.Uso{TokensEntrada: 2_000_000})
	status = app.sugerirClassificacao(&c)
	if status == "" {
		t.Fatal("status vazio com orçamento estourado")
	}
}