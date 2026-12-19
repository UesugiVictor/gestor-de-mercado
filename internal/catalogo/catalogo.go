// Package catalogo cuida de mercados, categorias, produtos e aliases. O dicionário de aliases
// é o coração do app: junta nomes crus de nota ("LEIT INT PIRAC 1L") no mesmo produto.
package catalogo

import (
	"database/sql"
	"fmt"
	"strings"

	"gestor/internal/unidades"
)

type Categoria struct {
	ID    int64  `json:"id"`
	Nome  string `json:"nome"`
	Cor   string `json:"cor"`
	Icone string `json:"icone"`
}

type Mercado struct {
	ID      int64  `json:"id"`
	Nome    string `json:"nome"`
	CNPJ    string `json:"cnpj"`
	Apelido string `json:"apelido"`
}

type Produto struct {
	ID            int64    `json:"id"`
	Nome          string   `json:"nome"`
	CategoriaID   int64    `json:"categoria_id"`
	CategoriaNome string   `json:"categoria_nome"`
	GrupoID       int64    `json:"grupo_id"`
	GrupoNome     string   `json:"grupo_nome"`
	Essencial     bool     `json:"essencial"`
	EAN           string   `json:"ean"`
	Unidade       string   `json:"unidade"`
	PackSize      float64  `json:"pack_size"`
	PackUnit      string   `json:"pack_unit"`
	Aliases       []string `json:"aliases"`
}

// GrupoItem é o item genérico (família): "Leite Integral", "Café Torrado" — sem marca
// nem tamanho. Os SKUs (products) apontam para ele; essencial marca o básico da casa.
type GrupoItem struct {
	ID            int64  `json:"id"`
	Nome          string `json:"nome"`
	CategoriaID   int64  `json:"categoria_id"`
	CategoriaNome string `json:"categoria_nome"`
	Cor           string `json:"cor"`
	UnidadeBase   string `json:"unidade_base"` // un | kg | L
	Essencial     bool   `json:"essencial"`
	NumProdutos   int    `json:"num_produtos"`
}

type Servico struct{ C *sql.DB }

// Executor é o que *sql.DB e *sql.Tx têm em comum. Existe por causa da conexão única
// (MaxOpenConns(1)): com uma tx aberta, usar o *sql.DB espera a conexão que a própria tx
// segura e trava. Quem está numa tx passa a tx; os métodos do Servico passam s.C.
type Executor interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

var (
	_ Executor = (*sql.DB)(nil)
	_ Executor = (*sql.Tx)(nil)
)

// violouUnica reconhece a violação de UNIQUE de uma coluna ("tabela.coluna") para trocar a
// mensagem crua do SQLite por uma que o usuário entenda.
func violouUnica(err error, coluna string) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: "+coluna)
}

// normalizarEAN tira separadores e valida o tamanho (EAN-8 a GTIN-14). Vazio = sem EAN.
func normalizarEAN(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	d := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	if len(d) < 8 || len(d) > 14 {
		return "", fmt.Errorf("o EAN precisa ter de 8 a 14 dígitos (veio %q)", s)
	}
	return d, nil
}

// Normalizar prepara o nome cru da nota para virar alias: maiúsculas, espaços colapsados.
func Normalizar(s string) string {
	return strings.Join(strings.Fields(strings.ToUpper(s)), " ")
}

