// Package catalogo cuida de mercados, categorias, produtos e aliases. O dicionário de aliases
// é o coração do app: junta nomes crus de nota ("LEIT INT PIRAC 1L") no mesmo produto.
package catalogo

import (
	"database/sql"
	"fmt"
	"strings"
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
	EAN           string   `json:"ean"`
	Unidade       string   `json:"unidade"`
	Aliases       []string `json:"aliases"`
}

type Servico struct{ C *sql.DB }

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
	if c.ID > 0 {
		_, err := s.C.Exec("UPDATE categories SET name=?, color=?, icon=? WHERE id=?", c.Nome, c.Cor, c.Icone, c.ID)
		return c.ID, err
	}
	r, err := s.C.Exec("INSERT INTO categories (name, color, icon) VALUES (?,?,?)", c.Nome, c.Cor, c.Icone)
	if err != nil {
		return 0, err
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
	             COALESCE(p.ean,''), p.default_unit
	      FROM products p LEFT JOIN categories c ON c.id = p.category_id`
	args := []any{}
	if strings.TrimSpace(busca) != "" {
		q += " WHERE p.canonical_name LIKE ? OR p.ean LIKE ?"
		b := "%" + strings.TrimSpace(busca) + "%"
		args = append(args, b, b)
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
		if err := rows.Scan(&p.ID, &p.Nome, &p.CategoriaID, &p.CategoriaNome, &p.EAN, &p.Unidade); err != nil {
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

func (s *Servico) SalvarProduto(p Produto) (int64, error) {
	p.Nome = strings.TrimSpace(p.Nome)
	if p.Nome == "" {
		return 0, fmt.Errorf("o produto precisa de um nome")
	}
	if p.Unidade == "" {
		p.Unidade = "un"
	}
	var cat, ean any
	if p.CategoriaID > 0 {
		cat = p.CategoriaID
	}
	if strings.TrimSpace(p.EAN) != "" {
		ean = strings.TrimSpace(p.EAN)
	}
	var err error
	if p.ID > 0 {
		_, err = s.C.Exec("UPDATE products SET canonical_name=?, category_id=?, ean=?, default_unit=? WHERE id=?",
			p.Nome, cat, ean, p.Unidade, p.ID)
	} else {
		var r sql.Result
		r, err = s.C.Exec("INSERT INTO products (canonical_name, category_id, ean, default_unit) VALUES (?,?,?,?)",
			p.Nome, cat, ean, p.Unidade)
		if err == nil {
			p.ID, err = r.LastInsertId()
		}
	}
	if err != nil {
		return 0, err
	}
	if p.Aliases != nil {
		if _, err := s.C.Exec("DELETE FROM product_aliases WHERE product_id=?", p.ID); err != nil {
			return 0, err
		}
		for _, a := range p.Aliases {
			if err := s.AprenderAlias(p.ID, a, "manual"); err != nil {
				return 0, err
			}
		}
	}
	return p.ID, nil
}

func (s *Servico) ExcluirProduto(id int64) error {
	var emUso int
	if err := s.C.QueryRow("SELECT COUNT(*) FROM items WHERE product_id=?", id).Scan(&emUso); err != nil {
		return err
	}
	if emUso > 0 {
		return fmt.Errorf("este produto aparece em %d item(ns) de compra; não pode ser excluído", emUso)
	}
	_, err := s.C.Exec("DELETE FROM products WHERE id=?", id)
	return err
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
	a := Normalizar(nomeBruto)
	if a == "" || produtoID <= 0 {
		return nil
	}
	if origem == "" {
		origem = "manual"
	}
	_, err := s.C.Exec(`INSERT INTO product_aliases (alias, product_id, source) VALUES (?,?,?)
		ON CONFLICT(alias) DO UPDATE SET product_id=excluded.product_id, source=excluded.source`, a, produtoID, origem)
	return err
}

// ProdutoPorNomeOuCriar devolve o id do produto com esse nome canônico exato, criando-o se
// não existir. O upsert com RETURNING torna a corrida entre duas confirmações inofensiva:
// a segunda recebe o id da primeira em vez de criar duplicata (exige o índice único de 006).
func (s *Servico) ProdutoPorNomeOuCriar(nome string, categoriaID int64, unidade string) (int64, error) {
	nome = strings.TrimSpace(nome)
	if nome == "" {
		return 0, fmt.Errorf("o produto precisa de um nome")
	}
	if unidade == "" {
		unidade = "un"
	}
	var cat any
	if categoriaID > 0 {
		cat = categoriaID
	}
	var id int64
	err := s.C.QueryRow(`INSERT INTO products (canonical_name, category_id, default_unit) VALUES (?,?,?)
		ON CONFLICT(canonical_name) DO UPDATE SET canonical_name=excluded.canonical_name
		RETURNING id`, nome, cat, unidade).Scan(&id)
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