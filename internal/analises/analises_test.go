package analises

import (
	"math"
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

// TestPrecoBaseUniversal cobre os casos matemáticos obrigatórios da migration 008:
// balança (kg/g), embalagem (500g/250g/12un em 'un'), sem pack_size e quantidade 0.
func TestPrecoBaseUniversal(t *testing.T) {
	casos := []struct {
		nome        string
		quantidade  float64
		unidade     string
		unitario    int64
		total       int64
		packSize    float64
		packUnit    string
		base        float64
		unidadeBase string
	}{
		{"2 pacotes de café 500g", 2, "un", 1800, 3600, 500, "g", 3600, "kg"},
		{"1 pacote de café 250g", 1, "un", 1990, 1990, 250, "g", 7960, "kg"},
		{"fardo 12 rolos", 1, "un", 2400, 2400, 12, "un", 200, "un"},
		{"queijo na balança", 0.35, "kg", 5000, 1750, 0, "", 5000, "kg"},
		{"350g na balança", 350, "g", 2, 799, 0, "", 799.0 / 350 * 1000, "kg"},
		{"sem pack_size", 3, "un", 450, 1350, 0, "", 450, "un"},
		{"quantidade zero com pack", 0, "un", 1990, 0, 250, "g", 7960, "kg"},
		{"quantidade zero sem pack", 0, "un", 500, 0, 0, "", 500, "un"},
		{"embalagem em litros", 2, "un", 500, 1000, 1, "L", 500, "L"},
		{"embalagem em ml", 1, "un", 350, 350, 350, "ml", 1000, "L"},
	}
	d, err := banco.Abrir(filepath.Join(t.TempDir(), "dados.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Fechar()
	if _, err := d.C.Exec(`INSERT INTO purchases (id, purchased_at, total_cents, source, status)
		VALUES (1, '2026-12-10T10:00', 0, 'manual', 'confirmed')`); err != nil {
		t.Fatal(err)
	}
	for i, c := range casos {
		if _, err := d.C.Exec(`INSERT INTO products (id, canonical_name, pack_size, pack_unit) VALUES (?,?,?,?)`,
			i+1, c.nome, c.packSize, c.packUnit); err != nil {
			t.Fatal(err)
		}
		if _, err := d.C.Exec(`INSERT INTO items (purchase_id, product_id, raw_name, quantity, unit, unit_price_cents, total_cents)
			VALUES (1, ?, 'X', ?, ?, ?, ?)`, i+1, c.quantidade, c.unidade, c.unitario, c.total); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			var base float64
			var unidade string
			if err := d.C.QueryRow("SELECT base_unit_price_cents, base_unit FROM v_price_history WHERE product_id=?", i+1).
				Scan(&base, &unidade); err != nil {
				t.Fatal(err)
			}
			if math.Abs(base-c.base) > 1e-6 || unidade != c.unidadeBase {
				t.Fatalf("base=%v %q, esperava %v %q", base, unidade, c.base, c.unidadeBase)
			}
		})
	}
}

// TestHistoricoPrecosGrupo: o histórico unificado da família junta as marcas do grupo,
// da observação mais recente para a mais antiga, com o nome do SKU específico.
func TestHistoricoPrecosGrupo(t *testing.T) {
	d, err := banco.Abrir(filepath.Join(t.TempDir(), "dados.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Fechar()
	cat := &catalogo.Servico{C: d.C}
	ana := &Servico{C: d.C}
	gid, err := cat.SalvarGrupo(catalogo.GrupoItem{Nome: "Café Torrado", UnidadeBase: "kg", Essencial: true})
	if err != nil {
		t.Fatal(err)
	}
	p1, err := cat.SalvarProduto(catalogo.Produto{Nome: "Café Pilão 500g", GrupoID: gid, PackSize: 500, PackUnit: "g"})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := cat.SalvarProduto(catalogo.Produto{Nome: "Café Melitta 250g", GrupoID: gid, PackSize: 250, PackUnit: "g"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.C.Exec(`INSERT INTO purchases (id, purchased_at, total_cents, source, status)
		VALUES (1, '2026-12-01T10:00', 3600, 'manual', 'confirmed'), (2, '2026-12-10T10:00', 1990, 'manual', 'confirmed')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.C.Exec(`INSERT INTO items (purchase_id, product_id, raw_name, quantity, unit, unit_price_cents, total_cents)
		VALUES (1, ?, 'CAFE PILAO 500G', 2, 'un', 1800, 3600), (2, ?, 'CAFE MELITTA 250G', 1, 'un', 1990, 1990)`, p1, p2); err != nil {
		t.Fatal(err)
	}
	pontos, err := ana.HistoricoPrecosGrupo(gid)
	if err != nil || len(pontos) != 2 {
		t.Fatalf("histórico do grupo: %v (%v)", pontos, err)
	}
	if pontos[0].ProdutoNome != "Café Melitta 250g" || pontos[0].PrecoBaseCentavos != 7960 || pontos[0].UnidadeBase != "kg" {
		t.Fatalf("observação mais recente errada: %+v", pontos[0])
	}
	if pontos[1].ProdutoNome != "Café Pilão 500g" || pontos[1].PrecoBaseCentavos != 3600 {
		t.Fatalf("observação anterior errada: %+v", pontos[1])
	}
}
