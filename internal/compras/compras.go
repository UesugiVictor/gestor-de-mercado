// Package compras cuida do ciclo da compra: rascunho (review) → revisão → confirmada.
// A revisão nunca é pulada: extração entra como 'review' e só vira 'confirmed' com clique.
package compras

import (
	"database/sql"
	"fmt"
	"math"
	"os"
	"strings"
	"time"
	"unicode"

	"gestor/internal/catalogo"
	"gestor/internal/unidades"
)

type Item struct {
	ID                    int64   `json:"id"`
	CompraID              int64   `json:"compra_id"`
	ProdutoID             int64   `json:"produto_id"`
	ProdutoNome           string  `json:"produto_nome"`
	NomeBruto             string  `json:"nome_bruto"`
	Quantidade            float64 `json:"quantidade"`
	Unidade               string  `json:"unidade"`
	PrecoUnitarioCentavos int64   `json:"preco_unitario_centavos"`
	TotalCentavos         int64   `json:"total_centavos"`
	CategoriaID           int64   `json:"categoria_id"`
	CategoriaNome         string  `json:"categoria_nome"`
	Cor                   string  `json:"cor"`
	SugestaoIA            bool    `json:"sugestao_ia"`       // sugestão não confirmada pelo usuário
	NovoProdutoNome       string  `json:"novo_produto_nome"` // nome canônico proposto pela IA; criado ao confirmar
	GrupoID               int64   `json:"grupo_id"`
	GrupoNome             string  `json:"grupo_nome"`
	NovoGrupoNome         string  `json:"novo_grupo_nome"` // item genérico proposto; criado ao confirmar
	NovoPackSize          float64 `json:"novo_pack_size"`
	NovoPackUnit          string  `json:"novo_pack_unit"`
	NovoEssencial         bool    `json:"novo_essencial"`
}

type Compra struct {
	ID               int64  `json:"id"`
	MercadoID        int64  `json:"mercado_id"`
	MercadoNome      string `json:"mercado_nome"`
	Data             string `json:"data"` // ISO-8601 local
	TotalCentavos    int64  `json:"total_centavos"`
	DescontoCentavos int64  `json:"desconto_centavos"`
	FormaPagamento   string `json:"forma_pagamento"`
	ChaveAcesso      string `json:"chave_acesso"`
	Origem           string `json:"origem"` // qrcode | llm | manual
	Status           string `json:"status"` // review | confirmed
	CaminhoImagem    string `json:"caminho_imagem"`
	ExtracaoBruta    string `json:"extracao_bruta"` // JSON/HTML bruto p/ auditoria e reprocessamento
	Observacoes      string `json:"observacoes"`
	Itens            []Item `json:"itens"`
}

type Resumo struct {
	ID            int64  `json:"id"`
	Data          string `json:"data"`
	MercadoNome   string `json:"mercado_nome"`
	TotalCentavos int64  `json:"total_centavos"`
	Status        string `json:"status"`
	Origem        string `json:"origem"`
	NumItens      int    `json:"num_itens"`
}

type Servico struct {
	C   *sql.DB
	Cat *catalogo.Servico
}

func (s *Servico) validar(c *Compra) error {
	if strings.TrimSpace(c.Data) == "" {
		c.Data = time.Now().Format("2006-01-02T15:04")
	}
	if _, err := time.Parse("2006-01-02T15:04", c.Data); err != nil {
		if _, err2 := time.Parse("2006-01-02T15:04:05", c.Data); err2 != nil {
			return fmt.Errorf("data inválida: %q", c.Data)
		}
	}
	if c.TotalCentavos < 0 {
		return fmt.Errorf("o total da compra não pode ser negativo")
	}
	if c.DescontoCentavos < 0 {
		return fmt.Errorf("o desconto não pode ser negativo")
	}
	for _, i := range c.Itens {
		if i.Quantidade < 0 || i.PrecoUnitarioCentavos < 0 || i.TotalCentavos < 0 {
			return fmt.Errorf("item %q: quantidade, preço e total não podem ser negativos", i.NomeBruto)
		}
	}
	chave, err := normalizarChave(c.ChaveAcesso)
	if err != nil {
		return err
	}
	c.ChaveAcesso = chave
	if c.Origem == "" {
		c.Origem = "manual"
	}
	if c.Status == "" {
		c.Status = "review"
	}
	return nil
}

