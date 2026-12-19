package analises

import (
	"database/sql"
	"fmt"
	"math"
	"sort"
	"time"
)

// Comparador real de mercados (Fase 3): índice de cesta equivalente, melhor mercado por
// categoria, comparativo por item genérico e volume/descontos. Tudo se apoia na
// v_price_history (preço já normalizado para a unidade-base) e nos item_groups.

type EstatMercado struct {
	MercadoID             int64   `json:"mercado_id"`
	MercadoNome           string  `json:"mercado_nome"`
	NumCompras            int     `json:"num_compras"`
	TotalCentavos         int64   `json:"total_centavos"`
	DescontoTotalCentavos int64   `json:"desconto_total_centavos"`
	DescontoMedioPct      float64 `json:"desconto_medio_pct"` // SUM(discount) / SUM(total + discount) * 100
	TicketMedio           int64   `json:"ticket_medio"`
}

type IndiceMercado struct {
	MercadoID       int64   `json:"mercado_id"`
	MercadoNome     string  `json:"mercado_nome"`
	IndicePct       float64 `json:"indice_pct"`       // ex.: -8.4 (8,4% abaixo da média) ou +5.2 (5,2% acima)
	ItensComparados int     `json:"itens_comparados"` // nº de item_groups em comum (≥2 mercados)
	NumObservacoes  int     `json:"num_observacoes"`  // total de linhas usadas no cálculo
	AmostraBaixa    bool    `json:"amostra_baixa"`    // true quando ItensComparados < 3
}

type MercadoNaCategoria struct {
	MercadoID       int64   `json:"mercado_id"`
	MercadoNome     string  `json:"mercado_nome"`
	IndicePct       float64 `json:"indice_pct"`
	ItensComparados int     `json:"itens_comparados"`
}

type RankingCategoriaMercados struct {
	CategoriaID   int64                `json:"categoria_id"`
	CategoriaNome string               `json:"categoria_nome"`
	Cor           string               `json:"cor"`
	Mercados      []MercadoNaCategoria `json:"mercados"` // ordenados por IndicePct ASC
}

type PrecoMercadoGrupo struct {
	MercadoID          int64   `json:"mercado_id"`
	MercadoNome        string  `json:"mercado_nome"`
	MenorBaseCentavos  float64 `json:"menor_base_centavos"`
	MediaBaseCentavos  float64 `json:"media_base_centavos"`
	UltimoBaseCentavos float64 `json:"ultimo_base_centavos"`
	UltimaData         string  `json:"ultima_data"`
	NumCompras         int     `json:"num_compras"`
}

// PontoPrecoGrupo é uma observação de preço de qualquer marca/SKU do item genérico,
// já normalizada para a unidade-base do grupo.
type PontoPrecoGrupo struct {
	Data              string  `json:"data"`
	MercadoNome       string  `json:"mercado_nome"`
	ProdutoNome       string  `json:"produto_nome"` // marca/SKU específico
	PrecoBaseCentavos float64 `json:"preco_base_centavos"`
	UnidadeBase       string  `json:"unidade_base"`
	TotalCentavos     int64   `json:"total_centavos"`
}

type ComparativoGrupo struct {
	GrupoID     int64               `json:"grupo_id"`
	GrupoNome   string              `json:"grupo_nome"`
	UnidadeBase string              `json:"unidade_base"`
	PorMercado  []PrecoMercadoGrupo `json:"por_mercado"` // ordenado por MediaBaseCentavos ASC
	Historico   []PontoPrecoGrupo   `json:"historico"`   // ordenado por Data DESC
}

// linhaCesta é uma célula (item genérico × mercado) da janela: preço médio na unidade-
// base do grupo, nº de observações e gasto total (o peso do item na cesta).
type linhaCesta struct {
	grupoID     int64
	mercadoID   int64
	mercadoNome string
	categoriaID int64 // 0 = sem categoria
	mediaPreco  float64
	numObs      int
	somaTotal   int64
}

