package analises

import (
	"path/filepath"
	"testing"

	"gestor/internal/banco"
	"gestor/internal/catalogo"
	"gestor/internal/compras"
)

func TestResumoDoMesEPrecoNormalizado(t *testing.T) {
	d, err := banco.Abrir(filepath.Join(t.TempDir(), "dados.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Fechar()
	cat := &catalogo.Servico{C: d.C}
	comp := &compras.Servico{C: d.C, Cat: cat}
	ana := &Servico{C: d.C}

	produtoID, err := cat.SalvarProduto(catalogo.Produto{Nome: "Arroz 5kg", CategoriaID: 4})
	if err != nil {
		t.Fatal(err)
	}
	// Compra confirmada em dezembro: arroz 5 kg a R$ 25,00 (500 centavos/kg) + item sem categoria.
	_, err = comp.Criar(compras.Compra{
		Data: "2026-12-05T10:00", Origem: "manual", Status: "confirmed", TotalCentavos: 3000,
		Itens: []compras.Item{
			{NomeBruto: "ARROZ T1 5KG", ProdutoID: produtoID, Quantidade: 5, Unidade: "kg", PrecoUnitarioCentavos: 500, TotalCentavos: 2500},
			{NomeBruto: "SACOLA", Quantidade: 1, TotalCentavos: 500},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Rascunho não pode entrar nas contas.
	_, err = comp.Criar(compras.Compra{
		Data: "2026-12-20T10:00", Origem: "llm", Status: "review", TotalCentavos: 9999,
		Itens: []compras.Item{{NomeBruto: "RASCUNHO", Quantidade: 1, TotalCentavos: 9999}},
	})
	if err != nil {
		t.Fatal(err)
	}

	r, err := ana.ResumoDoMes("2026-12")
	if err != nil {
		t.Fatal(err)
	}
	if r.TotalCentavos != 3000 || r.NumCompras != 1 {
		t.Fatalf("resumo errado: %+v", r)
	}
	var arroz int64
	for _, g := range r.PorCategoria {
		if g.CategoriaID == 4 {
			arroz = g.Centavos
		}
	}
	if arroz != 2500 {
		t.Fatalf("gasto de mercearia = %d, esperava 2500", arroz)
	}

	pontos, err := ana.HistoricoPrecos(produtoID)
	if err != nil || len(pontos) != 1 {
		t.Fatalf("histórico: %v %v", pontos, err)
	}
	if pontos[0].UnidadeBase != "kg" || pontos[0].PrecoBaseCentavos != 500 {
		t.Fatalf("preço base errado: %+v", pontos[0])
	}

	meses, err := ana.Meses()
	if err != nil || len(meses) != 1 || meses[0] != "2026-12" {
		t.Fatalf("meses: %v %v", meses, err)
	}
}

func TestResumoDoMesIncluiDescontos(t *testing.T) {
	d, err := banco.Abrir(filepath.Join(t.TempDir(), "dados.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Fechar()
	comp := &compras.Servico{C: d.C, Cat: &catalogo.Servico{C: d.C}}
	ana := &Servico{C: d.C}
	// Nota paga 1000 com itens somando 1200: desconto de 200 registrado.
	_, err = comp.Criar(compras.Compra{
		Data: "2026-12-05T10:00", Origem: "qrcode", Status: "confirmed", TotalCentavos: 1000,
		Itens: []compras.Item{{NomeBruto: "A", Quantidade: 1, TotalCentavos: 1200}},
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := ana.ResumoDoMes("2026-12")
	if err != nil {
		t.Fatal(err)
	}
	if r.TotalCentavos != 1000 || r.DescontoCentavos != 200 {
		t.Fatalf("resumo: total=%d desconto=%d, esperava 1000/200", r.TotalCentavos, r.DescontoCentavos)
	}
}
