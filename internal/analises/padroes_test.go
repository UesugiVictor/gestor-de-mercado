package analises

import (
	"math"
	"testing"
	"time"
)

func TestMetasSalvarECarregar(t *testing.T) {
	s, _ := montarMercados(t)
	if err := s.SalvarMetas(Metas{MensalCentavos: 50000, PorCategoria: map[int64]int64{1: 10000, 4: 20000}}); err != nil {
		t.Fatal(err)
	}
	m, err := s.ObterMetas()
	if err != nil {
		t.Fatal(err)
	}
	if m.MensalCentavos != 50000 || m.PorCategoria[1] != 10000 || m.PorCategoria[4] != 20000 || len(m.PorCategoria) != 2 {
		t.Fatalf("metas não persistiram: %+v", m)
	}
	// Categoria zerada sai; meta mensal 0 = sem meta.
	if err := s.SalvarMetas(Metas{MensalCentavos: 0, PorCategoria: map[int64]int64{1: 15000, 4: 0}}); err != nil {
		t.Fatal(err)
	}
	m, err = s.ObterMetas()
	if err != nil {
		t.Fatal(err)
	}
	if m.MensalCentavos != 0 || len(m.PorCategoria) != 1 || m.PorCategoria[1] != 15000 {
		t.Fatalf("limpeza de metas falhou: %+v", m)
	}
	if m.PorCategoria == nil {
		t.Fatal("PorCategoria nunca pode ser nil (serializa null no JS)")
	}
	// Negativos são rejeitados e nada muda.
	if err := s.SalvarMetas(Metas{MensalCentavos: -1}); err == nil {
		t.Fatal("meta mensal negativa deveria falhar")
	}
	if err := s.SalvarMetas(Metas{PorCategoria: map[int64]int64{1: -5}}); err == nil {
		t.Fatal("meta de categoria negativa deveria falhar")
	}
	m, _ = s.ObterMetas()
	if m.PorCategoria[1] != 15000 {
		t.Fatalf("metas alteradas por salvamento inválido: %+v", m)
	}
}

func TestEvolucaoEMediasMoveis(t *testing.T) {
	s, db := montarMercados(t)
	// 5 meses confirmados: ago 100, set 200, out 300, nov 400, dez 500 (centavos ×100).
	for _, par := range []struct {
		mes   string
		total int64
	}{{"2026-08", 10000}, {"2026-09", 20000}, {"2026-10", 30000}, {"2026-11", 40000}, {"2026-12", 50000}} {
		if _, err := db.Exec(`INSERT INTO purchases (purchased_at, total_cents, source, status) VALUES (?, ?, 'manual', 'confirmed')`,
			par.mes+"-15T10:00", par.total); err != nil {
			t.Fatal(err)
		}
	}
	// Rascunhos não entram nem na série nem nas médias.
	if _, err := db.Exec(`INSERT INTO purchases (purchased_at, total_cents, source, status) VALUES
		('2026-12-20T10:00', 99999, 'qrcode', 'review'), ('2026-11-20T10:00', 99999, 'qrcode', 'review')`); err != nil {
		t.Fatal(err)
	}
	if err := s.SalvarMetas(Metas{MensalCentavos: 60000}); err != nil {
		t.Fatal(err)
	}
	ev, err := s.EvolucaoMensal("2026-12", 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.Meses) != 5 || ev.Meses[0].Mes != "2026-08" || ev.Meses[4].Mes != "2026-12" {
		t.Fatalf("série deveria ser ASC com os 5 meses: %+v", ev.Meses)
	}
	if ev.Meses[4].TotalCentavos != 50000 || ev.Meses[4].NumCompras != 1 {
		t.Fatalf("dezembro contaminado por rascunho: %+v", ev.Meses[4])
	}
	// Média 3m: exatamente set/out/nov (exclui o mês de referência).
	if ev.Media3MCentavos != 30000 {
		t.Fatalf("média 3m = %d, esperava 30000 ((20000+30000+40000)/3)", ev.Media3MCentavos)
	}
	// Média 6m: só existem 4 anteriores → média dos 4.
	if ev.Media6MCentavos != 25000 {
		t.Fatalf("média 6m = %d, esperava 25000 ((10000+20000+30000+40000)/4)", ev.Media6MCentavos)
	}
	if ev.MetaMensal != 60000 {
		t.Fatalf("meta mensal não veio: %+v", ev)
	}
	// numMeses limita a série (últimos 2 meses).
	ev2, err := s.EvolucaoMensal("2026-12", 2)
	if err != nil || len(ev2.Meses) != 2 || ev2.Meses[0].Mes != "2026-11" {
		t.Fatalf("limite de meses: %+v (%v)", ev2.Meses, err)
	}
}