func (s *Servico) ListarCategorias() ([]Categoria, error) {
	rows, err := s.C.Query("SELECT id, name, color, COALESCE(icon,'') FROM categories ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []Categoria{}
	for rows.Next() {
		var c Categoria
		if err := rows.Scan(&c.ID, &c.Nome, &c.Cor, &c.Icone); err != nil {
			return nil, err
		}
		lista = append(lista, c)
	}
	return lista, rows.Err()
}

func (s *Servico) SalvarCategoria(c Categoria) (int64, error) {
	c.Nome = strings.TrimSpace(c.Nome)
	if c.Nome == "" {
		return 0, fmt.Errorf("a categoria precisa de um nome")
	}
	if c.Cor == "" {
		c.Cor = "#64748b"
	}
	duplicada := func(err error) error {
		if violouUnica(err, "categories.name") {
			return fmt.Errorf("já existe uma categoria com o nome %q", c.Nome)
		}
		return err
	}
	if c.ID > 0 {
		_, err := s.C.Exec("UPDATE categories SET name=?, color=?, icon=? WHERE id=?", c.Nome, c.Cor, c.Icone, c.ID)
		return c.ID, duplicada(err)
	}
	r, err := s.C.Exec("INSERT INTO categories (name, color, icon) VALUES (?,?,?)", c.Nome, c.Cor, c.Icone)
	if err != nil {
		return 0, duplicada(err)
	}
	return r.LastInsertId()
}

func (s *Servico) ExcluirCategoria(id int64) error {
	var emUso int
	if err := s.C.QueryRow("SELECT COUNT(*) FROM products WHERE category_id=?", id).Scan(&emUso); err != nil {
		return err
	}
	if emUso > 0 {
		return fmt.Errorf("esta categoria tem %d produto(s); mova-os antes de excluir", emUso)
	}
	var emItens int
	if err := s.C.QueryRow("SELECT COUNT(*) FROM items WHERE category_id=?", id).Scan(&emItens); err != nil {
		return err
	}
	if emItens > 0 {
		return fmt.Errorf("esta categoria está em %d item(ns) de compra; reclassifique-os antes de excluir", emItens)
	}
	var emGrupos int
	if err := s.C.QueryRow("SELECT COUNT(*) FROM item_groups WHERE category_id=?", id).Scan(&emGrupos); err != nil {
		return err
	}
	if emGrupos > 0 {
		return fmt.Errorf("esta categoria tem %d item(ns) genérico(s); mova-os antes de excluir", emGrupos)
	}
	_, err := s.C.Exec("DELETE FROM categories WHERE id=?", id)
	return err
}

func (s *Servico) ListarMercados() ([]Mercado, error) {
	rows, err := s.C.Query("SELECT id, name, COALESCE(cnpj,''), COALESCE(nickname,'') FROM stores ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []Mercado{}
	for rows.Next() {
		var m Mercado
		if err := rows.Scan(&m.ID, &m.Nome, &m.CNPJ, &m.Apelido); err != nil {
			return nil, err
		}
		lista = append(lista, m)
	}
	return lista, rows.Err()
}

func (s *Servico) SalvarMercado(m Mercado) (int64, error) {
	m.Nome = strings.TrimSpace(m.Nome)
	if m.Nome == "" {
		return 0, fmt.Errorf("o mercado precisa de um nome")
	}
	var cnpj any
	if strings.TrimSpace(m.CNPJ) != "" {
		cnpj = strings.TrimSpace(m.CNPJ)
	}
	if m.ID > 0 {
		_, err := s.C.Exec("UPDATE stores SET name=?, cnpj=?, nickname=? WHERE id=?", m.Nome, cnpj, m.Apelido, m.ID)
		return m.ID, err
	}
	r, err := s.C.Exec("INSERT INTO stores (name, cnpj, nickname) VALUES (?,?,?)", m.Nome, cnpj, m.Apelido)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// MercadoPorNome acha (ou cria) o mercado pelo nome como veio na nota.
func (s *Servico) MercadoPorNome(nome string) (int64, error) {
	nome = strings.TrimSpace(nome)
	if nome == "" {
		return 0, nil
	}
	var id int64
	err := s.C.QueryRow("SELECT id FROM stores WHERE name=? COLLATE NOCASE", nome).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	return s.SalvarMercado(Mercado{Nome: nome})
}

// MercadoPorCNPJ acha o mercado pelo CNPJ (só dígitos), ou 0 se desconhecido.
func (s *Servico) MercadoPorCNPJ(cnpj string) (int64, error) {
	var id int64
	err := s.C.QueryRow("SELECT id FROM stores WHERE cnpj=?", cnpj).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return id, err
}

// MercadoPorNota prefere o CNPJ (estável entre grafias de nome) e completa o CNPJ de
// mercado já conhecido pelo nome quando a nota o traz.
func (s *Servico) MercadoPorNota(nome, cnpj string) (int64, error) {
	if cnpj != "" {
		if id, err := s.MercadoPorCNPJ(cnpj); err == nil && id > 0 {
			return id, nil
		}
	}
	id, err := s.MercadoPorNome(nome)
	if err != nil || id == 0 || cnpj == "" {
		return id, err
	}
	_, _ = s.C.Exec("UPDATE stores SET cnpj=? WHERE id=? AND cnpj IS NULL", cnpj, id)
	return id, nil
}

func (s *Servico) ListarProdutos(busca string) ([]Produto, error) {
	q := `SELECT p.id, p.canonical_name, COALESCE(p.category_id,0), COALESCE(c.name,''),
	             COALESCE(p.ean,''), p.default_unit, COALESCE(p.group_id,0), COALESCE(g.name,''),
	             COALESCE(g.essential,1), p.pack_size, p.pack_unit
	      FROM products p LEFT JOIN categories c ON c.id = p.category_id
	      LEFT JOIN item_groups g ON g.id = p.group_id`
	args := []any{}
	if strings.TrimSpace(busca) != "" {
		q += " WHERE p.canonical_name LIKE ? OR p.ean LIKE ? OR g.name LIKE ?"
		b := "%" + strings.TrimSpace(busca) + "%"
		args = append(args, b, b, b)
	}
	q += " ORDER BY p.canonical_name LIMIT 500"
	rows, err := s.C.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []Produto{}
	for rows.Next() {
		var p Produto
		if err := rows.Scan(&p.ID, &p.Nome, &p.CategoriaID, &p.CategoriaNome, &p.EAN, &p.Unidade,
			&p.GrupoID, &p.GrupoNome, &p.Essencial, &p.PackSize, &p.PackUnit); err != nil {
			return nil, err
		}
		lista = append(lista, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range lista {
		aliases, err := s.ListarAliases(lista[i].ID)
		if err != nil {
			return nil, err
		}
		lista[i].Aliases = aliases
	}
	return lista, nil
}

// normalizarPack valida o conteúdo da embalagem: tamanho ≥ 0 e unidade canônica do
// vocabulário de embalagem (un|kg|g|L|ml). Tamanho 0 = não informado → unidade vazia.
func normalizarPack(tamanho float64, unidade string) (float64, string, error) {
	if tamanho < 0 {
		return 0, "", fmt.Errorf("o conteúdo da embalagem não pode ser negativo")
	}
	if tamanho == 0 {
		return 0, "", nil
	}
	u := unidades.Normalizar(unidade)
	switch u {
	case "un", "kg", "g", "L", "ml":
		return tamanho, u, nil
	}
	return 0, "", fmt.Errorf("unidade de embalagem inválida: %q (use un, kg, g, L ou ml)", unidade)
}

// SalvarProduto grava o produto e, se Aliases != nil, substitui a lista de aliases. Tudo
// numa tx: antes, uma falha no meio da troca deixava o produto sem os aliases antigos.
func (s *Servico) SalvarProduto(p Produto) (int64, error) {
	p.Nome = strings.TrimSpace(p.Nome)
	if p.Nome == "" {
		return 0, fmt.Errorf("o produto precisa de um nome")
	}
	p.Unidade = unidades.Normalizar(p.Unidade)
	var err error
	p.PackSize, p.PackUnit, err = normalizarPack(p.PackSize, p.PackUnit)
	if err != nil {
		return 0, err
	}
	codigo, err := normalizarEAN(p.EAN)
	if err != nil {
		return 0, err
	}
	var cat, ean, grupo any
	if p.CategoriaID > 0 {
		cat = p.CategoriaID
	}
	if codigo != "" {
		ean = codigo
	}
	if p.GrupoID > 0 {
		grupo = p.GrupoID
	}
	tx, err := s.C.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if p.ID > 0 {
		_, err = tx.Exec("UPDATE products SET canonical_name=?, category_id=?, ean=?, default_unit=?, group_id=?, pack_size=?, pack_unit=? WHERE id=?",
			p.Nome, cat, ean, p.Unidade, grupo, p.PackSize, p.PackUnit, p.ID)
	} else {
		var r sql.Result
		r, err = tx.Exec("INSERT INTO products (canonical_name, category_id, ean, default_unit, group_id, pack_size, pack_unit) VALUES (?,?,?,?,?,?,?)",
			p.Nome, cat, ean, p.Unidade, grupo, p.PackSize, p.PackUnit)
		if err == nil {
			p.ID, err = r.LastInsertId()
		}
	}
	switch {
	case violouUnica(err, "products.canonical_name"):
		return 0, fmt.Errorf("já existe um produto com o nome %q", p.Nome)
	case violouUnica(err, "products.ean"):
		return 0, fmt.Errorf("o EAN %s já pertence a outro produto", codigo)
	case err != nil:
		return 0, err
	}
	if p.Aliases != nil {
		if _, err := tx.Exec("DELETE FROM product_aliases WHERE product_id=?", p.ID); err != nil {
			return 0, err
		}
		for _, a := range p.Aliases {
			if err := AprenderAliasCom(tx, p.ID, a, "manual"); err != nil {
				return 0, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return p.ID, nil
}

// ExcluirProduto apaga o produto que não está em nenhuma compra. A lista de compras não tem
// ON DELETE: o vínculo vira NULL na mesma tx (o item da lista fica pelo nome), senão a FK
// barraria a exclusão. Aliases caem por cascata.
func (s *Servico) ExcluirProduto(id int64) error {
	tx, err := s.C.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var emUso int
	if err := tx.QueryRow("SELECT COUNT(*) FROM items WHERE product_id=?", id).Scan(&emUso); err != nil {
		return err
	}
	if emUso > 0 {
		return fmt.Errorf("este produto aparece em %d item(ns) de compra; não pode ser excluído", emUso)
	}
	if _, err := tx.Exec("UPDATE shopping_list_items SET product_id=NULL WHERE product_id=?", id); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM products WHERE id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}

// MesclarProdutos move itens de compras, itens da lista e aliases da origem para o
// destino e apaga a origem — tudo numa tx. O nome canônico antigo vira alias do destino
// (as próximas notas com aquele nome caem direto no produto certo). O EAN da origem só
// é copiado se o destino não tinha; a limpeza prévia na origem evita o conflito de
// UNIQUE no ean durante a transferência.
func (s *Servico) MesclarProdutos(origemID, destinoID int64) error {
	if origemID <= 0 || destinoID <= 0 || origemID == destinoID {
		return fmt.Errorf("escolha dois produtos diferentes para mesclar")
	}
	tx, err := s.C.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var origemNome string
	var origemEAN, destinoEAN sql.NullString
	var origemGrupo, destinoGrupo sql.NullInt64
	var origemPack, destinoPack float64
	var origemPackUnit string
	if err := tx.QueryRow("SELECT canonical_name, ean, group_id, pack_size, pack_unit FROM products WHERE id=?", origemID).
		Scan(&origemNome, &origemEAN, &origemGrupo, &origemPack, &origemPackUnit); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("o produto de origem não existe")
		}
		return err
	}
	if err := tx.QueryRow("SELECT ean, group_id, pack_size FROM products WHERE id=?", destinoID).
		Scan(&destinoEAN, &destinoGrupo, &destinoPack); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("o produto de destino não existe")
		}
		return err
	}
	moverEAN := origemEAN.Valid && !destinoEAN.Valid
	if moverEAN {
		if _, err := tx.Exec("UPDATE products SET ean=NULL WHERE id=?", origemID); err != nil {
			return err
		}
	}
	// Grupo e embalagem só completam o destino quando ele não os tinha: edições
	// manuais prévias do sobrevivente nunca são sobrescritas pela mesclagem.
	if origemGrupo.Valid && !destinoGrupo.Valid {
		if _, err := tx.Exec("UPDATE products SET group_id=? WHERE id=?", origemGrupo.Int64, destinoID); err != nil {
			return err
		}
	}
	if origemPack > 0 && destinoPack == 0 {
		if _, err := tx.Exec("UPDATE products SET pack_size=?, pack_unit=? WHERE id=?", origemPack, origemPackUnit, destinoID); err != nil {
			return err
		}
	}
	for _, q := range []string{
		"UPDATE items SET product_id=? WHERE product_id=?",
		"UPDATE shopping_list_items SET product_id=? WHERE product_id=?",
		"UPDATE product_aliases SET product_id=? WHERE product_id=?",
	} {
		if _, err := tx.Exec(q, destinoID, origemID); err != nil {
			return err
		}
	}
	if err := AprenderAliasCom(tx, destinoID, origemNome, "manual"); err != nil {
		return err
	}
	if moverEAN {
		if _, err := tx.Exec("UPDATE products SET ean=? WHERE id=?", origemEAN.String, destinoID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("DELETE FROM products WHERE id=?", origemID); err != nil {
		return err
	}
	return tx.Commit()
}

// MesclarMercados move as compras da origem para o destino e apaga a origem. O CNPJ da
// origem só é copiado se o destino não tinha (mesma regra do EAN nos produtos).
func (s *Servico) MesclarMercados(origemID, destinoID int64) error {
	if origemID <= 0 || destinoID <= 0 || origemID == destinoID {
		return fmt.Errorf("escolha dois mercados diferentes para mesclar")
	}
	tx, err := s.C.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var origemCNPJ, destinoCNPJ sql.NullString
	if err := tx.QueryRow("SELECT cnpj FROM stores WHERE id=?", origemID).Scan(&origemCNPJ); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("o mercado de origem não existe")
		}
		return err
	}
	if err := tx.QueryRow("SELECT cnpj FROM stores WHERE id=?", destinoID).Scan(&destinoCNPJ); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("o mercado de destino não existe")
		}
		return err
	}
	moverCNPJ := origemCNPJ.Valid && !destinoCNPJ.Valid
	if moverCNPJ {
		if _, err := tx.Exec("UPDATE stores SET cnpj=NULL WHERE id=?", origemID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("UPDATE purchases SET store_id=? WHERE store_id=?", destinoID, origemID); err != nil {
		return err
	}
	if moverCNPJ {
		if _, err := tx.Exec("UPDATE stores SET cnpj=? WHERE id=?", origemCNPJ.String, destinoID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("DELETE FROM stores WHERE id=?", origemID); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- Itens genéricos (famílias) ----

// unidadeBaseDe reduz qualquer unidade à base de comparação do grupo: kg, L ou un.
func unidadeBaseDe(u string) string {
	b, _ := unidades.Base(unidades.Normalizar(u))
	if b != "kg" && b != "L" {
		return "un"
	}
	return b
}

func (s *Servico) ListarGrupos(busca string) ([]GrupoItem, error) {
	q := `SELECT g.id, g.name, COALESCE(g.category_id,0), COALESCE(c.name,''), COALESCE(c.color,''),
	             g.base_unit, g.essential, COUNT(p.id)
	      FROM item_groups g
	      LEFT JOIN categories c ON c.id = g.category_id
	      LEFT JOIN products p ON p.group_id = g.id`
	args := []any{}
	if strings.TrimSpace(busca) != "" {
		q += " WHERE g.name LIKE ?"
		args = append(args, "%"+strings.TrimSpace(busca)+"%")
	}
	q += " GROUP BY g.id ORDER BY g.name"
	rows, err := s.C.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []GrupoItem{}
	for rows.Next() {
		var g GrupoItem
		if err := rows.Scan(&g.ID, &g.Nome, &g.CategoriaID, &g.CategoriaNome, &g.Cor,
			&g.UnidadeBase, &g.Essencial, &g.NumProdutos); err != nil {
			return nil, err
		}
		lista = append(lista, g)
	}
	return lista, rows.Err()
}

func (s *Servico) SalvarGrupo(g GrupoItem) (int64, error) {
	g.Nome = strings.TrimSpace(g.Nome)
	if g.Nome == "" {
		return 0, fmt.Errorf("o item genérico precisa de um nome")
	}
	g.UnidadeBase = unidadeBaseDe(g.UnidadeBase)
	var cat any
	if g.CategoriaID > 0 {
		cat = g.CategoriaID
	}
	duplicado := func(err error) error {
		if violouUnica(err, "item_groups.name") {
			return fmt.Errorf("já existe um item genérico com o nome %q", g.Nome)
		}
		return err
	}
	if g.ID > 0 {
		_, err := s.C.Exec("UPDATE item_groups SET name=?, category_id=?, base_unit=?, essential=? WHERE id=?",
			g.Nome, cat, g.UnidadeBase, g.Essencial, g.ID)
		return g.ID, duplicado(err)
	}
	r, err := s.C.Exec("INSERT INTO item_groups (name, category_id, base_unit, essential) VALUES (?,?,?,?)",
		g.Nome, cat, g.UnidadeBase, g.Essencial)
	if err != nil {
		return 0, duplicado(err)
	}
	return r.LastInsertId()
}

func (s *Servico) ExcluirGrupo(id int64) error {
	var emUso int
	if err := s.C.QueryRow("SELECT COUNT(*) FROM products WHERE group_id=?", id).Scan(&emUso); err != nil {
		return err
	}
	if emUso > 0 {
		return fmt.Errorf("este item genérico tem %d produto(s)/marca(s); mescle-o ou desvincule-os antes de excluir", emUso)
	}
	_, err := s.C.Exec("DELETE FROM item_groups WHERE id=?", id)
	return err
}

// MesclarGrupos move os SKUs da origem para o destino e apaga a origem (numa tx).
func (s *Servico) MesclarGrupos(origemID, destinoID int64) error {
	if origemID <= 0 || destinoID <= 0 || origemID == destinoID {
		return fmt.Errorf("escolha dois itens genéricos diferentes para mesclar")
	}
	tx, err := s.C.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range []int64{origemID, destinoID} {
		var n int
		if err := tx.QueryRow("SELECT COUNT(*) FROM item_groups WHERE id=?", id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("item genérico %d não existe", id)
		}
	}
	if _, err := tx.Exec("UPDATE products SET group_id=? WHERE group_id=?", destinoID, origemID); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM item_groups WHERE id=?", origemID); err != nil {
		return err
	}
	return tx.Commit()
}

// GrupoPorNomeOuCriarCom acha (ou cria) o item genérico pelo nome exato, dentro da tx da
// confirmação. Idempotente: se já existe, devolve o id sem sobrescrever categoria/base/
// essencial editados pelo usuário.
func GrupoPorNomeOuCriarCom(ex Executor, nome string, categoriaID int64, unidadeBase string, essencial bool) (int64, error) {
	nome = strings.TrimSpace(nome)
	if nome == "" {
		return 0, fmt.Errorf("o item genérico precisa de um nome")
	}
	var cat any
	if categoriaID > 0 {
		cat = categoriaID
	}
	var id int64
	err := ex.QueryRow(`INSERT INTO item_groups (name, category_id, base_unit, essential) VALUES (?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET name=excluded.name
		RETURNING id`, nome, cat, unidadeBaseDe(unidadeBase), essencial).Scan(&id)
	return id, err
}

// ListarProdutosParaIA devolve os produtos mais relevantes para a classificação:
// frequência de compra nos últimos 180 dias + última compra DESC (desempate por id DESC).
// Substitui o corte alfabético: os produtos que o usuário realmente compra vão à IA.
func (s *Servico) ListarProdutosParaIA(limite int) ([]Produto, error) {
	rows, err := s.C.Query(`SELECT p.id, p.canonical_name, COALESCE(p.group_id, 0), COALESCE(g.name, ''), p.pack_size, p.pack_unit
		FROM products p
		LEFT JOIN item_groups g ON g.id = p.group_id
		LEFT JOIN items i ON i.product_id = p.id
		LEFT JOIN purchases pu ON pu.id = i.purchase_id AND pu.status = 'confirmed'
		  AND pu.purchased_at >= date('now', '-180 days')
		GROUP BY p.id
		ORDER BY COUNT(pu.id) DESC, MAX(pu.purchased_at) DESC, p.id DESC
		LIMIT ?`, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []Produto{}
	for rows.Next() {
		var p Produto
		if err := rows.Scan(&p.ID, &p.Nome, &p.GrupoID, &p.GrupoNome, &p.PackSize, &p.PackUnit); err != nil {
			return nil, err
		}
		lista = append(lista, p)
	}
	return lista, rows.Err()
}

func (s *Servico) ListarAliases(produtoID int64) ([]string, error) {
	rows, err := s.C.Query("SELECT alias FROM product_aliases WHERE product_id=? ORDER BY alias", produtoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []string{}
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		lista = append(lista, a)
	}
	return lista, rows.Err()
}

// AprenderAlias associa o nome cru (normalizado) ao produto. É o aprendizado do app:
// cada correção na revisão vale para todas as próximas notas. Se o alias já apontava
// para outro produto, a correção mais recente vence (reaponta): só chega aqui ação
// humana — revisão confirmada ou edição do catálogo.
func (s *Servico) AprenderAlias(produtoID int64, nomeBruto, origem string) error {
	return AprenderAliasCom(s.C, produtoID, nomeBruto, origem)
}

// AprenderAliasCom é o AprenderAlias para quem já está numa tx (ex.: confirmação da compra).
func AprenderAliasCom(ex Executor, produtoID int64, nomeBruto, origem string) error {
	a := Normalizar(nomeBruto)
	if a == "" || produtoID <= 0 {
		return nil
	}
	if origem == "" {
		origem = "manual"
	}
	_, err := ex.Exec(`INSERT INTO product_aliases (alias, product_id, source) VALUES (?,?,?)
		ON CONFLICT(alias) DO UPDATE SET product_id=excluded.product_id, source=excluded.source`, a, produtoID, origem)
	return err
}

// ProdutoPorNomeOuCriar devolve o id do produto com esse nome canônico exato, criando-o se
// não existir. O upsert com RETURNING torna a corrida entre duas confirmações inofensiva:
// a segunda recebe o id da primeira em vez de criar duplicata (exige o índice único de 006).
func (s *Servico) ProdutoPorNomeOuCriar(nome string, categoriaID int64, unidade string) (int64, error) {
	return ProdutoPorNomeOuCriarCom(s.C, nome, categoriaID, unidade)
}

// ProdutoPorNomeOuCriarCom é o ProdutoPorNomeOuCriar para quem já está numa tx: o produto
// só existe se a tx confirmar (sem órfãos quando a confirmação da compra falha).
func ProdutoPorNomeOuCriarCom(ex Executor, nome string, categoriaID int64, unidade string) (int64, error) {
	return ProdutoPorNomeOuCriarComDetalhesCom(ex, nome, categoriaID, unidade, 0, 0, "")
}

// ProdutoPorNomeOuCriarComDetalhesCom é a variante com grupo e embalagem. No conflito
// (produto já existe pelo nome exato), só COMPLETA o que falta: group_id se estava NULL,
// pack_size/pack_unit se pack_size era 0 — edições manuais prévias ficam intactas.
func ProdutoPorNomeOuCriarComDetalhesCom(ex Executor, nome string, categoriaID int64, unidade string, grupoID int64, packSize float64, packUnit string) (int64, error) {
	nome = strings.TrimSpace(nome)
	if nome == "" {
		return 0, fmt.Errorf("o produto precisa de um nome")
	}
	unidade = unidades.Normalizar(unidade)
	packSize, packUnit, err := normalizarPack(packSize, packUnit)
	if err != nil {
		return 0, err
	}
	var cat, grupo any
	if categoriaID > 0 {
		cat = categoriaID
	}
	if grupoID > 0 {
		grupo = grupoID
	}
	var id int64
	err = ex.QueryRow(`INSERT INTO products (canonical_name, category_id, default_unit, group_id, pack_size, pack_unit) VALUES (?,?,?,?,?,?)
		ON CONFLICT(canonical_name) DO UPDATE SET canonical_name=excluded.canonical_name,
		  group_id=COALESCE(products.group_id, excluded.group_id),
		  pack_size=CASE WHEN products.pack_size=0 THEN excluded.pack_size ELSE products.pack_size END,
		  pack_unit=CASE WHEN products.pack_size=0 THEN excluded.pack_unit ELSE products.pack_unit END
		RETURNING id`, nome, cat, unidade, grupo, packSize, packUnit).Scan(&id)
	return id, err
}

// ProdutoPorAlias devolve o produto do nome cru, ou 0 se desconhecido.
func (s *Servico) ProdutoPorAlias(nomeBruto string) (int64, error) {
	var id int64
	err := s.C.QueryRow("SELECT product_id FROM product_aliases WHERE alias=?", Normalizar(nomeBruto)).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return id, err
}

func (s *Servico) ProdutoPorEAN(ean string) (int64, error) {
	ean = strings.TrimSpace(ean)
	if ean == "" {
		return 0, nil
	}
	var id int64
	err := s.C.QueryRow("SELECT id FROM products WHERE ean=?", ean).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return id, err
}
