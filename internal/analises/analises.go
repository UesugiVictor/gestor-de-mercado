// Package analises responde as perguntas dos dashboards: gasto por categoria/mês,
// evolução de preços e estatísticas por mercado.
package analises

import (
	"database/sql"
	"sort"

	"gestor/internal/compras"
)

type GastoCategoria struct {
	CategoriaID  int64  `json:"categoria_id"`
	Nome         string `json:"nome"`
	Cor          string `json:"cor"`
	Centavos     int64  `json:"centavos"`
	MetaCentavos int64  `json:"meta_centavos"` // 0 = sem meta definida para a categoria
}

type ResumoMes struct {
	Mes                 string           `json:"mes"`
	TotalCentavos       int64            `json:"total_centavos"`
	DescontoCentavos    int64            `json:"desconto_centavos"`
	NumCompras          int              `json:"num_compras"`
	TicketMedioCentavos int64            `json:"ticket_medio_centavos"`
	PorCategoria        []GastoCategoria `json:"por_categoria"`
	Ultimas             []compras.Resumo `json:"ultimas"`
	Essencial           QuebraEssencial  `json:"essencial"`
	MetaMensalCentavos  int64            `json:"meta_mensal_centavos"`
	Media3MCentavos     int64            `json:"media_3m_centavos"`
}

type PontoPreco struct {
	Data              string  `json:"data"`
	MercadoNome       string  `json:"mercado_nome"`
	PrecoBaseCentavos float64 `json:"preco_base_centavos"`
	UnidadeBase       string  `json:"unidade_base"`
	PrecoUnitCentavos int64   `json:"preco_unit_centavos"`
}

type Servico struct{ C *sql.DB }