func TestDetalheCategoriaNoMes(t *testing.T) {
	s, db := montarMercados(t)
	loja := semearLoja(t, db, "Mercado", "")
	g := semearGrupo(t, db, "Café Torrado", 4, "kg")
	p1 := semearProduto(t, db, "Café A 500g", g, 500, "g")
	p2 := semearProduto(t, db, "Café B 250g", g, 250, "g")
	// Produto sem grupo, categoria própria 4; e item sem produto (categoria na linha).
	var p3 int64
	r, err := db.Exec("INSERT INTO products (canonical_name, category_id) VALUES ('Açúcar 1kg', 4)")
	if err != nil {
		t.Fatal(err)
	}
	p3, _ = r.LastInsertId()
	semearCompra(t, db, loja, "2026-12-01T10:00",
		itemSemente{p1, 1, "un", 3000}, itemSemente{p2, 1, "un", 2000}, itemSemente{p3, 1, "un", 3000})
	// Segunda compra só com o item sem produto: categoria vem de i.category_id.
	r2, err := db.Exec(`INSERT INTO purchases (store_id, purchased_at, total_cents, source, status)
		VALUES (?, '2026-12-10T10:00', 1000, 'manual', 'confirmed')`, loja)
	if err != nil {
		t.Fatal(err)
	}
	compraID, _ := r2.LastInsertId()
	if _, err := db.Exec(`INSERT INTO items (purchase_id, raw_name, quantity, unit, unit_price_cents, total_cents, category_id)
		VALUES (?, 'SACOLA RETORNAVEL', 1, 'un', 1000, 1000, 4)`, compraID); err != nil {
		t.Fatal(err)
	}
	d, err := s.DetalheCategoriaNoMes("2026-12", 4)
	if err != nil {
		t.Fatal(err)
	}
	if d.CategoriaNome != "Mercearia e Grãos" || d.TotalCentavos != 9000 {
		t.Fatalf("cabeçalho/total: %+v", d)
	}
	if len(d.PorItem) != 3 {
		t.Fatalf("agrupamento: %+v", d.PorItem)
	}
	// Grupo agrega as duas marcas (5000); fallback por nome (3000) e raw_name (1000).
	if d.PorItem[0].Nome != "Café Torrado" || d.PorItem[0].GrupoID != g || d.PorItem[0].TotalCentavos != 5000 || d.PorItem[0].NumOcorrencias != 2 {
		t.Fatalf("agregação por grupo falhou: %+v", d.PorItem[0])
	}
	if d.PorItem[0].Essencial == nil || !*d.PorItem[0].Essencial {
		t.Fatalf("essencial do grupo deveria vir preenchido: %+v", d.PorItem[0])
	}
	if d.PorItem[1].Nome != "Açúcar 1kg" || d.PorItem[1].Essencial != nil || d.PorItem[2].Nome != "SACOLA RETORNAVEL" {
		t.Fatalf("fallback sem grupo falhou: %+v", d.PorItem)
	}
	somaPct := d.PorItem[0].PctCategoria + d.PorItem[1].PctCategoria + d.PorItem[2].PctCategoria
	if math.Abs(somaPct-100.0) > 0.15 {
		t.Fatalf("percentuais somam %v, esperava ~100", somaPct)
	}
	if len(d.Lancamentos) != 4 || d.Lancamentos[0].Data < d.Lancamentos[len(d.Lancamentos)-1].Data {
		t.Fatalf("lançamentos deveriam vir DESC e completos: %+v", d.Lancamentos)
	}
	if d.Lancamentos[0].CompraID == 0 || d.Lancamentos[0].MercadoNome != "Mercado" {
		t.Fatalf("lançamento sem compra/mercado: %+v", d.Lancamentos[0])
	}
}

