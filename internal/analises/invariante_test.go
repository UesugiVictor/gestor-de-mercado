package analises

import (
	"path/filepath"
	"testing"

	"gestor/internal/banco"
)

// Inserções direto em SQL: o teste fixa o estado do banco, independente de como compras
// calcula o desconto.
func abrirComDados(t *testing.T, sqls ...string) *Servico {
	t.Helper()
	d, err := banco.Abrir(filepath.Join(t.TempDir(), "dados.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Fechar() })
	for _, q := range sqls {
		if _, err := d.C.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return &Servico{C: d.C}
}

func TestResumoDoMesBarrasMenosDescontoIgualTotal(t *testing.T) {
	ana := abrirComDados(t,
		`INSERT INTO purchases (id, purchased_at, total_cents, discount_cents, source, status) VALUES
			(1, '2026-12-05T10:00', 1000, 200, 'qrcode', 'confirmed'), -- desconto: itens 1200
			(2, '2026-12-06T10:00', 1500,   0, 'qrcode', 'confirmed'), -- item faltando: itens 1000
			(3, '2026-12-07T10:00',  300,   0, 'manual', 'confirmed'), -- manual: itens = total
			(4, '2026-12-08T10:00', 9999,   0, 'llm',    'review'),    -- rascunho fora
			(5, '2026-11-08T10:00', 9999,   0, 'qrcode', 'confirmed')  -- outro mês fora`,
		`INSERT INTO items (purchase_id, raw_name, quantity, unit, unit_price_cents, total_cents, category_id) VALUES
			(1, 'A', 1, 'un', 700, 700, 4),
			(1, 'B', 1, 'un', 500, 500, 4),
			(2, 'C', 1, 'un', 1000, 1000, 1),
			(3, 'D', 1, 'un', 300, 300, NULL),
			(4, 'E', 1, 'un', 1, 1, 1),
			(5, 'F', 1, 'un', 1, 1, 1)`,
	)
	r, err := ana.ResumoDoMes("2026-12")
	if err != nil {
		t.Fatal(err)
	}
	var soma int64
	for _, g := range r.PorCategoria {
		soma += g.Centavos
	}
	if soma-r.DescontoCentavos != r.TotalCentavos {
		t.Fatalf("Σ barras (%d) − desconto (%d) ≠ total (%d): %+v", soma, r.DescontoCentavos, r.TotalCentavos, r.PorCategoria)
	}
	esperado := []GastoCategoria{
		{CategoriaID: 4, Nome: "Mercearia e Grãos", Centavos: 1200},
		{CategoriaID: 1, Nome: "Hortifruti", Centavos: 1000},
		{CategoriaID: 0, Nome: "Não detalhado", Cor: "#64748b", Centavos: 500},
		{CategoriaID: 0, Nome: "Sem categoria", Centavos: 300},
	}
	if len(r.PorCategoria) != len(esperado) {
		t.Fatalf("barras = %+v, esperava %d", r.PorCategoria, len(esperado))
	}
	for i, e := range esperado {
		g := r.PorCategoria[i]
		if g.CategoriaID != e.CategoriaID || g.Nome != e.Nome || g.Centavos != e.Centavos || (e.Cor != "" && g.Cor != e.Cor) {
			t.Errorf("barra %d = %+v, esperava %+v", i, g, e)
		}
	}
	if r.TotalCentavos != 2800 || r.DescontoCentavos != 200 || r.NumCompras != 3 {
		t.Fatalf("resumo: %+v", r)
	}
}

func TestResumoDoMesSemBuracoNaoCriaBarra(t *testing.T) {
	ana := abrirComDados(t,
		`INSERT INTO purchases (id, purchased_at, total_cents, discount_cents, source, status) VALUES
			(1, '2026-12-05T10:00', 1000, 200, 'qrcode', 'confirmed')`,
		`INSERT INTO items (purchase_id, raw_name, unit_price_cents, total_cents, category_id) VALUES (1, 'A', 1200, 1200, 4)`,
	)
	r, err := ana.ResumoDoMes("2026-12")
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range r.PorCategoria {
		if g.Nome == "Não detalhado" {
			t.Fatalf("barra Não detalhado sem buraco: %+v", r.PorCategoria)
		}
	}
}

func TestMediaArredondada(t *testing.T) {
	casos := []struct {
		total int64
		n     int
		quer  int64
	}{
		{0, 0, 0},
		{100, 0, 0},
		{10, 3, 3},    // 3,33
		{11, 3, 4},    // 3,67: truncar dava 3
		{5, 2, 3},     // 2,5: meio centavo sobe
		{201, 2, 101}, // 100,5
		{2800, 3, 933},
	}
	for _, c := range casos {
		if got := mediaArredondada(c.total, c.n); got != c.quer {
			t.Errorf("mediaArredondada(%d, %d) = %d, esperava %d", c.total, c.n, got, c.quer)
		}
	}
}

func TestTicketMedioArredonda(t *testing.T) {
	ana := abrirComDados(t,
		`INSERT INTO stores (id, name) VALUES (1, 'Mercado A')`,
		`INSERT INTO purchases (store_id, purchased_at, total_cents, source, status) VALUES
			(1, '2026-12-05T10:00', 100, 'manual', 'confirmed'),
			(1, '2026-12-06T10:00', 101, 'manual', 'confirmed')`,
	)
	r, err := ana.ResumoDoMes("2026-12")
	if err != nil {
		t.Fatal(err)
	}
	if r.TicketMedioCentavos != 101 {
		t.Fatalf("ticket médio do mês = %d, esperava 101 (100,5 arredondado)", r.TicketMedioCentavos)
	}
	ranking, err := ana.RankingMercados(0)
	if err != nil || len(ranking) != 1 {
		t.Fatalf("ranking: %v %v", ranking, err)
	}
	if ranking[0].TicketMedio != 101 {
		t.Fatalf("ticket médio do mercado = %d, esperava 101", ranking[0].TicketMedio)
	}
}

func TestUltimasDoMesDesempataPorID(t *testing.T) {
	ana := abrirComDados(t,
		`INSERT INTO purchases (id, purchased_at, total_cents, source, status) VALUES
			(1, '2026-12-05T10:00', 100, 'manual', 'confirmed'),
			(2, '2026-12-05T10:00', 200, 'manual', 'confirmed'),
			(3, '2026-12-05T10:00', 300, 'manual', 'confirmed')`,
	)
	ultimas, err := ana.ultimasDoMes("2026-12", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(ultimas) != 2 || ultimas[0].ID != 3 || ultimas[1].ID != 2 {
		t.Fatalf("últimas = %+v, esperava ids 3 e 2", ultimas)
	}
}

func TestHistoricoPrecosGramasComPrecisao(t *testing.T) {
	ana := abrirComDados(t,
		`INSERT INTO products (id, canonical_name, default_unit) VALUES (1, 'Queijo', 'g')`,
		`INSERT INTO purchases (id, purchased_at, total_cents, source, status) VALUES (1, '2026-12-05T10:00', 799, 'qrcode', 'confirmed')`,
		`INSERT INTO items (purchase_id, product_id, raw_name, quantity, unit, unit_price_cents, total_cents)
			VALUES (1, 1, 'QUEIJO 350G', 350, 'g', 2, 799)`,
	)
	pontos, err := ana.HistoricoPrecos(1)
	if err != nil || len(pontos) != 1 {
		t.Fatalf("histórico: %v %v", pontos, err)
	}
	p := pontos[0]
	// 799/350 × 1000 = 2282,857… ¢/kg (R$ 22,83/kg), não 2000 do unitário truncado.
	if p.UnidadeBase != "kg" || p.PrecoBaseCentavos < 2282.85 || p.PrecoBaseCentavos > 2282.86 {
		t.Fatalf("preço base = %+v, esperava ≈2282,857 ¢/kg", p)
	}
}
