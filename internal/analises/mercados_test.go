package analises

import (
	"database/sql"
	"math"
	"path/filepath"
	"testing"
	"time"

	"gestor/internal/banco"
)

func montarMercados(t *testing.T) (*Servico, *sql.DB) {
	t.Helper()
	d, err := banco.Abrir(filepath.Join(t.TempDir(), "dados.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Fechar() })
	return &Servico{C: d.C}, d.C
}

func semearLoja(t *testing.T, db *sql.DB, nome, apelido string) int64 {
	t.Helper()
	r, err := db.Exec("INSERT INTO stores (name, nickname) VALUES (?,?)", nome, apelido)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := r.LastInsertId()
	return id
}

func semearGrupo(t *testing.T, db *sql.DB, nome string, categoriaID int64, base string) int64 {
	t.Helper()
	r, err := db.Exec("INSERT INTO item_groups (name, category_id, base_unit) VALUES (?,?,?)", nome, categoriaID, base)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := r.LastInsertId()
	return id
}

func semearProduto(t *testing.T, db *sql.DB, nome string, grupoID int64, pack float64, un string) int64 {
	t.Helper()
	r, err := db.Exec("INSERT INTO products (canonical_name, group_id, pack_size, pack_unit) VALUES (?,?,?,?)",
		nome, grupoID, pack, un)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := r.LastInsertId()
	return id
}

type itemSemente struct {
	produto int64
	qtd     float64
	un      string
	total   int64
}

func semearCompra(t *testing.T, db *sql.DB, loja int64, data string, itens ...itemSemente) {
	t.Helper()
	var soma int64
	for _, it := range itens {
		soma += it.total
	}
	r, err := db.Exec("INSERT INTO purchases (store_id, purchased_at, total_cents, source, status) VALUES (?,?,?,'manual','confirmed')",
		loja, data, soma)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := r.LastInsertId()
	for _, it := range itens {
		var unit int64
		if it.qtd > 0 {
			unit = int64(math.Round(float64(it.total) / it.qtd))
		}
		if _, err := db.Exec(`INSERT INTO items (purchase_id, product_id, raw_name, quantity, unit, unit_price_cents, total_cents)
			VALUES (?,?,'X',?,?,?,?)`, id, it.produto, it.qtd, it.un, unit, it.total); err != nil {
			t.Fatal(err)
		}
	}
}

// cestaUniforme semeia 2 mercados com os mesmos 3 grupos em kg; B é 10% mais barato em
// todos. Devolve os ids dos mercados.
func cestaUniforme(t *testing.T, db *sql.DB, dataA, dataB string) (int64, int64) {
	t.Helper()
	a := semearLoja(t, db, "Mercado A", "")
	b := semearLoja(t, db, "Mercado B", "")
	g1 := semearGrupo(t, db, "Café Torrado", 4, "kg")
	g2 := semearGrupo(t, db, "Arroz Branco", 4, "kg")
	g3 := semearGrupo(t, db, "Feijão Carioca", 4, "kg")
	p1 := semearProduto(t, db, "Café Pilão 500g", g1, 500, "g")
	p2 := semearProduto(t, db, "Arroz T1 5kg", g2, 5, "kg")
	p3 := semearProduto(t, db, "Feijão 1kg", g3, 1, "kg")
	semearCompra(t, db, a, dataA,
		itemSemente{p1, 2, "un", 3600}, // 3600 ¢/kg
		itemSemente{p2, 1, "un", 2500}, // 500 ¢/kg
		itemSemente{p3, 1, "un", 800})  // 800 ¢/kg
	semearCompra(t, db, b, dataB,
		itemSemente{p1, 2, "un", 3240}, // 3240 ¢/kg (−10%)
		itemSemente{p2, 1, "un", 2250}, // 450 ¢/kg
		itemSemente{p3, 1, "un", 720})  // 720 ¢/kg
	return a, b
}

func TestIndiceCestaMercados(t *testing.T) {
	ana, db := montarMercados(t)
	a, b := cestaUniforme(t, db, "2026-12-01T10:00", "2026-12-02T10:00")
	// Grupo exclusivo de A não pode entrar na comparação.
	g4 := semearGrupo(t, db, "Chocolate", 4, "kg")
	p4 := semearProduto(t, db, "Chocolate X 90g", g4, 90, "g")
	semearCompra(t, db, a, "2026-12-03T10:00", itemSemente{p4, 1, "un", 1990})

	indice, err := ana.indiceCestaDesde("2026-01-01")
	if err != nil || len(indice) != 2 {
		t.Fatalf("índice: %+v (%v)", indice, err)
	}
	// B mais barato primeiro; referência = média simples → desvio de ±5,3%
	// (0,05/0,95 = 5,263…% arredondado para 5,3).
	if indice[0].MercadoID != b || indice[1].MercadoID != a {
		t.Fatalf("ordenação errada: %+v", indice)
	}
	if math.Abs(indice[0].IndicePct-(-5.3)) > 1e-9 || math.Abs(indice[1].IndicePct-5.3) > 1e-9 {
		t.Fatalf("índices = %v / %v, esperava -5.3 / +5.3", indice[0].IndicePct, indice[1].IndicePct)
	}
	for _, im := range indice {
		if im.ItensComparados != 3 || im.AmostraBaixa || im.NumObservacoes != 3 {
			t.Fatalf("comparáveis/observações errados (exclusivo vazou?): %+v", im)
		}
	}

	// Ponderação por gasto: desvios diferentes por grupo, pesos diferentes.
	// Café: A 1000, B 900 (peso 9500); Arroz: A 500, B 500 (peso 1000).
	// B: (9500*(900-950)/950 + 0) / 10500 = -4,7619% → -4.8.
	ana2, db2 := montarMercados(t)
	a2 := semearLoja(t, db2, "A", "")
	b2 := semearLoja(t, db2, "B", "")
	gc := semearGrupo(t, db2, "Café", 4, "kg")
	ga := semearGrupo(t, db2, "Arroz", 4, "kg")
	pc := semearProduto(t, db2, "Café 1kg", gc, 1, "kg")
	pa := semearProduto(t, db2, "Arroz 1kg", ga, 1, "kg")
	semearCompra(t, db2, a2, "2026-12-01T10:00", itemSemente{pc, 5, "un", 5000}, itemSemente{pa, 1, "un", 500})
	semearCompra(t, db2, b2, "2026-12-01T10:00", itemSemente{pc, 5, "un", 4500}, itemSemente{pa, 1, "un", 500})
	indice2, err := ana2.indiceCestaDesde("2026-01-01")
	if err != nil || len(indice2) != 2 {
		t.Fatalf("índice ponderado: %+v (%v)", indice2, err)
	}
	if indice2[0].MercadoID != b2 || math.Abs(indice2[0].IndicePct-(-4.8)) > 1e-9 || math.Abs(indice2[1].IndicePct-4.8) > 1e-9 {
		t.Fatalf("ponderação errada: %+v, esperava B -4.8 / A +4.8", indice2)
	}
	if !indice2[0].AmostraBaixa || indice2[0].ItensComparados != 2 {
		t.Fatalf("amostra baixa deveria marcar 2 itens: %+v", indice2[0])
	}
}

func TestIndiceCestaIgnoraUnidadeIncompativel(t *testing.T) {
	ana, db := montarMercados(t)
	_, b := cestaUniforme(t, db, "2026-12-01T10:00", "2026-12-02T10:00")
	// SKU do mesmo grupo SEM pack_size: vendido em 'un', não pode contaminar o grupo kg.
	var grupoCafe int64
	if err := db.QueryRow("SELECT id FROM item_groups WHERE name='Café Torrado'").Scan(&grupoCafe); err != nil {
		t.Fatal(err)
	}
	semPack := semearProduto(t, db, "Café granel sem embalagem", grupoCafe, 0, "")
	semearCompra(t, db, b, "2026-12-03T10:00", itemSemente{semPack, 1, "un", 100})

	indice, err := ana.indiceCestaDesde("2026-01-01")
	if err != nil || len(indice) != 2 {
		t.Fatalf("índice: %+v (%v)", indice, err)
	}
	if indice[0].MercadoID != b || math.Abs(indice[0].IndicePct-(-5.3)) > 1e-9 {
		t.Fatalf("SKU em 'un' contaminou o índice: %+v", indice)
	}
	if indice[0].NumObservacoes != 3 {
		t.Fatalf("observações de B = %d, esperava 3 (a linha 'un' seria a 4ª se contasse)", indice[0].NumObservacoes)
	}
}

func TestIndiceCestaJanelaTempo(t *testing.T) {
	ana, db := montarMercados(t)
	_, b := cestaUniforme(t, db, "2026-12-01T10:00", "2026-12-02T10:00")
	// Compra antiga fora da janela: B 50% mais CARO invertiria o sinal se entrasse.
	var p1, p2, p3 int64
	if err := db.QueryRow("SELECT id FROM products WHERE canonical_name='Café Pilão 500g'").Scan(&p1); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT id FROM products WHERE canonical_name='Arroz T1 5kg'").Scan(&p2); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT id FROM products WHERE canonical_name='Feijão 1kg'").Scan(&p3); err != nil {
		t.Fatal(err)
	}
	semearCompra(t, db, b, "2026-06-01T10:00",
		itemSemente{p1, 2, "un", 10800}, itemSemente{p2, 1, "un", 7500}, itemSemente{p3, 1, "un", 2400})

	indice, err := ana.indiceCestaDesde("2026-09-01")
	if err != nil || len(indice) != 2 {
		t.Fatalf("índice: %+v (%v)", indice, err)
	}
	if indice[0].MercadoID != b || math.Abs(indice[0].IndicePct-(-5.3)) > 1e-9 {
		t.Fatalf("compra fora da janela entrou no índice: %+v", indice)
	}
	if indice[0].NumObservacoes != 3 {
		t.Fatalf("observações = %d, esperava 3 (só as recentes)", indice[0].NumObservacoes)
	}

	// Janela padrão (≤0 → 90 dias) com datas relativas a hoje.
	ana2, db2 := montarMercados(t)
	recente := time.Now().AddDate(0, 0, -10).Format("2006-01-02T15:04")
	antiga := time.Now().AddDate(0, 0, -200).Format("2006-01-02T15:04")
	cestaUniforme(t, db2, recente, recente)
	var q1, q2, q3 int64
	db2.QueryRow("SELECT id FROM products WHERE canonical_name='Café Pilão 500g'").Scan(&q1)
	db2.QueryRow("SELECT id FROM products WHERE canonical_name='Arroz T1 5kg'").Scan(&q2)
	db2.QueryRow("SELECT id FROM products WHERE canonical_name='Feijão 1kg'").Scan(&q3)
	var lojaB int64
	db2.QueryRow("SELECT id FROM stores WHERE name='Mercado B'").Scan(&lojaB)
	semearCompra(t, db2, lojaB, antiga,
		itemSemente{q1, 2, "un", 10800}, itemSemente{q2, 1, "un", 7500}, itemSemente{q3, 1, "un", 2400})
	indice2, err := ana2.IndiceCestaMercados(0)
	if err != nil || len(indice2) != 2 || math.Abs(indice2[0].IndicePct-(-5.3)) > 1e-9 {
		t.Fatalf("janela padrão de 90 dias não excluiu a compra antiga: %+v (%v)", indice2, err)
	}
}

func TestMelhorMercadoPorCategoria(t *testing.T) {
	ana, db := montarMercados(t)
	a := semearLoja(t, db, "Mercado A", "")
	b := semearLoja(t, db, "Mercado B", "")
	// Hortifruti (cat 1): A mais barato. Limpeza (cat 7): B mais barato.
	gBanana := semearGrupo(t, db, "Banana Prata", 1, "kg")
	gSabao := semearGrupo(t, db, "Sabão Líquido", 7, "L")
	pBanana := semearProduto(t, db, "Banana Prata (kg)", gBanana, 0, "")
	pSabao := semearProduto(t, db, "Sabão Y 1L", gSabao, 1, "L")
	semearCompra(t, db, a, "2026-12-01T10:00",
		itemSemente{pBanana, 10, "kg", 5000}, itemSemente{pSabao, 1, "un", 1000})
	semearCompra(t, db, b, "2026-12-01T10:00",
		itemSemente{pBanana, 10, "kg", 6000}, itemSemente{pSabao, 1, "un", 800})
	// Categoria sem comparação (grupo exclusivo de A) fica de fora.
	gChoc := semearGrupo(t, db, "Chocolate", 4, "kg")
	pChoc := semearProduto(t, db, "Chocolate X", gChoc, 90, "g")
	semearCompra(t, db, a, "2026-12-02T10:00", itemSemente{pChoc, 1, "un", 1990})

	ranking, err := ana.MelhorMercadoPorCategoria(90)
	if err != nil {
		t.Fatal(err)
	}
	if len(ranking) != 2 {
		t.Fatalf("categorias = %d, esperava 2 (sem comparação fica de fora): %+v", len(ranking), ranking)
	}
	// Hortifruti primeiro (gasto 11000 > 1800 da limpeza).
	if ranking[0].CategoriaNome != "Hortifruti" || ranking[1].CategoriaNome != "Limpeza" {
		t.Fatalf("ordem por gasto errada: %+v", ranking)
	}
	if ranking[0].Mercados[0].MercadoID != a || ranking[0].Mercados[0].IndicePct >= 0 {
		t.Fatalf("A deveria ganhar em Hortifruti: %+v", ranking[0].Mercados)
	}
	if ranking[1].Mercados[0].MercadoID != b || ranking[1].Mercados[0].IndicePct >= 0 {
		t.Fatalf("B deveria ganhar em Limpeza: %+v", ranking[1].Mercados)
	}
	for _, cat := range ranking {
		if len(cat.Mercados) != 2 || cat.Mercados[0].ItensComparados != 1 || cat.Cor == "" {
			t.Fatalf("categoria mal montada: %+v", cat)
		}
	}
}

func TestRankingMercadosDescontoEApelido(t *testing.T) {
	ana, db := montarMercados(t)
	bh := semearLoja(t, db, "SUPERMERCADOS BH COM. DE ALIMENTOS S.A", "BH")
	semNome := semearLoja(t, db, "Mercado da Esquina", "")
	if _, err := db.Exec(`INSERT INTO purchases (store_id, purchased_at, total_cents, discount_cents, source, status) VALUES
		(?, '2026-12-01T10:00', 9000, 1000, 'qrcode', 'confirmed'),
		(?, '2026-12-05T10:00', 4500, 500, 'qrcode', 'confirmed'),
		(?, '2026-12-06T10:00', 2000, 0, 'manual', 'confirmed')`, bh, bh, semNome); err != nil {
		t.Fatal(err)
	}
	ranking, err := ana.RankingMercados(0)
	if err != nil || len(ranking) != 2 {
		t.Fatalf("ranking: %+v (%v)", ranking, err)
	}
	if ranking[0].MercadoID != bh || ranking[0].MercadoNome != "BH" {
		t.Fatalf("apelido não venceu o nome: %+v", ranking[0])
	}
	if ranking[0].NumCompras != 2 || ranking[0].TotalCentavos != 13500 || ranking[0].DescontoTotalCentavos != 1500 {
		t.Fatalf("totais errados: %+v", ranking[0])
	}
	// bruto = 13500 + 1500 = 15000 → 1500/15000 = 10,0%.
	if math.Abs(ranking[0].DescontoMedioPct-10.0) > 1e-9 || ranking[0].TicketMedio != 6750 {
		t.Fatalf("desconto médio/ticket errados: %+v", ranking[0])
	}
	if ranking[1].MercadoNome != "Mercado da Esquina" || ranking[1].DescontoMedioPct != 0 {
		t.Fatalf("sem apelido/desconto: %+v", ranking[1])
	}
	// Janela: compra antiga fora dos 30 dias não conta.
	antiga := time.Now().AddDate(0, 0, -200).Format("2006-01-02T15:04")
	if _, err := db.Exec(`INSERT INTO purchases (store_id, purchased_at, total_cents, discount_cents, source, status)
		VALUES (?, ?, 99999, 0, 'manual', 'confirmed')`, bh, antiga); err != nil {
		t.Fatal(err)
	}
	r30, err := ana.RankingMercados(30)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range r30 {
		if e.MercadoID == bh && e.TotalCentavos != 13500 {
			t.Fatalf("janela de 30 dias incluiu compra antiga: %+v", e)
		}
	}
}

func TestComparativoPorGrupo(t *testing.T) {
	ana, db := montarMercados(t)
	a := semearLoja(t, db, "Mercado A", "A")
	b := semearLoja(t, db, "Mercado B", "")
	g := semearGrupo(t, db, "Café Torrado", 4, "kg")
	p1 := semearProduto(t, db, "Café Pilão 500g", g, 500, "g")
	p2 := semearProduto(t, db, "Café Melitta 250g", g, 250, "g")
	semearCompra(t, db, a, "2026-12-01T10:00", itemSemente{p1, 2, "un", 3600}) // 3600 ¢/kg
	semearCompra(t, db, b, "2026-12-05T10:00", itemSemente{p2, 1, "un", 1990}) // 7960 ¢/kg
	semearCompra(t, db, b, "2026-12-10T10:00", itemSemente{p1, 1, "un", 1700}) // 3400 ¢/kg

	comp, err := ana.ComparativoPorGrupo(g, 0)
	if err != nil {
		t.Fatal(err)
	}
	if comp.GrupoNome != "Café Torrado" || comp.UnidadeBase != "kg" {
		t.Fatalf("cabeçalho: %+v", comp)
	}
	if len(comp.PorMercado) != 2 || comp.PorMercado[0].MercadoID != a {
		t.Fatalf("PorMercado deveria ordenar por média ASC (A primeiro): %+v", comp.PorMercado)
	}
	pa := comp.PorMercado[0]
	if pa.MenorBaseCentavos != 3600 || pa.MediaBaseCentavos != 3600 || pa.NumCompras != 1 ||
		pa.UltimoBaseCentavos != 3600 || pa.UltimaData != "2026-12-01T10:00" || pa.MercadoNome != "A" {
		t.Fatalf("resumo de A errado: %+v", pa)
	}
	pb := comp.PorMercado[1]
	if pb.MenorBaseCentavos != 3400 || pb.NumCompras != 2 || pb.UltimoBaseCentavos != 3400 || pb.UltimaData != "2026-12-10T10:00" {
		t.Fatalf("resumo de B errado (último = mais recente): %+v", pb)
	}
	if math.Abs(pb.MediaBaseCentavos-(7960+3400)/2) > 1e-6 {
		t.Fatalf("média de B errada: %v", pb.MediaBaseCentavos)
	}
	if len(comp.Historico) != 3 || comp.Historico[0].Data != "2026-12-10T10:00" || comp.Historico[0].ProdutoNome != "Café Pilão 500g" {
		t.Fatalf("histórico deveria vir DESC com marca/SKU: %+v", comp.Historico)
	}
	// Grupo inexistente dá erro claro.
	if _, err := ana.ComparativoPorGrupo(99999, 0); err == nil {
		t.Fatal("grupo inexistente deveria dar erro")
	}
}