func TestParetoItens(t *testing.T) {
	s, db := montarMercados(t)
	loja := semearLoja(t, db, "Mercado", "")
	g1 := semearGrupo(t, db, "Café", 4, "kg")
	g2 := semearGrupo(t, db, "Arroz", 4, "kg")
	g3 := semearGrupo(t, db, "Feijão", 4, "kg")
	p1 := semearProduto(t, db, "Café A", g1, 1, "kg")
	p2 := semearProduto(t, db, "Arroz A", g2, 1, "kg")
	p3 := semearProduto(t, db, "Feijão A", g3, 1, "kg")
	semearCompra(t, db, loja, "2026-12-01T10:00", itemSemente{p1, 1, "un", 3000}, itemSemente{p2, 1, "un", 3000})
	semearCompra(t, db, loja, "2026-12-10T10:00", itemSemente{p1, 1, "un", 2000}, itemSemente{p3, 1, "un", 2000})
	// Universo = 10000; Top 2 = Café 5000 (50%) e Arroz 3000 (30%).
	lista, err := s.ParetoItens(0, 2)
	if err != nil || len(lista) != 2 {
		t.Fatalf("pareto: %+v (%v)", lista, err)
	}
	if lista[0].Nome != "Café" || lista[0].TotalCentavos != 5000 || lista[0].NumCompras != 2 {
		t.Fatalf("top item: %+v", lista[0])
	}
	if math.Abs(lista[0].PctTotal-50.0) > 1e-9 || math.Abs(lista[1].PctTotal-30.0) > 1e-9 {
		t.Fatalf("PctTotal deveria ser sobre o universo inteiro (10000), não o Top 2: %+v", lista)
	}
	if math.Abs(lista[0].PctAcumulado-50.0) > 1e-9 || math.Abs(lista[1].PctAcumulado-80.0) > 1e-9 {
		t.Fatalf("acumulado errado: %+v", lista)
	}
	if lista[0].GrupoID != g1 || lista[0].Essencial == nil {
		t.Fatalf("grupo/essencial não vieram: %+v", lista[0])
	}
	// Limite ≤0 usa 20; janela sem compras devolve slice vazio não-nulo.
	vazio, err := s.ParetoItens(1, 0)
	if err != nil || vazio == nil || len(vazio) != 0 {
		t.Fatalf("pareto vazio: %v (%v)", vazio, err)
	}
}

