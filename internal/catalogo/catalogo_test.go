package catalogo

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gestor/internal/banco"
)

func montar(t *testing.T) *Servico {
	t.Helper()
	d, err := banco.Abrir(filepath.Join(t.TempDir(), "dados.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Fechar() })
	return &Servico{C: d.C}
}

func TestSalvarProdutoMoveAliasDeOutroProduto(t *testing.T) {
	s := montar(t)
	a, err := s.SalvarProduto(Produto{Nome: "Produto A", Aliases: []string{"ITEM X"}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.SalvarProduto(Produto{Nome: "Produto B", Aliases: []string{"ITEM X"}})
	if err != nil {
		t.Fatal(err)
	}
	pid, err := s.ProdutoPorAlias("item x")
	if err != nil || pid != b {
		t.Fatalf("alias não moveu: aponta para %d, esperava B (%d); err=%v", pid, b, err)
	}
	aliasesA, err := s.ListarAliases(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(aliasesA) != 0 {
		t.Fatalf("produto A ficou com alias que era dele: %v", aliasesA)
	}
}

func TestMercadoPorNotaPrefereCNPJ(t *testing.T) {
	s := montar(t)
	id, err := s.SalvarMercado(Mercado{Nome: "BH", CNPJ: "04641376047604"})
	if err != nil {
		t.Fatal(err)
	}
	// Grafia diferente do nome, mesmo CNPJ: mesmo mercado, sem duplicata.
	got, err := s.MercadoPorNota("SUPERMERCADOS BH COM. DE ALIMENTOS S.A", "04641376047604")
	if err != nil || got != id {
		t.Fatalf("CNPJ não deduplicou: %d != %d (%v)", got, id, err)
	}
	// Mercado conhecido só pelo nome ganha o CNPJ quando a nota o traz.
	sem, err := s.SalvarMercado(Mercado{Nome: "Mercado da Esquina"})
	if err != nil {
		t.Fatal(err)
	}
	got2, err := s.MercadoPorNota("Mercado da Esquina", "12345678000199")
	if err != nil || got2 != sem {
		t.Fatalf("mercado por nome mudou: %d != %d (%v)", got2, sem, err)
	}
	var cnpj string
	if err := s.C.QueryRow("SELECT COALESCE(cnpj,'') FROM stores WHERE id=?", sem).Scan(&cnpj); err != nil || cnpj != "12345678000199" {
		t.Fatalf("CNPJ não completado: %q (%v)", cnpj, err)
	}
}

func contar(t *testing.T, s *Servico, q string, args ...any) int {
	t.Helper()
	var n int
	if err := s.C.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSalvarProdutoValidaEErrosAmigaveis(t *testing.T) {
	s := montar(t)
	if _, err := s.SalvarProduto(Produto{Nome: "Arroz", EAN: "7891234567890"}); err != nil {
		t.Fatal(err)
	}
	casos := []struct {
		nome string
		p    Produto
		erro string // "" = sem erro
	}{
		{"nome duplicado", Produto{Nome: "Arroz"}, `já existe um produto com o nome "Arroz"`},
		{"EAN duplicado (com separadores)", Produto{Nome: "Feijão", EAN: " 789-1234.567890 "}, "o EAN 7891234567890 já pertence a outro produto"},
		{"EAN curto", Produto{Nome: "Feijão", EAN: "1234567"}, "8 a 14 dígitos"},
		{"EAN longo", Produto{Nome: "Feijão", EAN: "123456789012345"}, "8 a 14 dígitos"},
		{"EAN sem dígitos", Produto{Nome: "Feijão", EAN: "abc"}, "8 a 14 dígitos"},
		{"EAN-8 válido", Produto{Nome: "Bala", EAN: "1234 5670"}, ""},
		{"sem EAN", Produto{Nome: "Sal", EAN: "  "}, ""},
	}
	for _, tc := range casos {
		_, err := s.SalvarProduto(tc.p)
		switch {
		case tc.erro == "" && err != nil:
			t.Errorf("%s: erro inesperado %v", tc.nome, err)
		case tc.erro != "" && (err == nil || !strings.Contains(err.Error(), tc.erro)):
			t.Errorf("%s: erro = %v, esperava conter %q", tc.nome, err, tc.erro)
		}
	}
	var ean string
	if err := s.C.QueryRow("SELECT ean FROM products WHERE canonical_name='Bala'").Scan(&ean); err != nil || ean != "12345670" {
		t.Fatalf("EAN não normalizado: %q (%v)", ean, err)
	}
	if n := contar(t, s, "SELECT COUNT(*) FROM products WHERE canonical_name='Sal' AND ean IS NULL"); n != 1 {
		t.Fatal("EAN vazio deveria virar NULL")
	}
	// Renomear para nome de outro produto também dá a mensagem amigável.
	sal, err := s.ProdutoPorNomeOuCriar("Sal", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SalvarProduto(Produto{ID: sal, Nome: "Arroz"}); err == nil || !strings.Contains(err.Error(), "já existe um produto") {
		t.Fatalf("UPDATE duplicado: %v", err)
	}
}

// Troca de aliases é tudo ou nada: falha no meio não deixa o produto sem os aliases antigos.
func TestSalvarProdutoAliasesAtomicos(t *testing.T) {
	s := montar(t)
	if _, err := s.C.Exec(`CREATE TRIGGER falha_alias BEFORE INSERT ON product_aliases
		WHEN NEW.alias = 'BOOM' BEGIN SELECT RAISE(ABORT, 'falha forçada'); END`); err != nil {
		t.Fatal(err)
	}
	a, err := s.SalvarProduto(Produto{Nome: "Produto A", Aliases: []string{"X1", "X2"}})
	if err != nil {
		t.Fatal(err)
	}
	casos := []struct {
		nome string
		p    Produto
	}{
		{"edição", Produto{ID: a, Nome: "Produto A renomeado", Aliases: []string{"Y1", "boom"}}},
		{"produto novo", Produto{Nome: "Produto Novo", Aliases: []string{"Z1", "BOOM"}}},
	}
	for _, tc := range casos {
		if _, err := s.SalvarProduto(tc.p); err == nil {
			t.Fatalf("%s: deveria falhar", tc.nome)
		}
	}
	aliases, err := s.ListarAliases(a)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(aliases, ",") != "X1,X2" {
		t.Fatalf("aliases antigos perdidos: %v", aliases)
	}
	if n := contar(t, s, "SELECT COUNT(*) FROM products WHERE canonical_name IN ('Produto A renomeado','Produto Novo')"); n != 0 {
		t.Fatalf("gravação parcial do produto: %d", n)
	}
	if n := contar(t, s, "SELECT COUNT(*) FROM product_aliases WHERE alias IN ('Y1','Z1')"); n != 0 {
		t.Fatalf("alias novo gravado pela metade: %d", n)
	}
}

func TestSalvarCategoriaDuplicada(t *testing.T) {
	s := montar(t)
	casos := []struct {
		nome string
		c    Categoria
	}{
		{"nova com nome da seed", Categoria{Nome: "Hortifruti"}},
		{"renomear para nome existente", Categoria{ID: 2, Nome: " Hortifruti "}},
	}
	for _, tc := range casos {
		_, err := s.SalvarCategoria(tc.c)
		if err == nil || err.Error() != `já existe uma categoria com o nome "Hortifruti"` {
			t.Errorf("%s: erro = %v", tc.nome, err)
		}
	}
}

func TestExcluirProduto(t *testing.T) {
	s := montar(t)
	livre, err := s.SalvarProduto(Produto{Nome: "Na lista", Aliases: []string{"NA LISTA"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.C.Exec("INSERT INTO shopping_list_items (product_id, name) VALUES (?, 'na lista')", livre); err != nil {
		t.Fatal(err)
	}
	usado, err := s.SalvarProduto(Produto{Nome: "Comprado"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.C.Exec("INSERT INTO purchases (purchased_at, total_cents, source) VALUES ('2026-12-10T10:00', 100, 'manual')")
	if err != nil {
		t.Fatal(err)
	}
	compra, _ := r.LastInsertId()
	if _, err := s.C.Exec(`INSERT INTO items (purchase_id, product_id, raw_name, unit_price_cents, total_cents)
		VALUES (?, ?, 'X', 100, 100)`, compra, usado); err != nil {
		t.Fatal(err)
	}

	if err := s.ExcluirProduto(usado); err == nil || !strings.Contains(err.Error(), "aparece em 1 item(ns)") {
		t.Fatalf("produto em compra: erro = %v", err)
	}
	// Na lista de compras não bloqueia: o vínculo vira NULL e o item fica pelo nome.
	if err := s.ExcluirProduto(livre); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, s, "SELECT COUNT(*) FROM shopping_list_items WHERE product_id IS NULL AND name='na lista'"); n != 1 {
		t.Fatal("item da lista não foi desvinculado")
	}
	if n := contar(t, s, "SELECT COUNT(*) FROM product_aliases WHERE product_id=?", livre); n != 0 {
		t.Fatalf("aliases do produto excluído ficaram: %d", n)
	}
}

func compraComItem(t *testing.T, s *Servico, produtoID int64) int64 {
	t.Helper()
	r, err := s.C.Exec("INSERT INTO purchases (purchased_at, total_cents, source) VALUES ('2026-12-10T10:00', 100, 'manual')")
	if err != nil {
		t.Fatal(err)
	}
	compra, _ := r.LastInsertId()
	if _, err := s.C.Exec(`INSERT INTO items (purchase_id, product_id, raw_name, unit_price_cents, total_cents)
		VALUES (?, ?, 'X', 100, 100)`, compra, produtoID); err != nil {
		t.Fatal(err)
	}
	return compra
}

func TestMesclarProdutos(t *testing.T) {
	s := montar(t)
	origem, err := s.SalvarProduto(Produto{Nome: "Leite Pirac 1L", EAN: "7891234567890", Aliases: []string{"LEIT INT PIRAC 1L"}})
	if err != nil {
		t.Fatal(err)
	}
	destino, err := s.SalvarProduto(Produto{Nome: "Leite Integral 1L"})
	if err != nil {
		t.Fatal(err)
	}
	compra := compraComItem(t, s, origem)
	if _, err := s.C.Exec("INSERT INTO shopping_list_items (product_id, name) VALUES (?, 'leite')", origem); err != nil {
		t.Fatal(err)
	}

	if err := s.MesclarProdutos(origem, destino); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, s, "SELECT COUNT(*) FROM items WHERE purchase_id=? AND product_id=?", compra, destino); n != 1 {
		t.Fatal("item da compra não foi reapontado para o destino")
	}
	if n := contar(t, s, "SELECT COUNT(*) FROM shopping_list_items WHERE product_id=?", destino); n != 1 {
		t.Fatal("item da lista não foi reapontado para o destino")
	}
	pid, err := s.ProdutoPorAlias("LEIT INT PIRAC 1L")
	if err != nil || pid != destino {
		t.Fatalf("alias não moveu: %d (%v)", pid, err)
	}
	// O nome canônico antigo vira alias do destino.
	pid, err = s.ProdutoPorAlias("Leite Pirac 1L")
	if err != nil || pid != destino {
		t.Fatalf("nome antigo não virou alias: %d (%v)", pid, err)
	}
	var ean string
	if err := s.C.QueryRow("SELECT COALESCE(ean,'') FROM products WHERE id=?", destino).Scan(&ean); err != nil || ean != "7891234567890" {
		t.Fatalf("EAN não copiado para o destino: %q (%v)", ean, err)
	}
	if n := contar(t, s, "SELECT COUNT(*) FROM products WHERE id=?", origem); n != 0 {
		t.Fatal("produto de origem não foi removido")
	}
}

func TestMesclarProdutosNaoSobrescreveEANDestino(t *testing.T) {
	s := montar(t)
	origem, err := s.SalvarProduto(Produto{Nome: "Café A", EAN: "7891111111111"})
	if err != nil {
		t.Fatal(err)
	}
	destino, err := s.SalvarProduto(Produto{Nome: "Café B", EAN: "7892222222222"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MesclarProdutos(origem, destino); err != nil {
		t.Fatal(err)
	}
	var ean string
	if err := s.C.QueryRow("SELECT ean FROM products WHERE id=?", destino).Scan(&ean); err != nil || ean != "7892222222222" {
		t.Fatalf("EAN do destino foi sobrescrito: %q (%v)", ean, err)
	}
}

func TestMesclarProdutosRejeitaInvalidos(t *testing.T) {
	s := montar(t)
	id, err := s.SalvarProduto(Produto{Nome: "Único"})
	if err != nil {
		t.Fatal(err)
	}
	for _, par := range [][2]int64{{id, id}, {0, id}, {id, 0}, {id, 99999}, {99999, id}} {
		if err := s.MesclarProdutos(par[0], par[1]); err == nil {
			t.Errorf("mesclar %v deveria falhar", par)
		}
	}
	if n := contar(t, s, "SELECT COUNT(*) FROM products WHERE id=?", id); n != 1 {
		t.Fatal("produto sumiu numa mesclagem inválida")
	}
}

func TestMesclarMercados(t *testing.T) {
	s := montar(t)
	origem, err := s.SalvarMercado(Mercado{Nome: "BH", CNPJ: "04641376047604"})
	if err != nil {
		t.Fatal(err)
	}
	destino, err := s.SalvarMercado(Mercado{Nome: "Supermercados BH", Apelido: "BH"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.C.Exec("INSERT INTO purchases (store_id, purchased_at, total_cents, source) VALUES (?, '2026-12-10T10:00', 100, 'manual')", origem)
	if err != nil {
		t.Fatal(err)
	}
	compra, _ := r.LastInsertId()

	if err := s.MesclarMercados(origem, destino); err != nil {
		t.Fatal(err)
	}
	var loja int64
	if err := s.C.QueryRow("SELECT store_id FROM purchases WHERE id=?", compra).Scan(&loja); err != nil || loja != destino {
		t.Fatalf("compra não moveu: loja %d (%v)", loja, err)
	}
	var cnpj string
	if err := s.C.QueryRow("SELECT COALESCE(cnpj,'') FROM stores WHERE id=?", destino).Scan(&cnpj); err != nil || cnpj != "04641376047604" {
		t.Fatalf("CNPJ não copiado: %q (%v)", cnpj, err)
	}
	if n := contar(t, s, "SELECT COUNT(*) FROM stores WHERE id=?", origem); n != 0 {
		t.Fatal("mercado de origem não foi removido")
	}
	// Destino com CNPJ próprio não perde o seu.
	comCNPJ, err := s.SalvarMercado(Mercado{Nome: "Outro", CNPJ: "12345678000199"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MesclarMercados(comCNPJ, destino); err != nil {
		t.Fatal(err)
	}
	if err := s.C.QueryRow("SELECT cnpj FROM stores WHERE id=?", destino).Scan(&cnpj); err != nil || cnpj != "04641376047604" {
		t.Fatalf("CNPJ do destino sobrescrito: %q (%v)", cnpj, err)
	}
	if err := s.MesclarMercados(destino, destino); err == nil {
		t.Fatal("origem == destino deveria falhar")
	}
}

// As variantes "Com" funcionam dentro da tx (com a conexão única, usar s.C travaria) e só
// persistem se a tx confirmar.
func TestVariantesComExecutorNaTx(t *testing.T) {
	for _, confirmar := range []bool{false, true} {
		s := montar(t)
		tx, err := s.C.Begin()
		if err != nil {
			t.Fatal(err)
		}
		id, err := ProdutoPorNomeOuCriarCom(tx, " Leite ", 3, "L")
		if err != nil {
			t.Fatal(err)
		}
		if err := AprenderAliasCom(tx, id, "leit  int", ""); err != nil {
			t.Fatal(err)
		}
		if confirmar {
			err = tx.Commit()
		} else {
			err = tx.Rollback()
		}
		if err != nil {
			t.Fatal(err)
		}
		pid, err := s.ProdutoPorAlias("LEIT INT")
		if err != nil {
			t.Fatal(err)
		}
		if (pid == id) != confirmar || (pid != 0) != confirmar {
			t.Fatalf("confirmar=%v: alias aponta para %d (produto %d)", confirmar, pid, id)
		}
		if n := contar(t, s, "SELECT COUNT(*) FROM products WHERE canonical_name='Leite' AND default_unit='L'"); (n == 1) != confirmar {
			t.Fatalf("confirmar=%v: produtos = %d", confirmar, n)
		}
	}
}

// ---- Itens genéricos (Fase 2) ----

func TestGrupoCRUD(t *testing.T) {
	s := montar(t)
	gid, err := s.SalvarGrupo(GrupoItem{Nome: " Café Torrado ", CategoriaID: 4, UnidadeBase: "g", Essencial: true})
	if err != nil {
		t.Fatal(err)
	}
	grupos, err := s.ListarGrupos("")
	if err != nil || len(grupos) != 1 {
		t.Fatalf("listagem: %v (%v)", grupos, err)
	}
	g := grupos[0]
	if g.Nome != "Café Torrado" || g.UnidadeBase != "kg" || !g.Essencial || g.NumProdutos != 0 || g.CategoriaID != 4 {
		t.Fatalf("grupo gravado errado: %+v", g)
	}
	// ml → L; unidade fora do vocabulário → un.
	for _, par := range [][2]string{{"Leite", "ml"}, {"Papel", "pct"}} {
		id, err := s.SalvarGrupo(GrupoItem{Nome: par[0], UnidadeBase: par[1]})
		if err != nil {
			t.Fatal(err)
		}
		var base string
		if err := s.C.QueryRow("SELECT base_unit FROM item_groups WHERE id=?", id).Scan(&base); err != nil {
			t.Fatal(err)
		}
		esperado := "un"
		if par[1] == "ml" {
			esperado = "L"
		}
		if base != esperado {
			t.Errorf("%q: base_unit = %q, esperava %q", par[1], base, esperado)
		}
	}
	// Nome duplicado dá mensagem amigável.
	if _, err := s.SalvarGrupo(GrupoItem{Nome: "Café Torrado"}); err == nil || !strings.Contains(err.Error(), "já existe um item genérico") {
		t.Fatalf("duplicata: %v", err)
	}
	// Edição: essencial vira extra e o NumProdutos conta os SKUs vinculados.
	if _, err := s.SalvarGrupo(GrupoItem{ID: gid, Nome: "Café Torrado", CategoriaID: 4, UnidadeBase: "kg", Essencial: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SalvarProduto(Produto{Nome: "Café Pilão 500g", GrupoID: gid, PackSize: 500, PackUnit: "g"}); err != nil {
		t.Fatal(err)
	}
	grupos, err = s.ListarGrupos("café")
	if err != nil || len(grupos) != 1 || grupos[0].NumProdutos != 1 || grupos[0].Essencial {
		t.Fatalf("busca/edição: %+v (%v)", grupos, err)
	}
	// Exclusão bloqueada com produto vinculado; liberada após desvincular.
	if err := s.ExcluirGrupo(gid); err == nil || !strings.Contains(err.Error(), "mescle-o ou desvincule-os") {
		t.Fatalf("exclusão com vínculo: %v", err)
	}
	if _, err := s.C.Exec("UPDATE products SET group_id=NULL WHERE group_id=?", gid); err != nil {
		t.Fatal(err)
	}
	if err := s.ExcluirGrupo(gid); err != nil {
		t.Fatalf("exclusão sem vínculo: %v", err)
	}
}

func TestGrupoPorNomeOuCriarComIdempotente(t *testing.T) {
	s := montar(t)
	g1, err := GrupoPorNomeOuCriarCom(s.C, "Leite Integral", 3, "ml", true)
	if err != nil {
		t.Fatal(err)
	}
	// Segunda chamada com essencial diferente: mesmo id, essencial original preservado.
	g2, err := GrupoPorNomeOuCriarCom(s.C, "Leite Integral", 0, "L", false)
	if err != nil || g2 != g1 {
		t.Fatalf("upsert não idempotente: %d != %d (%v)", g2, g1, err)
	}
	var base string
	var essencial bool
	if err := s.C.QueryRow("SELECT base_unit, essential FROM item_groups WHERE id=?", g1).Scan(&base, &essencial); err != nil || base != "L" || !essencial {
		t.Fatalf("edição manual sobrescrita: %q essencial=%v (%v)", base, essencial, err)
	}
}

func TestMesclarGrupos(t *testing.T) {
	s := montar(t)
	origem, err := s.SalvarGrupo(GrupoItem{Nome: "Café"})
	if err != nil {
		t.Fatal(err)
	}
	destino, err := s.SalvarGrupo(GrupoItem{Nome: "Café Torrado"})
	if err != nil {
		t.Fatal(err)
	}
	pid, err := s.SalvarProduto(Produto{Nome: "Café Pilão 500g", GrupoID: origem})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MesclarGrupos(origem, destino); err != nil {
		t.Fatal(err)
	}
	var gid int64
	if err := s.C.QueryRow("SELECT group_id FROM products WHERE id=?", pid).Scan(&gid); err != nil || gid != destino {
		t.Fatalf("SKU não moveu: grupo %d (%v)", gid, err)
	}
	if n := contar(t, s, "SELECT COUNT(*) FROM item_groups WHERE id=?", origem); n != 0 {
		t.Fatal("grupo de origem não foi removido")
	}
	if err := s.MesclarGrupos(destino, destino); err == nil {
		t.Fatal("origem == destino deveria falhar")
	}
}

func TestExcluirCategoriaBloqueadaPorGrupo(t *testing.T) {
	s := montar(t)
	if _, err := s.SalvarGrupo(GrupoItem{Nome: "Hortifruti Genérico", CategoriaID: 1}); err != nil {
		t.Fatal(err)
	}
	if err := s.ExcluirCategoria(1); err == nil || !strings.Contains(err.Error(), "item(ns) genérico(s)") {
		t.Fatalf("categoria com grupo deveria bloquear: %v", err)
	}
}

func TestMesclarProdutosCopiaGrupoEEmbalagem(t *testing.T) {
	s := montar(t)
	g1, err := s.SalvarGrupo(GrupoItem{Nome: "Café Torrado"})
	if err != nil {
		t.Fatal(err)
	}
	g2, err := s.SalvarGrupo(GrupoItem{Nome: "Outro Grupo"})
	if err != nil {
		t.Fatal(err)
	}
	origem, err := s.SalvarProduto(Produto{Nome: "Café A", GrupoID: g1, PackSize: 500, PackUnit: "g"})
	if err != nil {
		t.Fatal(err)
	}
	destino, err := s.SalvarProduto(Produto{Nome: "Café B"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MesclarProdutos(origem, destino); err != nil {
		t.Fatal(err)
	}
	var gid int64
	var pack float64
	var un string
	if err := s.C.QueryRow("SELECT group_id, pack_size, pack_unit FROM products WHERE id=?", destino).Scan(&gid, &pack, &un); err != nil || gid != g1 || pack != 500 || un != "g" {
		t.Fatalf("grupo/embalagem não copiados: %d %v %q (%v)", gid, pack, un, err)
	}
	// Destino que JÁ tem grupo e embalagem não perde os seus.
	origem2, err := s.SalvarProduto(Produto{Nome: "Café C", GrupoID: g1, PackSize: 500, PackUnit: "g"})
	if err != nil {
		t.Fatal(err)
	}
	destino2, err := s.SalvarProduto(Produto{Nome: "Café D", GrupoID: g2, PackSize: 1, PackUnit: "L"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MesclarProdutos(origem2, destino2); err != nil {
		t.Fatal(err)
	}
	if err := s.C.QueryRow("SELECT group_id, pack_size, pack_unit FROM products WHERE id=?", destino2).Scan(&gid, &pack, &un); err != nil || gid != g2 || pack != 1 || un != "L" {
		t.Fatalf("grupo/embalagem do destino sobrescritos: %d %v %q (%v)", gid, pack, un, err)
	}
}

func TestDetalhesComPreencheSemSobrescrever(t *testing.T) {
	s := montar(t)
	gid, err := s.SalvarGrupo(GrupoItem{Nome: "Café Torrado"})
	if err != nil {
		t.Fatal(err)
	}
	pid, err := s.SalvarProduto(Produto{Nome: "Café X"})
	if err != nil {
		t.Fatal(err)
	}
	// Produto existente sem grupo/embalagem: o upsert completa.
	got, err := ProdutoPorNomeOuCriarComDetalhesCom(s.C, "Café X", 0, "un", gid, 500, "g")
	if err != nil || got != pid {
		t.Fatalf("upsert criou duplicata: %d != %d (%v)", got, pid, err)
	}
	var g int64
	var pack float64
	var un string
	if err := s.C.QueryRow("SELECT group_id, pack_size, pack_unit FROM products WHERE id=?", pid).Scan(&g, &pack, &un); err != nil || g != gid || pack != 500 || un != "g" {
		t.Fatalf("não completou: %d %v %q (%v)", g, pack, un, err)
	}
	// Segunda passada com valores diferentes: edição manual prévia fica intacta.
	if _, err := ProdutoPorNomeOuCriarComDetalhesCom(s.C, "Café X", 0, "un", 0, 250, "g"); err != nil {
		t.Fatal(err)
	}
	if err := s.C.QueryRow("SELECT group_id, pack_size FROM products WHERE id=?", pid).Scan(&g, &pack); err != nil || g != gid || pack != 500 {
		t.Fatalf("sobrescreveu: %d %v (%v)", g, pack, err)
	}
	// Nome novo nasce com grupo e embalagem.
	novo, err := ProdutoPorNomeOuCriarComDetalhesCom(s.C, "Café Y", 0, "un", gid, 250, "g")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.C.QueryRow("SELECT group_id, pack_size, pack_unit FROM products WHERE id=?", novo).Scan(&g, &pack, &un); err != nil || g != gid || pack != 250 || un != "g" {
		t.Fatalf("produto novo sem detalhes: %d %v %q (%v)", g, pack, un, err)
	}
}

func TestSalvarProdutoValidaEmbalagem(t *testing.T) {
	s := montar(t)
	if _, err := s.SalvarProduto(Produto{Nome: "A", PackSize: -1}); err == nil {
		t.Fatal("tamanho negativo deveria falhar")
	}
	if _, err := s.SalvarProduto(Produto{Nome: "B", PackSize: 500, PackUnit: "cx"}); err == nil {
		t.Fatal("unidade de embalagem fora do vocabulário deveria falhar")
	}
	pid, err := s.SalvarProduto(Produto{Nome: "C", PackSize: 500, PackUnit: "G"})
	if err != nil {
		t.Fatal(err)
	}
	var un string
	if err := s.C.QueryRow("SELECT pack_unit FROM products WHERE id=?", pid).Scan(&un); err != nil || un != "g" {
		t.Fatalf("unidade não normalizada: %q (%v)", un, err)
	}
	// Tamanho 0 limpa a unidade.
	if _, err := s.SalvarProduto(Produto{ID: pid, Nome: "C", PackSize: 0, PackUnit: "g"}); err != nil {
		t.Fatal(err)
	}
	if err := s.C.QueryRow("SELECT pack_unit FROM products WHERE id=?", pid).Scan(&un); err != nil || un != "" {
		t.Fatalf("pack_size 0 deveria limpar pack_unit: %q (%v)", un, err)
	}
}

// TestListarProdutosParaIA: relevância (frequência + recência nos últimos 180 dias),
// não ordem alfabética — o corte de 200 não pode esconder o que o usuário compra.
func TestListarProdutosParaIA(t *testing.T) {
	s := montar(t)
	semCompras, err := s.SalvarProduto(Produto{Nome: "AAA Sem Compras"})
	if err != nil {
		t.Fatal(err)
	}
	frequente, err := s.SalvarProduto(Produto{Nome: "ZZZ Frequente"})
	if err != nil {
		t.Fatal(err)
	}
	antigo, err := s.SalvarProduto(Produto{Nome: "MMM Antigo"})
	if err != nil {
		t.Fatal(err)
	}
	recente := time.Now().AddDate(0, 0, -10).Format("2006-01-02T15:04")
	foraDaJanela := time.Now().AddDate(0, 0, -200).Format("2006-01-02T15:04")
	for i := 0; i < 3; i++ {
		if _, err := s.C.Exec(`INSERT INTO purchases (purchased_at, total_cents, source, status) VALUES (?, 100, 'manual', 'confirmed')`, recente); err != nil {
			t.Fatal(err)
		}
		if _, err := s.C.Exec(`INSERT INTO items (purchase_id, product_id, raw_name, unit_price_cents, total_cents)
			VALUES ((SELECT MAX(id) FROM purchases), ?, 'X', 100, 100)`, frequente); err != nil {
			t.Fatal(err)
		}
	}
	// Compra antiga (fora dos 180 dias) e rascunho não contam como frequência.
	for _, par := range []struct {
		pid    int64
		data   string
		status string
	}{{antigo, foraDaJanela, "confirmed"}, {semCompras, recente, "review"}} {
		if _, err := s.C.Exec(`INSERT INTO purchases (purchased_at, total_cents, source, status) VALUES (?, 100, 'manual', ?)`, par.data, par.status); err != nil {
			t.Fatal(err)
		}
		if _, err := s.C.Exec(`INSERT INTO items (purchase_id, product_id, raw_name, unit_price_cents, total_cents)
			VALUES ((SELECT MAX(id) FROM purchases), ?, 'X', 100, 100)`, par.pid); err != nil {
			t.Fatal(err)
		}
	}
	lista, err := s.ListarProdutosParaIA(200)
	if err != nil || len(lista) != 3 {
		t.Fatalf("lista: %v (%v)", lista, err)
	}
	if lista[0].ID != frequente {
		t.Fatalf("mais frequente deveria vir primeiro: %+v", lista)
	}
	// Empate em 0 compras recentes: id DESC (MMM antes de AAA), não alfabético.
	if lista[1].ID != antigo || lista[2].ID != semCompras {
		t.Fatalf("desempate por id DESC falhou: %+v", lista)
	}
	uma, err := s.ListarProdutosParaIA(1)
	if err != nil || len(uma) != 1 || uma[0].ID != frequente {
		t.Fatalf("limite não respeitado: %+v (%v)", uma, err)
	}
}
