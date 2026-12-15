package catalogo

import (
	"path/filepath"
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