// linhasCesta busca as células comparáveis: só itens cujo base_unit bate com a unidade-
// base do grupo (um SKU ainda sem pack_size em 'un' não contamina um grupo em 'kg').
func (s *Servico) linhasCesta(corteISO string) ([]linhaCesta, error) {
	rows, err := s.C.Query(`SELECT v.group_id, v.store_id, v.store_name, COALESCE(g.category_id,0),
		AVG(v.base_unit_price_cents), COUNT(*), COALESCE(SUM(v.total_cents),0)
		FROM v_price_history v
		JOIN item_groups g ON g.id = v.group_id
		WHERE v.group_id IS NOT NULL
		  AND v.store_id IS NOT NULL
		  AND v.purchased_at >= ?
		  AND v.base_unit = g.base_unit
		GROUP BY v.group_id, v.store_id`, corteISO)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []linhaCesta{}
	for rows.Next() {
		var l linhaCesta
		if err := rows.Scan(&l.grupoID, &l.mercadoID, &l.mercadoNome, &l.categoriaID,
			&l.mediaPreco, &l.numObs, &l.somaTotal); err != nil {
			return nil, err
		}
		lista = append(lista, l)
	}
	return lista, rows.Err()
}

// calcularIndice aplica a fórmula da cesta equivalente sobre um conjunto de células
// (a cesta inteira ou uma categoria): só grupos presentes em ≥2 mercados entram; a
// referência de cada grupo é a média simples dos preços médios dos mercados (todos
// pesam igual); o desvio de cada mercado é ponderado pelo gasto no grupo.
func calcularIndice(linhas []linhaCesta) []IndiceMercado {
	porGrupo := map[int64][]linhaCesta{}
	for _, l := range linhas {
		porGrupo[l.grupoID] = append(porGrupo[l.grupoID], l)
	}
	precoRef := map[int64]float64{}
	peso := map[int64]float64{}
	for g, ls := range porGrupo {
		// As linhas já vêm agrupadas por mercado: 2 linhas = 2 mercados distintos.
		if len(ls) < 2 {
			continue
		}
		soma := 0.0
		var gasto int64
		for _, l := range ls {
			soma += l.mediaPreco
			gasto += l.somaTotal
		}
		ref := soma / float64(len(ls))
		if ref <= 0 {
			continue // sem preço de referência não há desvio relativo possível
		}
		precoRef[g] = ref
		p := float64(gasto)
		if p == 0 {
			p = 1
		}
		peso[g] = p
	}
	type acumulo struct {
		nome                     string
		somaPonderada, somaPesos float64
		itens, obs               int
	}
	porMercado := map[int64]*acumulo{}
	for g, ls := range porGrupo {
		ref, ok := precoRef[g]
		if !ok {
			continue
		}
		for _, l := range ls {
			a := porMercado[l.mercadoID]
			if a == nil {
				a = &acumulo{nome: l.mercadoNome}
				porMercado[l.mercadoID] = a
			}
			a.somaPonderada += peso[g] * (l.mediaPreco - ref) / ref
			a.somaPesos += peso[g]
			a.itens++
			a.obs += l.numObs
		}
	}
	lista := []IndiceMercado{}
	for id, a := range porMercado {
		if a.somaPesos == 0 {
			continue
		}
		lista = append(lista, IndiceMercado{
			MercadoID:       id,
			MercadoNome:     a.nome,
			IndicePct:       math.Round((a.somaPonderada/a.somaPesos)*1000) / 10,
			ItensComparados: a.itens,
			NumObservacoes:  a.obs,
			AmostraBaixa:    a.itens < 3,
		})
	}
	// Amostra confiável primeiro; dentro de cada bloco, mais barato primeiro.
	sort.Slice(lista, func(i, j int) bool {
		if lista[i].AmostraBaixa != lista[j].AmostraBaixa {
			return !lista[i].AmostraBaixa
		}
		if lista[i].IndicePct != lista[j].IndicePct {
			return lista[i].IndicePct < lista[j].IndicePct
		}
		return lista[i].MercadoNome < lista[j].MercadoNome
	})
	return lista
}

// IndiceCestaMercados responde "onde a minha cesta sai mais barato" na janela dada
// (≤0 = 90 dias). O corte é calculado em Go; indiceCestaDesde existe para testes
// determinísticos com data fixa.
func (s *Servico) IndiceCestaMercados(diasJanela int) ([]IndiceMercado, error) {
	if diasJanela <= 0 {
		diasJanela = 90
	}
	corte := time.Now().AddDate(0, 0, -diasJanela).Format("2006-01-02")
	return s.indiceCestaDesde(corte)
}

