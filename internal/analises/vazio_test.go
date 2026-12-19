package analises

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"gestor/internal/banco"
	"gestor/internal/catalogo"
	"gestor/internal/compras"
)

// Regressão do bug da inicialização: listas vazias precisam virar [] no JSON, nunca null
// (a tela chama .includes/.map/.length direto nelas).
func TestListasVaziasViramArrayNoJSON(t *testing.T) {
	d, err := banco.Abrir(filepath.Join(t.TempDir(), "dados.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Fechar()
	cat := &catalogo.Servico{C: d.C}
	comp := &compras.Servico{C: d.C, Cat: cat}
	ana := &Servico{C: d.C}

	listas := map[string]any{}
	listas["Meses"], err = ana.Meses()
	if err != nil {
		t.Fatal(err)
	}
	r, err := ana.ResumoDoMes("2026-12")
	if err != nil {
		t.Fatal(err)
	}
	listas["PorCategoria"] = r.PorCategoria
	listas["Ultimas"] = r.Ultimas
	listas["HistoricoPrecos"], err = ana.HistoricoPrecos(1)
	if err != nil {
		t.Fatal(err)
	}
	listas["RankingMercados"], err = ana.RankingMercados(0)
	if err != nil {
		t.Fatal(err)
	}
	listas["ListarCompras"], err = comp.Listar("")
	if err != nil {
		t.Fatal(err)
	}
	listas["ListarMercados"], err = cat.ListarMercados()
	if err != nil {
		t.Fatal(err)
	}
	listas["ListarProdutos"], err = cat.ListarProdutos("")
	if err != nil {
		t.Fatal(err)
	}
	listas["ListarAliases"], err = cat.ListarAliases(1)
	if err != nil {
		t.Fatal(err)
	}
	compra, err := comp.Criar(compras.Compra{Data: "2026-12-14T10:00", Origem: "manual", TotalCentavos: 0})
	if err != nil {
		t.Fatal(err)
	}
	c, err := comp.Obter(compra)
	if err != nil {
		t.Fatal(err)
	}
	listas["Itens"] = c.Itens

	for nome, lista := range listas {
		dados, err := json.Marshal(lista)
		if err != nil {
			t.Fatal(err)
		}
		if string(dados) == "null" {
			t.Errorf("%s serializou como null; a tela quebra com .includes/.map/.length", nome)
		}
	}
}