func TestEssencialVsExtra(t *testing.T) {
	s, db := montarMercados(t)
	loja := semearLoja(t, db, "Mercado", "")
	gEss := semearGrupo(t, db, "Arroz Branco", 4, "kg")
	gExtra := semearGrupo(t, db, "Chocolate", 4, "kg")
	if _, err := db.Exec("UPDATE item_groups SET essential=0 WHERE id=?", gExtra); err != nil {
		t.Fatal(err)
	}
	pEss := semearProduto(t, db, "Arroz A", gEss, 1, "kg")
	pExtra := semearProduto(t, db, "Chocolate A", gExtra, 90, "g")
	semearCompra(t, db, loja, "2026-12-01T10:00",
		itemSemente{pEss, 1, "un", 3000}, itemSemente{pExtra, 1, "un", 1000})
	// Item sem produto (logo sem grupo): bucket sem_grupo.
	var compraID int64
	if err := db.QueryRow("SELECT id FROM purchases ORDER BY id DESC LIMIT 1").Scan(&compraID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO items (purchase_id, raw_name, quantity, unit, unit_price_cents, total_cents)
		VALUES (?, 'SACOLA', 1, 'un', 600, 600)`, compraID); err != nil {
		t.Fatal(err)
	}
	if err := s.SalvarMetas(Metas{MensalCentavos: 10000, PorCategoria: map[int64]int64{4: 8000}}); err != nil {
		t.Fatal(err)
	}
	r, err := s.ResumoDoMes("2026-12")
	if err != nil {
		t.Fatal(err)
	}
	q := r.Essencial
	if q.EssencialCentavos != 3000 || q.ExtraCentavos != 1000 || q.SemGrupoCentavos != 600 {
		t.Fatalf("buckets errados: %+v", q)
	}
	if math.Abs(q.PctEssencial-75.0) > 1e-9 || math.Abs(q.PctExtra-25.0) > 1e-9 {
		t.Fatalf("percentuais (sobre essencial+extra): %+v", q)
	}
	if r.MetaMensalCentavos != 10000 {
		t.Fatalf("meta mensal não veio no resumo: %+v", r)
	}
	var achou bool
	for _, c := range r.PorCategoria {
		if c.CategoriaID == 4 {
			achou = true
			if c.MetaCentavos != 8000 {
				t.Fatalf("meta da categoria não veio: %+v", c)
			}
		}
	}
	if !achou {
		t.Fatalf("categoria 4 sumiu das barras: %+v", r.PorCategoria)
	}
}

func TestInflacaoPessoal(t *testing.T) {
	s, db := montarMercados(t)
	loja := semearLoja(t, db, "Mercado", "")
	g1 := semearGrupo(t, db, "Café", 4, "kg")
	g2 := semearGrupo(t, db, "Arroz", 4, "kg")
	g3 := semearGrupo(t, db, "Feijão", 4, "kg")
	p1 := semearProduto(t, db, "Café A", g1, 1, "kg")
	p2 := semearProduto(t, db, "Arroz A", g2, 1, "kg")
	p3 := semearProduto(t, db, "Feijão A", g3, 1, "kg")
	dia := func(n int) string { return time.Now().AddDate(0, 0, -n).Format("2006-01-02T15:04") }
	// Café: 1000 → 1200 em 30 dias (+20%, gasto 2200).
	semearCompra(t, db, loja, dia(40), itemSemente{p1, 1, "un", 1000})
	semearCompra(t, db, loja, dia(10), itemSemente{p1, 1, "un", 1200})
	// Arroz: 500 → 400 em 25 dias (−20%, gasto 900).
	semearCompra(t, db, loja, dia(30), itemSemente{p2, 1, "un", 500})
	semearCompra(t, db, loja, dia(5), itemSemente{p2, 1, "un", 400})
	// Feijão: 2 compras com 3 dias de intervalo → ruído, ignorado.
	semearCompra(t, db, loja, dia(8), itemSemente{p3, 1, "un", 800})
	semearCompra(t, db, loja, dia(5), itemSemente{p3, 1, "un", 900})

	res, err := s.InflacaoPessoal(180)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Itens) != 2 {
		t.Fatalf("grupos com <14 dias deveriam ficar de fora: %+v", res.Itens)
	}
	if res.Itens[0].GrupoID != g1 || math.Abs(res.Itens[0].VariacaoPct-20.0) > 1e-9 ||
		res.Itens[0].PrimeiroPrecoBase != 1000 || res.Itens[0].UltimoPrecoBase != 1200 || res.Itens[0].NumCompras != 2 {
		t.Fatalf("maior alta primeiro: %+v", res.Itens[0])
	}
	if res.Itens[1].GrupoID != g2 || math.Abs(res.Itens[1].VariacaoPct-(-20.0)) > 1e-9 {
		t.Fatalf("queda depois: %+v", res.Itens[1])
	}
	// Índice ponderado pelo gasto: (20×2200 + (−20)×900) / 3100 = 8,387… → 8.4.
	if math.Abs(res.IndicePessoalPct-8.4) > 1e-9 {
		t.Fatalf("índice pessoal = %v, esperava 8.4", res.IndicePessoalPct)
	}
	if res.Itens[0].GastoJanelaCentavos != 2200 {
		t.Fatalf("gasto da janela: %+v", res.Itens[0])
	}
}

func TestPadraoFrequencia(t *testing.T) {
	s, db := montarMercados(t)
	// Fronteiras exatas: 9999 Pequena, 10000 e 29999 Média, 30000 Grande.
	for _, par := range []struct {
		data  string
		total int64
	}{{"2026-12-01T10:00", 9999}, {"2026-12-05T10:00", 10000}, {"2026-12-10T10:00", 29999}, {"2026-12-20T10:00", 30000}} {
		if _, err := db.Exec(`INSERT INTO purchases (purchased_at, total_cents, source, status) VALUES (?, ?, 'manual', 'confirmed')`,
			par.data, par.total); err != nil {
			t.Fatal(err)
		}
	}
	p, err := s.PadraoFrequencia("2026-12", 0)
	if err != nil {
		t.Fatal(err)
	}
	if p.TotalCompras != 4 || p.TotalCentavos != 79998 {
		t.Fatalf("totais: %+v", p)
	}
	if p.Faixas[0].NumCompras != 1 || p.Faixas[1].NumCompras != 2 || p.Faixas[2].NumCompras != 1 {
		t.Fatalf("fronteiras das faixas: %+v", p.Faixas)
	}
	if p.Faixas[0].TotalCentavos != 9999 || p.Faixas[1].TotalCentavos != 39999 || p.Faixas[2].TotalCentavos != 30000 {
		t.Fatalf("totais por faixa: %+v", p.Faixas)
	}
	if p.Faixas[1].TicketMedio != 20000 || p.Faixas[2].TicketMedio != 30000 {
		t.Fatalf("tickets: %+v", p.Faixas)
	}
	if math.Abs(p.Faixas[0].PctTotal-12.5) > 1e-9 || math.Abs(p.Faixas[1].PctTotal-50.0) > 1e-9 || math.Abs(p.Faixas[2].PctTotal-37.5) > 1e-9 {
		t.Fatalf("percentuais: %+v", p.Faixas)
	}
	// Intervalos: 1→5 (4d), 5→10 (5d), 10→20 (10d) → 19/3 = 6,333 → 6.3.
	if math.Abs(p.IntervaloMedioDias-6.3) > 1e-9 {
		t.Fatalf("intervalo médio = %v, esperava 6.3", p.IntervaloMedioDias)
	}
	// Ida extra no MESMO dia não muda o intervalo (datas distintas).
	if _, err := db.Exec(`INSERT INTO purchases (purchased_at, total_cents, source, status) VALUES ('2026-12-20T18:00', 5000, 'manual', 'confirmed')`); err != nil {
		t.Fatal(err)
	}
	p2, err := s.PadraoFrequencia("2026-12", 0)
	if err != nil || p2.TotalCompras != 5 || math.Abs(p2.IntervaloMedioDias-6.3) > 1e-9 {
		t.Fatalf("mesma data deveria contar uma vez: %+v (%v)", p2, err)
	}
	// Uma compra só: intervalo 0.
	p3, err := s.PadraoFrequencia("2026-11", 0)
	if err != nil || p3.IntervaloMedioDias != 0 || p3.TotalCompras != 0 {
		t.Fatalf("mês vazio: %+v (%v)", p3, err)
	}
}
