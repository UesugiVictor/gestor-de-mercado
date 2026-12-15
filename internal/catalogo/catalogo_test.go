package catalogo

import (
	"path/filepath"
	"strings"
	"testing"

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
