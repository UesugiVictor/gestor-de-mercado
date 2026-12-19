package analises

import (
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Padrões de gasto (Fase 4): metas, evolução mensal com médias móveis, drill-down por
// categoria, Pareto de itens, essencial vs extra, inflação pessoal e formato de compras.
// Dinheiro sempre em centavos inteiros; percentuais arredondados a 1 casa decimal.

type Metas struct {
	MensalCentavos int64           `json:"mensal_centavos"` // 0 = sem meta definida
	PorCategoria   map[int64]int64 `json:"por_categoria"`   // category_id → centavos (só > 0)
}

type QuebraEssencial struct {
	EssencialCentavos int64   `json:"essencial_centavos"`
	ExtraCentavos     int64   `json:"extra_centavos"`
	SemGrupoCentavos  int64   `json:"sem_grupo_centavos"`
	PctEssencial      float64 `json:"pct_essencial"` // sobre essencial + extra (0 se ambos 0)
	PctExtra          float64 `json:"pct_extra"`
}

type PontoMes struct {
	Mes               string `json:"mes"` // "2026-12"
	TotalCentavos     int64  `json:"total_centavos"`
	DescontoCentavos  int64  `json:"desconto_centavos"`
	NumCompras        int    `json:"num_compras"`
	EssencialCentavos int64  `json:"essencial_centavos"`
	ExtraCentavos     int64  `json:"extra_centavos"`
}

type Evolucao struct {
	Meses           []PontoMes `json:"meses"`             // ordem cronológica ASC (últimos N meses com compras)
	Media3MCentavos int64      `json:"media_3m_centavos"` // média dos até 3 meses ANTERIORES ao mesRef
	Media6MCentavos int64      `json:"media_6m_centavos"` // média dos até 6 meses ANTERIORES ao mesRef
	MetaMensal      int64      `json:"meta_mensal_centavos"`
}

type ItemDrillDown struct {
	Nome           string  `json:"nome"` // nome do grupo, ou produto, ou raw_name
	GrupoID        int64   `json:"grupo_id"`
	Essencial      *bool   `json:"essencial"` // nil se sem grupo
	TotalCentavos  int64   `json:"total_centavos"`
	NumOcorrencias int     `json:"num_ocorrencias"`
	PctCategoria   float64 `json:"pct_categoria"`
}

type LancamentoDrillDown struct {
	CompraID      int64   `json:"compra_id"`
	Data          string  `json:"data"`
	MercadoNome   string  `json:"mercado_nome"`
	NomeBruto     string  `json:"nome_bruto"`
	Quantidade    float64 `json:"quantidade"`
	Unidade       string  `json:"unidade"`
	TotalCentavos int64   `json:"total_centavos"`
}

type DetalheCategoria struct {
	Mes           string                `json:"mes"`
	CategoriaID   int64                 `json:"categoria_id"`
	CategoriaNome string                `json:"categoria_nome"`
	TotalCentavos int64                 `json:"total_centavos"`
	PorItem       []ItemDrillDown       `json:"por_item"`    // ordenado por TotalCentavos DESC
	Lancamentos   []LancamentoDrillDown `json:"lancamentos"` // ordenado por Data DESC
}

type ItemPareto struct {
	Nome          string  `json:"nome"`
	GrupoID       int64   `json:"grupo_id"`
	CategoriaNome string  `json:"categoria_nome"`
	Cor           string  `json:"cor"`
	Essencial     *bool   `json:"essencial"`
	TotalCentavos int64   `json:"total_centavos"`
	PctTotal      float64 `json:"pct_total"`
	PctAcumulado  float64 `json:"pct_acumulado"`
	NumCompras    int     `json:"num_compras"`
}

type ItemInflacao struct {
	GrupoID             int64   `json:"grupo_id"`
	GrupoNome           string  `json:"grupo_nome"`
	UnidadeBase         string  `json:"unidade_base"`
	PrimeiroPrecoBase   float64 `json:"primeiro_preco_base"`
	PrimeiraData        string  `json:"primeira_data"`
	UltimoPrecoBase     float64 `json:"ultimo_preco_base"`
	UltimaData          string  `json:"ultima_data"`
	VariacaoPct         float64 `json:"variacao_pct"` // (ultimo - primeiro) / primeiro * 100
	NumCompras          int     `json:"num_compras"`
	GastoJanelaCentavos int64   `json:"gasto_janela_centavos"`
}

type ResumoInflacao struct {
	IndicePessoalPct float64        `json:"indice_pessoal_pct"` // média ponderada pelo gasto na janela
	Itens            []ItemInflacao `json:"itens"`              // ordenado por VariacaoPct DESC
}

type FaixaCompra struct {
	Faixa         string  `json:"faixa"` // "Pequena (< R$ 100)" | "Média (R$ 100–300)" | "Grande (≥ R$ 300)"
	NumCompras    int     `json:"num_compras"`
	TotalCentavos int64   `json:"total_centavos"`
	PctTotal      float64 `json:"pct_total"`
	TicketMedio   int64   `json:"ticket_medio"`
}

type PadraoFrequencia struct {
	TotalCompras       int           `json:"total_compras"`
	TotalCentavos      int64         `json:"total_centavos"`
	IntervaloMedioDias float64       `json:"intervalo_medio_dias"` // 0 se < 2 compras
	Faixas             []FaixaCompra `json:"faixas"`
}

// pct1 arredonda um percentual para 1 casa decimal (padrão do app).
func pct1(v float64) float64 { return math.Round(v*10) / 10 }

// ---- Metas ----

func (s *Servico) ObterMetas() (Metas, error) {
	m := Metas{PorCategoria: map[int64]int64{}}
	var valor string
	err := s.C.QueryRow("SELECT value FROM settings WHERE key='meta_mensal_centavos'").Scan(&valor)
	switch {
	case err == sql.ErrNoRows:
	case err != nil:
		return m, err
	default:
		n, err := strconv.ParseInt(strings.TrimSpace(valor), 10, 64)
		if err != nil || n < 0 {
			return m, fmt.Errorf("meta mensal inválida gravada nas configurações: %q", valor)
		}
		m.MensalCentavos = n
	}
	rows, err := s.C.Query("SELECT category_id, limit_cents FROM category_budgets")
	if err != nil {
		return m, err
	}
	defer rows.Close()
	for rows.Next() {
		var cat, limite int64
		if err := rows.Scan(&cat, &limite); err != nil {
			return m, err
		}
		if limite > 0 {
			m.PorCategoria[cat] = limite
		}
	}
	return m, rows.Err()
}

func (s *Servico) SalvarMetas(m Metas) error {
	if m.MensalCentavos < 0 {
		return fmt.Errorf("a meta mensal não pode ser negativa")
	}
	for cat, limite := range m.PorCategoria {
		if limite < 0 {
			return fmt.Errorf("a meta da categoria %d não pode ser negativa", cat)
		}
	}
	tx, err := s.C.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if m.MensalCentavos > 0 {
		_, err = tx.Exec(`INSERT INTO settings (key, value) VALUES ('meta_mensal_centavos', ?)
			ON CONFLICT(key) DO UPDATE SET value=excluded.value`, strconv.FormatInt(m.MensalCentavos, 10))
	} else {
		_, err = tx.Exec("DELETE FROM settings WHERE key='meta_mensal_centavos'")
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM category_budgets"); err != nil {
		return err
	}
	for cat, limite := range m.PorCategoria {
		if limite <= 0 {
			continue
		}
		if _, err := tx.Exec("INSERT INTO category_budgets (category_id, limit_cents) VALUES (?,?)", cat, limite); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---- Essencial vs extra ----

// quebraEssencialDoMes separa o gasto do mês em essencial / extra / sem grupo.
// Itens sem produto (ou produto sem grupo) caem em sem_grupo — não contam nos %.
func (s *Servico) quebraEssencialDoMes(mes string) (QuebraEssencial, error) {
	q := QuebraEssencial{}
	err := s.C.QueryRow(`SELECT
		COALESCE(SUM(CASE WHEN g.id IS NOT NULL AND g.essential=1 THEN i.total_cents ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN g.id IS NOT NULL AND g.essential=0 THEN i.total_cents ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN g.id IS NULL THEN i.total_cents ELSE 0 END),0)
		FROM items i
		JOIN purchases p ON p.id = i.purchase_id AND p.status='confirmed'
		LEFT JOIN products pr ON pr.id = i.product_id
		LEFT JOIN item_groups g ON g.id = pr.group_id
		WHERE strftime('%Y-%m', p.purchased_at)=?`, mes).
		Scan(&q.EssencialCentavos, &q.ExtraCentavos, &q.SemGrupoCentavos)
	if err != nil {
		return q, err
	}
	if base := q.EssencialCentavos + q.ExtraCentavos; base > 0 {
		q.PctEssencial = pct1(float64(q.EssencialCentavos) / float64(base) * 100)
		q.PctExtra = pct1(float64(q.ExtraCentavos) / float64(base) * 100)
	}
	return q, nil
}

// ---- Evolução mensal ----

// mediaMesesAnteriores é a média (arredondada ao centavo) dos até n meses com compras
// confirmadas estritamente anteriores a ref.
func (s *Servico) mediaMesesAnteriores(ref string, n int) (int64, error) {
	rows, err := s.C.Query(`SELECT SUM(total_cents) FROM purchases
		WHERE status='confirmed' AND strftime('%Y-%m', purchased_at) < ?
		GROUP BY strftime('%Y-%m', purchased_at) ORDER BY 1 DESC LIMIT ?`, ref, n)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var soma int64
	var meses int
	for rows.Next() {
		var total int64
		if err := rows.Scan(&total); err != nil {
			return 0, err
		}
		soma += total
		meses++
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return mediaArredondada(soma, meses), nil
}

func (s *Servico) EvolucaoMensal(mesRef string, numMeses int) (Evolucao, error) {
	if numMeses <= 0 {
		numMeses = 12
	}
	ev := Evolucao{Meses: []PontoMes{}}
	metas, err := s.ObterMetas()
	if err != nil {
		return ev, err
	}
	ev.MetaMensal = metas.MensalCentavos
	q := `SELECT DISTINCT strftime('%Y-%m', purchased_at) AS m FROM purchases WHERE status='confirmed'`
	args := []any{}
	if mesRef != "" {
		q += " AND strftime('%Y-%m', purchased_at) <= ?"
		args = append(args, mesRef)
	}
	q += " ORDER BY m DESC LIMIT ?"
	args = append(args, numMeses)
	rows, err := s.C.Query(q, args...)
	if err != nil {
		return ev, err
	}
	var meses []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			rows.Close()
			return ev, err
		}
		meses = append(meses, m)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ev, err
	}
	rows.Close() // conexão única: fecha antes das consultas por mês
	// Veio DESC (últimos N); a série é cronológica ASC.
	for i, j := 0, len(meses)-1; i < j; i, j = i+1, j-1 {
		meses[i], meses[j] = meses[j], meses[i]
	}
	for _, mes := range meses {
		pm := PontoMes{Mes: mes}
		err := s.C.QueryRow(`SELECT COALESCE(SUM(total_cents),0), COALESCE(SUM(discount_cents),0), COUNT(*)
			FROM purchases WHERE status='confirmed' AND strftime('%Y-%m', purchased_at)=?`, mes).
			Scan(&pm.TotalCentavos, &pm.DescontoCentavos, &pm.NumCompras)
		if err != nil {
			return ev, err
		}
		quebra, err := s.quebraEssencialDoMes(mes)
		if err != nil {
			return ev, err
		}
		pm.EssencialCentavos, pm.ExtraCentavos = quebra.EssencialCentavos, quebra.ExtraCentavos
		ev.Meses = append(ev.Meses, pm)
	}
	// Médias móveis: estritamente anteriores ao mês de referência (sem ele e sem rascunhos).
	ref := mesRef
	if ref == "" && len(meses) > 0 {
		ref = meses[len(meses)-1]
	}
	if ref != "" {
		if ev.Media3MCentavos, err = s.mediaMesesAnteriores(ref, 3); err != nil {
			return ev, err
		}
		if ev.Media6MCentavos, err = s.mediaMesesAnteriores(ref, 6); err != nil {
			return ev, err
		}
	}
	return ev, nil
}

// ---- Drill-down por categoria ----

// joinsItemCategoria é o FROM/WHERE comum do drill-down: categoria efetiva do item
// (item → produto → grupo) em compras confirmadas do mês.
const joinsItemCategoria = `FROM items i
	JOIN purchases p ON p.id = i.purchase_id AND p.status='confirmed'
	LEFT JOIN products pr ON pr.id = i.product_id
	LEFT JOIN item_groups g ON g.id = pr.group_id
	LEFT JOIN stores st ON st.id = p.store_id
	WHERE strftime('%Y-%m', p.purchased_at)=? AND COALESCE(i.category_id, pr.category_id, g.category_id, 0)=?`

func (s *Servico) DetalheCategoriaNoMes(mes string, categoriaID int64) (DetalheCategoria, error) {
	d := DetalheCategoria{Mes: mes, CategoriaID: categoriaID, PorItem: []ItemDrillDown{}, Lancamentos: []LancamentoDrillDown{}}
	err := s.C.QueryRow("SELECT name FROM categories WHERE id=?", categoriaID).Scan(&d.CategoriaNome)
	if err == sql.ErrNoRows {
		d.CategoriaNome = "Sem categoria"
	} else if err != nil {
		return d, err
	}
	if err := s.C.QueryRow("SELECT COALESCE(SUM(i.total_cents),0) "+joinsItemCategoria, mes, categoriaID).Scan(&d.TotalCentavos); err != nil {
		return d, err
	}
	// Agrupa por grupo quando existe; senão pelo nome canônico (ou nome cru).
	rows, err := s.C.Query(`SELECT
		CASE WHEN g.id IS NOT NULL THEN g.name ELSE COALESCE(pr.canonical_name, i.raw_name) END,
		COALESCE(g.id, 0),
		MAX(CASE WHEN g.id IS NOT NULL THEN g.essential END),
		SUM(i.total_cents), COUNT(*) `+joinsItemCategoria+`
		GROUP BY CASE WHEN g.id IS NOT NULL THEN 'g:'||g.id ELSE 'n:'||COALESCE(pr.canonical_name, i.raw_name) END
		ORDER BY SUM(i.total_cents) DESC`, mes, categoriaID)
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var it ItemDrillDown
		var essencial sql.NullInt64
		if err := rows.Scan(&it.Nome, &it.GrupoID, &essencial, &it.TotalCentavos, &it.NumOcorrencias); err != nil {
			rows.Close()
			return d, err
		}
		if essencial.Valid {
			v := essencial.Int64 == 1
			it.Essencial = &v
		}
		if d.TotalCentavos > 0 {
			it.PctCategoria = pct1(float64(it.TotalCentavos) / float64(d.TotalCentavos) * 100)
		}
		d.PorItem = append(d.PorItem, it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return d, err
	}
	rows.Close()
	rows, err = s.C.Query(`SELECT p.id, p.purchased_at, COALESCE(NULLIF(st.nickname,''), st.name, ''),
		i.raw_name, i.quantity, i.unit, i.total_cents `+joinsItemCategoria+`
		ORDER BY p.purchased_at DESC, p.id DESC LIMIT 200`, mes, categoriaID)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var l LancamentoDrillDown
		if err := rows.Scan(&l.CompraID, &l.Data, &l.MercadoNome, &l.NomeBruto, &l.Quantidade, &l.Unidade, &l.TotalCentavos); err != nil {
			return d, err
		}
		d.Lancamentos = append(d.Lancamentos, l)
	}
	return d, rows.Err()
}

// ---- Pareto ----

func (s *Servico) ParetoItens(diasJanela int, limite int) ([]ItemPareto, error) {
	if limite <= 0 {
		limite = 20
	}
	q := `SELECT
		CASE WHEN g.id IS NOT NULL THEN g.name WHEN pr.id IS NOT NULL THEN pr.canonical_name ELSE UPPER(TRIM(i.raw_name)) END,
		COALESCE(g.id, 0),
		MAX(COALESCE(c.name, '')), MAX(COALESCE(c.color, '')),
		MAX(CASE WHEN g.id IS NOT NULL THEN g.essential END),
		SUM(i.total_cents), COUNT(DISTINCT p.id)
		FROM items i
		JOIN purchases p ON p.id = i.purchase_id AND p.status='confirmed'
		LEFT JOIN products pr ON pr.id = i.product_id
		LEFT JOIN item_groups g ON g.id = pr.group_id
		LEFT JOIN categories c ON c.id = COALESCE(i.category_id, pr.category_id, g.category_id)`
	args := []any{}
	if diasJanela > 0 {
		q += " WHERE p.purchased_at >= ?"
		args = append(args, time.Now().AddDate(0, 0, -diasJanela).Format("2006-01-02"))
	}
	q += ` GROUP BY CASE WHEN g.id IS NOT NULL THEN 'g:'||g.id WHEN pr.id IS NOT NULL THEN 'p:'||pr.id ELSE 'n:'||UPPER(TRIM(i.raw_name)) END
		ORDER BY SUM(i.total_cents) DESC`
	rows, err := s.C.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	todos := []ItemPareto{}
	var universo int64
	for rows.Next() {
		var it ItemPareto
		var essencial sql.NullInt64
		if err := rows.Scan(&it.Nome, &it.GrupoID, &it.CategoriaNome, &it.Cor, &essencial, &it.TotalCentavos, &it.NumCompras); err != nil {
			return nil, err
		}
		if essencial.Valid {
			v := essencial.Int64 == 1
			it.Essencial = &v
		}
		universo += it.TotalCentavos
		todos = append(todos, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// PctTotal é sobre TODOS os itens da janela, não só o Top N.
	lista := []ItemPareto{}
	acum := 0.0
	for i, it := range todos {
		if i >= limite {
			break
		}
		if universo > 0 {
			it.PctTotal = pct1(float64(it.TotalCentavos) / float64(universo) * 100)
		}
		acum += it.PctTotal
		it.PctAcumulado = pct1(acum)
		lista = append(lista, it)
	}
	return lista, nil
}

// ---- Inflação pessoal ----

func (s *Servico) InflacaoPessoal(diasJanela int) (ResumoInflacao, error) {
	if diasJanela <= 0 {
		diasJanela = 180
	}
	corte := time.Now().AddDate(0, 0, -diasJanela).Format("2006-01-02")
	res := ResumoInflacao{Itens: []ItemInflacao{}}
	rows, err := s.C.Query(`SELECT v.group_id, g.name, g.base_unit, v.purchase_id, v.purchased_at,
		v.base_unit_price_cents, v.total_cents
		FROM v_price_history v
		JOIN item_groups g ON g.id = v.group_id
		WHERE v.group_id IS NOT NULL AND v.base_unit = g.base_unit
		  AND v.purchased_at >= ? AND v.base_unit_price_cents > 0
		ORDER BY v.group_id, v.purchased_at ASC, v.purchase_id ASC`, corte)
	if err != nil {
		return res, err
	}
	defer rows.Close()
	type obsGrupo struct {
		nome, unidade            string
		primeiro, ultimo         float64
		primeiraData, ultimaData string
		gasto                    int64
		compras                  map[int64]bool
	}
	porGrupo := map[int64]*obsGrupo{}
	ordem := []int64{}
	for rows.Next() {
		var gid, pid int64
		var nome, unidade, data string
		var preco float64
		var total int64
		if err := rows.Scan(&gid, &nome, &unidade, &pid, &data, &preco, &total); err != nil {
			return res, err
		}
		o := porGrupo[gid]
		if o == nil {
			o = &obsGrupo{nome: nome, unidade: unidade, primeiro: preco, primeiraData: data, compras: map[int64]bool{}}
			porGrupo[gid] = o
			ordem = append(ordem, gid)
		}
		o.ultimo, o.ultimaData = preco, data
		o.gasto += total
		o.compras[pid] = true
	}
	if err := rows.Err(); err != nil {
		return res, err
	}
	var somaPonderada float64
	var somaGasto int64
	for _, gid := range ordem {
		o := porGrupo[gid]
		if len(o.compras) < 2 {
			continue
		}
		d1, err1 := time.Parse("2006-01-02", o.primeiraData[:10])
		d2, err2 := time.Parse("2006-01-02", o.ultimaData[:10])
		// ≥2 observações E ≥14 dias entre a primeira e a última: 2 compras na mesma
		// semana são ruído, não inflação.
		if err1 != nil || err2 != nil || d2.Sub(d1).Hours()/24 < 14 || o.primeiro <= 0 {
			continue
		}
		variacao := pct1((o.ultimo - o.primeiro) / o.primeiro * 100)
		res.Itens = append(res.Itens, ItemInflacao{
			GrupoID: gid, GrupoNome: o.nome, UnidadeBase: o.unidade,
			PrimeiroPrecoBase: o.primeiro, PrimeiraData: o.primeiraData,
			UltimoPrecoBase: o.ultimo, UltimaData: o.ultimaData,
			VariacaoPct: variacao, NumCompras: len(o.compras), GastoJanelaCentavos: o.gasto,
		})
		somaPonderada += variacao * float64(o.gasto)
		somaGasto += o.gasto
	}
	if somaGasto > 0 {
		res.IndicePessoalPct = pct1(somaPonderada / float64(somaGasto))
	}
	sort.Slice(res.Itens, func(i, j int) bool { return res.Itens[i].VariacaoPct > res.Itens[j].VariacaoPct })
	return res, nil
}

// ---- Formato das compras ----

func (s *Servico) PadraoFrequencia(mes string, diasJanela int) (PadraoFrequencia, error) {
	p := PadraoFrequencia{Faixas: []FaixaCompra{
		{Faixa: "Pequena (< R$ 100)"},
		{Faixa: "Média (R$ 100–300)"},
		{Faixa: "Grande (≥ R$ 300)"},
	}}
	q := `SELECT purchased_at, total_cents FROM purchases WHERE status='confirmed'`
	args := []any{}
	if mes != "" {
		q += " AND strftime('%Y-%m', purchased_at)=?"
		args = append(args, mes)
	} else if diasJanela > 0 {
		q += " AND purchased_at >= ?"
		args = append(args, time.Now().AddDate(0, 0, -diasJanela).Format("2006-01-02"))
	}
	q += " ORDER BY purchased_at"
	rows, err := s.C.Query(q, args...)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	datas := map[string]bool{}
	for rows.Next() {
		var data string
		var total int64
		if err := rows.Scan(&data, &total); err != nil {
			return p, err
		}
		p.TotalCompras++
		p.TotalCentavos += total
		datas[data[:10]] = true
		switch {
		case total < 10000:
			p.Faixas[0].NumCompras++
			p.Faixas[0].TotalCentavos += total
		case total < 30000:
			p.Faixas[1].NumCompras++
			p.Faixas[1].TotalCentavos += total
		default:
			p.Faixas[2].NumCompras++
			p.Faixas[2].TotalCentavos += total
		}
	}
	if err := rows.Err(); err != nil {
		return p, err
	}
	for i := range p.Faixas {
		f := &p.Faixas[i]
		f.TicketMedio = mediaArredondada(f.TotalCentavos, f.NumCompras)
		if p.TotalCentavos > 0 {
			f.PctTotal = pct1(float64(f.TotalCentavos) / float64(p.TotalCentavos) * 100)
		}
	}
	// Intervalo médio sobre datas DISTINTAS ordenadas (idas no mesmo dia contam uma vez).
	if len(datas) >= 2 {
		unicas := make([]string, 0, len(datas))
		for d := range datas {
			unicas = append(unicas, d)
		}
		sort.Strings(unicas)
		var somaDias float64
		var anterior time.Time
		for i, d := range unicas {
			atual, err := time.Parse("2006-01-02", d)
			if err != nil {
				continue
			}
			if i > 0 {
				somaDias += atual.Sub(anterior).Hours() / 24
			}
			anterior = atual
		}
		p.IntervaloMedioDias = pct1(somaDias / float64(len(unicas)-1))
	}
	return p, nil
}