func (s *Servico) indiceCestaDesde(corteISO string) ([]IndiceMercado, error) {
	linhas, err := s.linhasCesta(corteISO)
	if err != nil {
		return nil, err
	}
	return calcularIndice(linhas), nil
}

// MelhorMercadoPorCategoria particiona a mesma lógica da cesta por categoria do item
// genérico; categorias sem nenhum grupo comparável (≥2 mercados) ficam de fora.
// Categorias ordenadas pelo gasto na janela DESC; mercados por IndicePct ASC.
func (s *Servico) MelhorMercadoPorCategoria(diasJanela int) ([]RankingCategoriaMercados, error) {
	if diasJanela <= 0 {
		diasJanela = 90
	}
	corte := time.Now().AddDate(0, 0, -diasJanela).Format("2006-01-02")
	linhas, err := s.linhasCesta(corte)
	if err != nil {
		return nil, err
	}
	porCategoria := map[int64][]linhaCesta{}
	for _, l := range linhas {
		if l.categoriaID > 0 {
			porCategoria[l.categoriaID] = append(porCategoria[l.categoriaID], l)
		}
	}
	nomes := map[int64]struct{ nome, cor string }{}
	rows, err := s.C.Query("SELECT id, name, color FROM categories")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var nome, cor string
		if err := rows.Scan(&id, &nome, &cor); err != nil {
			rows.Close()
			return nil, err
		}
		nomes[id] = struct{ nome, cor string }{nome, cor}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	lista := []RankingCategoriaMercados{}
	gasto := map[int64]int64{}
	for cat, ls := range porCategoria {
		indice := calcularIndice(ls)
		if len(indice) == 0 {
			continue
		}
		contagem := map[int64]int{}
		for _, l := range ls {
			contagem[l.grupoID]++
		}
		var total int64
		for _, l := range ls {
			if contagem[l.grupoID] >= 2 {
				total += l.somaTotal
			}
		}
		mercados := []MercadoNaCategoria{}
		for _, im := range indice {
			mercados = append(mercados, MercadoNaCategoria{
				MercadoID: im.MercadoID, MercadoNome: im.MercadoNome,
				IndicePct: im.IndicePct, ItensComparados: im.ItensComparados,
			})
		}
		sort.Slice(mercados, func(i, j int) bool {
			if mercados[i].IndicePct != mercados[j].IndicePct {
				return mercados[i].IndicePct < mercados[j].IndicePct
			}
			return mercados[i].MercadoNome < mercados[j].MercadoNome
		})
		c := nomes[cat]
		lista = append(lista, RankingCategoriaMercados{
			CategoriaID: cat, CategoriaNome: c.nome, Cor: c.cor, Mercados: mercados,
		})
		gasto[cat] = total
	}
	sort.Slice(lista, func(i, j int) bool {
		return gasto[lista[i].CategoriaID] > gasto[lista[j].CategoriaID]
	})
	return lista, nil
}