// normalizarChave aceita a chave como impressa na nota (grupos separados por espaço ou
// ponto) e exige os 44 dígitos: chave malformada gravada não deduplica nada. Vazia = sem
// chave. Não usa o pacote extracao de propósito: compras não depende da importação.
func normalizarChave(s string) (string, error) {
	d := strings.Map(func(r rune) rune {
		if r == '.' || r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	if d == "" {
		return "", nil
	}
	if len(d) != 44 || strings.IndexFunc(d, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return "", fmt.Errorf("a chave de acesso precisa ter 44 dígitos")
	}
	return d, nil
}

// erroChave troca a violação de UNIQUE da chave pela mensagem que o usuário entende.
func erroChave(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: purchases.access_key") {
		return fmt.Errorf("esta chave de acesso já pertence a outra compra")
	}
	return err
}

func totalDosItens(itens []Item) int64 {
	var soma int64
	for _, i := range itens {
		soma += i.TotalCentavos
	}
	return soma
}

func prepararItem(i Item) Item {
	i.NomeBruto = strings.TrimSpace(i.NomeBruto)
	// Unidade canônica: "KG"/"Kg"/"kg" viram a mesma base no histórico de preços.
	i.Unidade = unidades.Normalizar(i.Unidade)
	// Quantidade 0 é respeitada (linha sem valor): coagir para 1 cobraria preço cheio
	// por um campo apagado. A extração já traz default 1 via sanitizar.
	if i.TotalCentavos == 0 && i.PrecoUnitarioCentavos > 0 {
		i.TotalCentavos = int64(math.Round(float64(i.PrecoUnitarioCentavos) * i.Quantidade))
	}
	if i.PrecoUnitarioCentavos == 0 && i.TotalCentavos > 0 && i.Quantidade > 0 {
		i.PrecoUnitarioCentavos = int64(math.Round(float64(i.TotalCentavos) / i.Quantidade))
	}
	return i
}

// prepararTotais normaliza os itens e fecha total e desconto da compra; é a regra única de
// Criar e Confirmar. Manual não tem total de nota independente: o total segue os itens.
// Importada preserva o valor pago e a diferença positiva vira desconto (itens intactos).
// Total 0 (desconhecido) vira a soma dos itens.
func prepararTotais(c *Compra) error {
	// Prepara antes de somar: o total do item pode nascer do preço unitário.
	for i := range c.Itens {
		c.Itens[i] = prepararItem(c.Itens[i])
		if c.Itens[i].NomeBruto == "" {
			return fmt.Errorf("todo item precisa de um nome")
		}
	}
	soma := totalDosItens(c.Itens)
	if c.Origem == "manual" || c.TotalCentavos == 0 {
		c.TotalCentavos = soma
	}
	if c.Origem != "manual" && soma > c.TotalCentavos {
		c.DescontoCentavos = soma - c.TotalCentavos
	} else {
		c.DescontoCentavos = 0
	}
	return nil
}

// anulaveis devolve mercado e chave como NULL quando ausentes (chave vazia repetida
// violaria o UNIQUE; mercado 0 violaria a FK).
func anulaveis(c Compra) (mercado, chave any) {
	if c.MercadoID > 0 {
		mercado = c.MercadoID
	}
	if c.ChaveAcesso != "" {
		chave = c.ChaveAcesso
	}
	return mercado, chave
}

// Criar grava uma compra (rascunho de extração ou entrada manual).
func (s *Servico) Criar(c Compra) (int64, error) {
	if err := s.validar(&c); err != nil {
		return 0, err
	}
	if err := prepararTotais(&c); err != nil {
		return 0, err
	}
	// Resolve pelo alias ANTES da tx: com MaxOpenConns(1), consultar o catálogo pelo *sql.DB
	// dentro da tx trava. O casamento por EAN é de quem monta a compra (tem o EAN real).
	for i := range c.Itens {
		it := &c.Itens[i]
		if it.ProdutoID == 0 {
			if pid, _ := s.Cat.ProdutoPorAlias(it.NomeBruto); pid > 0 {
				it.ProdutoID = pid
			}
		}
	}
	mercado, chave := anulaveis(c)
	tx, err := s.C.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	r, err := tx.Exec(`INSERT INTO purchases
		(store_id, purchased_at, total_cents, discount_cents, payment_method, access_key, source, status, receipt_image_path, raw_extraction, notes)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		mercado, c.Data, c.TotalCentavos, c.DescontoCentavos, c.FormaPagamento, chave, c.Origem, c.Status,
		c.CaminhoImagem, c.ExtracaoBruta, c.Observacoes)
	if err != nil {
		return 0, erroChave(err)
	}
	id, err := r.LastInsertId()
	if err != nil {
		return 0, err
	}
	// Os itens entram na mesma tx; os produtos já foram resolvidos acima.
	for _, i := range c.Itens {
		var cat, prod any
		if i.CategoriaID > 0 {
			cat = i.CategoriaID
		}
		if i.ProdutoID > 0 {
			prod = i.ProdutoID
		}
		if _, err := tx.Exec(`INSERT INTO items
			(purchase_id, product_id, raw_name, quantity, unit, unit_price_cents, total_cents, category_id, sugestao_ia, novo_produto_nome,
			 novo_grupo_nome, novo_pack_size, novo_pack_unit, novo_essencial)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, prod, i.NomeBruto, i.Quantidade, i.Unidade, i.PrecoUnitarioCentavos, i.TotalCentavos, cat, i.SugestaoIA, i.NovoProdutoNome,
			i.NovoGrupoNome, i.NovoPackSize, i.NovoPackUnit, i.NovoEssencial); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

const consultaCompra = `SELECT p.id, COALESCE(p.store_id,0), COALESCE(NULLIF(s.nickname,''), s.name, ''), p.purchased_at,
	p.total_cents, p.discount_cents, COALESCE(p.payment_method,''), COALESCE(p.access_key,''),
	p.source, p.status, COALESCE(p.receipt_image_path,''), COALESCE(p.raw_extraction,''), COALESCE(p.notes,'')
	FROM purchases p LEFT JOIN stores s ON s.id = p.store_id`

func (s *Servico) Obter(id int64) (Compra, error) {
	var c Compra
	err := s.C.QueryRow(consultaCompra+" WHERE p.id=?", id).Scan(
		&c.ID, &c.MercadoID, &c.MercadoNome, &c.Data, &c.TotalCentavos, &c.DescontoCentavos,
		&c.FormaPagamento, &c.ChaveAcesso, &c.Origem, &c.Status, &c.CaminhoImagem, &c.ExtracaoBruta, &c.Observacoes)
	if err != nil {
		return c, err
	}
	c.Itens = []Item{}
	rows, err := s.C.Query(`SELECT i.id, i.purchase_id, COALESCE(i.product_id,0), COALESCE(pr.canonical_name,''),
		i.raw_name, i.quantity, i.unit, i.unit_price_cents, i.total_cents,
		COALESCE(i.category_id, pr.category_id, g.category_id, 0), COALESCE(c.name,''), COALESCE(c.color,''), i.sugestao_ia,
		i.novo_produto_nome, COALESCE(pr.group_id,0), COALESCE(g.name,''),
		i.novo_grupo_nome, i.novo_pack_size, i.novo_pack_unit, i.novo_essencial
		FROM items i
		LEFT JOIN products pr ON pr.id = i.product_id
		LEFT JOIN item_groups g ON g.id = pr.group_id
		LEFT JOIN categories c ON c.id = COALESCE(i.category_id, pr.category_id, g.category_id)
		WHERE i.purchase_id=? ORDER BY i.id`, id)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var i Item
		if err := rows.Scan(&i.ID, &i.CompraID, &i.ProdutoID, &i.ProdutoNome, &i.NomeBruto, &i.Quantidade,
			&i.Unidade, &i.PrecoUnitarioCentavos, &i.TotalCentavos, &i.CategoriaID, &i.CategoriaNome, &i.Cor, &i.SugestaoIA,
			&i.NovoProdutoNome, &i.GrupoID, &i.GrupoNome,
			&i.NovoGrupoNome, &i.NovoPackSize, &i.NovoPackUnit, &i.NovoEssencial); err != nil {
			return c, err
		}
		c.Itens = append(c.Itens, i)
	}
	return c, rows.Err()
}

// Listar devolve compras do mês ("2006-01") ou as últimas 200 se mes vazio.
func (s *Servico) Listar(mes string) ([]Resumo, error) {
	q := `SELECT p.id, p.purchased_at, COALESCE(NULLIF(s.nickname,''), s.name, ''), p.total_cents, p.status, p.source,
		(SELECT COUNT(*) FROM items i WHERE i.purchase_id = p.id)
		FROM purchases p LEFT JOIN stores s ON s.id = p.store_id`
	args := []any{}
	if mes != "" {
		q += " WHERE strftime('%Y-%m', p.purchased_at) = ?"
		args = append(args, mes)
	}
	q += " ORDER BY p.purchased_at DESC, p.id DESC"
	if mes == "" {
		q += " LIMIT 200" // "Todas" é capped por desempenho; mês filtrado vem completo
	}
	rows, err := s.C.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []Resumo{}
	for rows.Next() {
		var r Resumo
		if err := rows.Scan(&r.ID, &r.Data, &r.MercadoNome, &r.TotalCentavos, &r.Status, &r.Origem, &r.NumItens); err != nil {
			return nil, err
		}
		lista = append(lista, r)
	}
	return lista, rows.Err()
}

// Confirmar salva a revisão e marca como confirmada, criando os produtos propostos pela IA
// e aprendendo os aliases dos itens ligados a produtos. Tudo numa tx só: qualquer falha
// desfaz tudo — nada de produto órfão, alias aprendido pela metade ou compra "confirmada"
// que devolveu erro.
func (s *Servico) Confirmar(c Compra) error {
	if err := s.validar(&c); err != nil {
		return err
	}
	tx, err := s.C.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Dentro da tx, só tx: o *sql.DB (s.C, s.Cat) esperaria a conexão única e travaria.
	// A origem vem do banco, não do cliente: a tela pode omiti-la, e "manual" zeraria
	// silenciosamente o desconto de uma nota importada. O total do cliente vale (a
	// revisão e o ReprocessarNota o corrigem legitimamente).
	if err := tx.QueryRow("SELECT source FROM purchases WHERE id=?", c.ID).Scan(&c.Origem); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("compra não encontrada (foi excluída?)")
		}
		return err
	}
	if err := prepararTotais(&c); err != nil {
		return err
	}
	// Produtos e itens genéricos sugeridos pela IA nascem AQUI, na confirmação (aprovação
	// humana). Nome exato já existente vira vínculo, não registro novo.
	criados := map[string]int64{}
	gruposCriados := map[string]int64{}
	for i := range c.Itens {
		it := &c.Itens[i]
		nome := strings.TrimSpace(it.NovoProdutoNome)
		if it.ProdutoID != 0 || nome == "" {
			continue
		}
		if id, ok := criados[nome]; ok {
			it.ProdutoID = id
			continue
		}
		un := "un"
		if it.Unidade == "kg" || it.Unidade == "L" {
			un = it.Unidade
		}
		nomeGrupo := strings.TrimSpace(it.NovoGrupoNome)
		if it.GrupoID == 0 && nomeGrupo != "" {
			if gid, ok := gruposCriados[nomeGrupo]; ok {
				it.GrupoID = gid
			} else {
				unBase := it.Unidade
				if it.NovoPackSize > 0 {
					unBase = it.NovoPackUnit
				}
				gid, err := catalogo.GrupoPorNomeOuCriarCom(tx, nomeGrupo, it.CategoriaID, unBase, it.NovoEssencial)
				if err != nil {
					return err
				}
				it.GrupoID, gruposCriados[nomeGrupo] = gid, gid
			}
		}
		id, err := catalogo.ProdutoPorNomeOuCriarComDetalhesCom(tx, nome, it.CategoriaID, un, it.GrupoID, it.NovoPackSize, it.NovoPackUnit)
		if err != nil {
			return err
		}
		it.ProdutoID, criados[nome] = id, id
	}
	mercado, chave := anulaveis(c)
	_, err = tx.Exec(`UPDATE purchases SET store_id=?, purchased_at=?, total_cents=?, discount_cents=?,
		payment_method=?, access_key=?, notes=?, status='confirmed' WHERE id=?`,
		mercado, c.Data, c.TotalCentavos, c.DescontoCentavos, c.FormaPagamento, chave, c.Observacoes, c.ID)
	if err != nil {
		return erroChave(err)
	}
	if _, err := tx.Exec("DELETE FROM items WHERE purchase_id=?", c.ID); err != nil {
		return err
	}
	for _, i := range c.Itens {
		var cat, prod any
		if i.CategoriaID > 0 {
			cat = i.CategoriaID
		}
		if i.ProdutoID > 0 {
			prod = i.ProdutoID
		}
		// sugestao_ia volta a 0 e as propostas nascem como registros reais acima: o
		// usuário revisou e confirmou, não é mais sugestão.
		if _, err := tx.Exec(`INSERT INTO items
			(purchase_id, product_id, raw_name, quantity, unit, unit_price_cents, total_cents, category_id, sugestao_ia, novo_produto_nome,
			 novo_grupo_nome, novo_pack_size, novo_pack_unit, novo_essencial)
			VALUES (?,?,?,?,?,?,?,?,0,'','',0,'',1)`,
			c.ID, prod, i.NomeBruto, i.Quantidade, i.Unidade, i.PrecoUnitarioCentavos, i.TotalCentavos, cat); err != nil {
			return err
		}
	}
	// Aprendizado: cada correção vira alias para as próximas notas.
	for _, i := range c.Itens {
		if i.ProdutoID > 0 {
			if err := catalogo.AprenderAliasCom(tx, i.ProdutoID, i.NomeBruto, "manual"); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (s *Servico) Excluir(id int64) error {
	var caminho string
	err := s.C.QueryRow("SELECT COALESCE(receipt_image_path,'') FROM purchases WHERE id=?", id).Scan(&caminho)
	if err != nil {
		return err
	}
	if _, err := s.C.Exec("DELETE FROM purchases WHERE id=?", id); err != nil {
		return err
	}
	if caminho != "" {
		_ = os.Remove(caminho)
		_ = os.Remove(caminho + ".html") // sidecar legado de importações falhas antigas
	}
	return nil
}

func (s *Servico) ChaveJaExiste(chave string) (bool, error) {
	// Mesma normalização da gravação: "3126 1200 …" acha a chave salva só com dígitos.
	if k, err := normalizarChave(chave); err == nil {
		chave = k
	}
	chave = strings.TrimSpace(chave)
	if chave == "" {
		return false, nil
	}
	var n int
	err := s.C.QueryRow("SELECT COUNT(*) FROM purchases WHERE access_key=?", chave).Scan(&n)
	return n > 0, err
}

func (s *Servico) PendentesDeRevisao() (int, error) {
	var n int
	err := s.C.QueryRow("SELECT COUNT(*) FROM purchases WHERE status='review'").Scan(&n)
	return n, err
}