func (s *Servico) Meses() ([]string, error) {
	rows, err := s.C.Query(`SELECT DISTINCT strftime('%Y-%m', purchased_at) AS m
		FROM purchases WHERE status='confirmed' ORDER BY m DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []string{}
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, err
		}
		lista = append(lista, m)
	}
	return lista, rows.Err()
}

func (s *Servico) ResumoDoMes(mes string) (ResumoMes, error) {
	r := ResumoMes{Mes: mes, PorCategoria: []GastoCategoria{}, Ultimas: []compras.Resumo{}}
	err := s.C.QueryRow(`SELECT COALESCE(SUM(total_cents),0), COUNT(*), COALESCE(SUM(discount_cents),0) FROM purchases
		WHERE status='confirmed' AND strftime('%Y-%m', purchased_at)=?`, mes).
		Scan(&r.TotalCentavos, &r.NumCompras, &r.DescontoCentavos)
	if err != nil {
		return r, err
	}
	r.TicketMedioCentavos = mediaArredondada(r.TotalCentavos, r.NumCompras)
	rows, err := s.C.Query(`SELECT COALESCE(v.category_id,0), COALESCE(c.name,'Sem categoria'),
		COALESCE(c.color,'#94a3b8'), v.total_cents
		FROM v_monthly_category v LEFT JOIN categories c ON c.id = v.category_id
		WHERE v.month=? ORDER BY v.total_cents DESC`, mes)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var g GastoCategoria
		if err := rows.Scan(&g.CategoriaID, &g.Nome, &g.Cor, &g.Centavos); err != nil {
			return r, err
		}
		r.PorCategoria = append(r.PorCategoria, g)
	}
	if err := rows.Err(); err != nil {
		return r, err
	}
	// Barras somam itens (bruto) e o total é o pago (líquido): quando os itens somam mais,
	// a diferença é o desconto, já exibido; quando somam menos (item faltando, parser), o
	// buraco não aparecia em lugar nenhum. Vira a barra "Não detalhado", e vale sempre
	// Σ barras − desconto = total.
	var naoDetalhado int64
	err = s.C.QueryRow(`SELECT COALESCE(SUM(MAX(0, p.total_cents -
			COALESCE((SELECT SUM(i.total_cents) FROM items i WHERE i.purchase_id = p.id), 0))), 0)
		FROM purchases p
		WHERE p.status='confirmed' AND strftime('%Y-%m', p.purchased_at)=?`, mes).Scan(&naoDetalhado)
	if err != nil {
		return r, err
	}
	if naoDetalhado > 0 {
		r.PorCategoria = append(r.PorCategoria, GastoCategoria{
			CategoriaID: 0, Nome: "Não detalhado", Cor: "#64748b", Centavos: naoDetalhado,
		})
		// Estável: empates mantêm a ordem do SQL e a barra nova fica depois das iguais.
		sort.SliceStable(r.PorCategoria, func(a, b int) bool {
			return r.PorCategoria[a].Centavos > r.PorCategoria[b].Centavos
		})
	}
	ultimas, err := s.ultimasDoMes(mes, 5)
	if err != nil {
		return r, err
	}
	r.Ultimas = ultimas
	// Metas e padrões (Fase 4): só ENRIQUECEM o resumo — os valores das barras e a barra
	// "Não detalhado" ficam intactos (invariante Σ barras − desconto = total pago).
	metas, err := s.ObterMetas()
	if err != nil {
		return r, err
	}
	r.MetaMensalCentavos = metas.MensalCentavos
	for i := range r.PorCategoria {
		r.PorCategoria[i].MetaCentavos = metas.PorCategoria[r.PorCategoria[i].CategoriaID]
	}
	if r.Essencial, err = s.quebraEssencialDoMes(mes); err != nil {
		return r, err
	}
	if r.Media3MCentavos, err = s.mediaMesesAnteriores(mes, 3); err != nil {
		return r, err
	}
	return r, nil
}

func (s *Servico) ultimasDoMes(mes string, limite int) ([]compras.Resumo, error) {
	rows, err := s.C.Query(`SELECT p.id, p.purchased_at, COALESCE(NULLIF(st.nickname,''), st.name, ''), p.total_cents, p.status, p.source,
		(SELECT COUNT(*) FROM items i WHERE i.purchase_id=p.id)
		FROM purchases p LEFT JOIN stores st ON st.id = p.store_id
		WHERE p.status='confirmed' AND strftime('%Y-%m', p.purchased_at)=?
		ORDER BY p.purchased_at DESC, p.id DESC LIMIT ?`, mes, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []compras.Resumo{}
	for rows.Next() {
		var r compras.Resumo
		if err := rows.Scan(&r.ID, &r.Data, &r.MercadoNome, &r.TotalCentavos, &r.Status, &r.Origem, &r.NumItens); err != nil {
			return nil, err
		}
		lista = append(lista, r)
	}
	return lista, rows.Err()
}

func (s *Servico) HistoricoPrecos(produtoID int64) ([]PontoPreco, error) {
	rows, err := s.C.Query(`SELECT purchased_at, COALESCE(store_name,''), base_unit_price_cents, base_unit, unit_price_cents
		FROM v_price_history WHERE product_id=? ORDER BY purchased_at`, produtoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []PontoPreco{}
	for rows.Next() {
		var p PontoPreco
		if err := rows.Scan(&p.Data, &p.MercadoNome, &p.PrecoBaseCentavos, &p.UnidadeBase, &p.PrecoUnitCentavos); err != nil {
			return nil, err
		}
		lista = append(lista, p)
	}
	return lista, rows.Err()
}

// HistoricoPrecosGrupo lista as observações de todas as marcas do grupo, da mais recente
// para a mais antiga (o comparativo por mercado se apoia nesta mesma view).
func (s *Servico) HistoricoPrecosGrupo(grupoID int64) ([]PontoPrecoGrupo, error) {
	rows, err := s.C.Query(`SELECT purchased_at, COALESCE(store_name,''), canonical_name,
		base_unit_price_cents, base_unit, total_cents
		FROM v_price_history WHERE group_id=? ORDER BY purchased_at DESC, purchase_id DESC`, grupoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []PontoPrecoGrupo{}
	for rows.Next() {
		var p PontoPrecoGrupo
		if err := rows.Scan(&p.Data, &p.MercadoNome, &p.ProdutoNome, &p.PrecoBaseCentavos, &p.UnidadeBase, &p.TotalCentavos); err != nil {
			return nil, err
		}
		lista = append(lista, p)
	}
	return lista, rows.Err()
}

// mediaArredondada divide arredondando ao centavo mais próximo (truncar puxava o ticket
// médio sempre para baixo). Totais são não negativos; n <= 0 dá 0.
func mediaArredondada(total int64, n int) int64 {
	if n <= 0 {
		return 0
	}
	return (total + int64(n)/2) / int64(n)
}