// ComparativoPorGrupo compara as marcas do item genérico entre mercados (Menor/Médio/
// Último por mercado, só observações na unidade-base do grupo) + o histórico completo.
// diasJanela > 0 limita o PorMercado à janela; o histórico lista todas as observações.
func (s *Servico) ComparativoPorGrupo(grupoID int64, diasJanela int) (ComparativoGrupo, error) {
	comp := ComparativoGrupo{GrupoID: grupoID, PorMercado: []PrecoMercadoGrupo{}, Historico: []PontoPrecoGrupo{}}
	err := s.C.QueryRow("SELECT name, base_unit FROM item_groups WHERE id=?", grupoID).
		Scan(&comp.GrupoNome, &comp.UnidadeBase)
	if err == sql.ErrNoRows {
		return comp, fmt.Errorf("item genérico não existe")
	}
	if err != nil {
		return comp, err
	}
	filtro := "group_id=? AND base_unit=?"
	args := []any{grupoID, comp.UnidadeBase}
	if diasJanela > 0 {
		filtro += " AND purchased_at >= ?"
		args = append(args, time.Now().AddDate(0, 0, -diasJanela).Format("2006-01-02"))
	}
	rows, err := s.C.Query(`SELECT COALESCE(store_id,0), COALESCE(store_name,'(sem mercado)'),
		MIN(base_unit_price_cents), AVG(base_unit_price_cents), COUNT(*)
		FROM v_price_history WHERE `+filtro+` GROUP BY store_id`, args...)
	if err != nil {
		return comp, err
	}
	for rows.Next() {
		var p PrecoMercadoGrupo
		if err := rows.Scan(&p.MercadoID, &p.MercadoNome, &p.MenorBaseCentavos, &p.MediaBaseCentavos, &p.NumCompras); err != nil {
			rows.Close()
			return comp, err
		}
		comp.PorMercado = append(comp.PorMercado, p)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return comp, err
	}
	rows.Close() // conexão única: fecha antes das consultas por mercado
	for i := range comp.PorMercado {
		argsUlt := append(append([]any{}, args...), comp.PorMercado[i].MercadoID)
		err := s.C.QueryRow(`SELECT base_unit_price_cents, purchased_at FROM v_price_history
			WHERE `+filtro+` AND COALESCE(store_id,0)=?
			ORDER BY purchased_at DESC, purchase_id DESC LIMIT 1`, argsUlt...).
			Scan(&comp.PorMercado[i].UltimoBaseCentavos, &comp.PorMercado[i].UltimaData)
		if err != nil {
			return comp, err
		}
	}
	sort.Slice(comp.PorMercado, func(i, j int) bool {
		return comp.PorMercado[i].MediaBaseCentavos < comp.PorMercado[j].MediaBaseCentavos
	})
	rows, err = s.C.Query(`SELECT purchased_at, COALESCE(store_name,''), canonical_name,
		base_unit_price_cents, base_unit, total_cents
		FROM v_price_history WHERE group_id=? ORDER BY purchased_at DESC, purchase_id DESC`, grupoID)
	if err != nil {
		return comp, err
	}
	defer rows.Close()
	for rows.Next() {
		var p PontoPrecoGrupo
		if err := rows.Scan(&p.Data, &p.MercadoNome, &p.ProdutoNome, &p.PrecoBaseCentavos, &p.UnidadeBase, &p.TotalCentavos); err != nil {
			return comp, err
		}
		comp.Historico = append(comp.Historico, p)
	}
	return comp, rows.Err()
}

// RankingMercados: volume e descontos por mercado na janela (0 = todo o histórico).
// O apelido (nickname) vence o nome; o desconto médio é sobre o bruto (pago + desconto).
func (s *Servico) RankingMercados(diasJanela int) ([]EstatMercado, error) {
	q := `SELECT COALESCE(st.id,0), COALESCE(NULLIF(st.nickname,''), st.name, '(sem mercado)'),
		COUNT(*), COALESCE(SUM(p.total_cents),0), COALESCE(SUM(p.discount_cents),0)
		FROM purchases p LEFT JOIN stores st ON st.id = p.store_id
		WHERE p.status='confirmed'`
	args := []any{}
	if diasJanela > 0 {
		q += " AND p.purchased_at >= ?"
		args = append(args, time.Now().AddDate(0, 0, -diasJanela).Format("2006-01-02"))
	}
	q += " GROUP BY st.id ORDER BY SUM(p.total_cents) DESC"
	rows, err := s.C.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []EstatMercado{}
	for rows.Next() {
		var e EstatMercado
		if err := rows.Scan(&e.MercadoID, &e.MercadoNome, &e.NumCompras, &e.TotalCentavos, &e.DescontoTotalCentavos); err != nil {
			return nil, err
		}
		e.TicketMedio = mediaArredondada(e.TotalCentavos, e.NumCompras)
		if bruto := e.TotalCentavos + e.DescontoTotalCentavos; bruto > 0 {
			e.DescontoMedioPct = math.Round(float64(e.DescontoTotalCentavos)/float64(bruto)*1000) / 10
		}
		lista = append(lista, e)
	}
	return lista, rows.Err()
}
