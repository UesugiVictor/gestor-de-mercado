package compras

import (
	"path/filepath"
	"testing"

	"gestor/internal/banco"
	"gestor/internal/catalogo"
)

func montar(t *testing.T) (*Servico, *catalogo.Servico) {
	t.Helper()
	d, err := banco.Abrir(filepath.Join(t.TempDir(), "dados.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Fechar() })
	cat := &catalogo.Servico{C: d.C}
	return &Servico{C: d.C, Cat: cat}, cat
}

func TestCriarObterEConfirmar(t *testing.T) {
	s, cat := montar(t)
	mercadoID, err := cat.SalvarMercado(catalogo.Mercado{Nome: "Mercado Teste"})
	if err != nil {
		t.Fatal(err)
	}
	produtoID, err := cat.SalvarProduto(catalogo.Produto{Nome: "Leite Integral 1L", CategoriaID: 3, Unidade: "un"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.Criar(Compra{
		MercadoID: mercadoID, Data: "2026-12-10T18:30", Origem: "llm", Status: "review",
		TotalCentavos: 1040,
		Itens: []Item{
			{NomeBruto: "LEIT INT PIRAC 1L", Quantidade: 2, Unidade: "un", PrecoUnitarioCentavos: 520, TotalCentavos: 1040, ProdutoID: produtoID},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != "review" || len(c.Itens) != 1 {
		t.Fatalf("compra errada: %+v", c)
	}
	if c.Itens[0].CategoriaNome != "Laticínios e Frios" {
		t.Fatalf("categoria não herdou do produto: %q", c.Itens[0].CategoriaNome)
	}

	c.Itens[0].NomeBruto = "LEIT INT PIRAC 1L"
	if err := s.Confirmar(c); err != nil {
		t.Fatal(err)
	}
	// O alias do nome cru deve ter sido aprendido.
	pid, err := cat.ProdutoPorAlias("leit int pirac 1l")
	if err != nil || pid != produtoID {
		t.Fatalf("alias não aprendido: pid=%d err=%v", pid, err)
	}
	c2, _ := s.Obter(id)
	if c2.Status != "confirmed" {
		t.Fatalf("status = %s, esperava confirmed", c2.Status)
	}
	// Uma nova compra com o mesmo nome cru já resolve o produto sozinha.
	id2, err := s.Criar(Compra{Data: "2026-12-14T10:00", Origem: "llm", Itens: []Item{
		{NomeBruto: "LEIT INT PIRAC 1L", Quantidade: 1, PrecoUnitarioCentavos: 550, TotalCentavos: 550},
	}})
	if err != nil {
		t.Fatal(err)
	}
	c3, _ := s.Obter(id2)
	if c3.Itens[0].ProdutoID != produtoID {
		t.Fatal("o alias não resolveu o produto na compra nova")
	}
}

func TestDedupPorChave(t *testing.T) {
	s, _ := montar(t)
	chave := "31261200000000000000000000000000000000000000"
	_, err := s.Criar(Compra{Data: "2026-12-10T18:30", ChaveAcesso: chave, Origem: "llm", TotalCentavos: 100,
		Itens: []Item{{NomeBruto: "ITEM", Quantidade: 1, TotalCentavos: 100}}})
	if err != nil {
		t.Fatal(err)
	}
	ja, err := s.ChaveJaExiste(chave)
	if err != nil || !ja {
		t.Fatalf("dedup falhou: ja=%v err=%v", ja, err)
	}
}

func TestSugestaoIALimpaAoConfirmar(t *testing.T) {
	s, cat := montar(t)
	produtoID, err := cat.SalvarProduto(catalogo.Produto{Nome: "Banana Prata (kg)", CategoriaID: 1})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.Criar(Compra{Data: "2026-12-14T10:00", Origem: "llm", Status: "review", TotalCentavos: 280,
		Itens: []Item{{NomeBruto: "BANANA PRATA KG", ProdutoID: produtoID, Quantidade: 0.35, Unidade: "kg",
			PrecoUnitarioCentavos: 800, TotalCentavos: 280, SugestaoIA: true}}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil || !c.Itens[0].SugestaoIA {
		t.Fatalf("sugestão não persistiu: %+v %v", c.Itens, err)
	}
	if err := s.Confirmar(c); err != nil {
		t.Fatal(err)
	}
	c2, _ := s.Obter(id)
	if c2.Itens[0].SugestaoIA {
		t.Fatal("sugestão deveria ser limpa ao confirmar")
	}
}

func TestConfirmarCriaProdutoSugeridoPelaIA(t *testing.T) {
	s, cat := montar(t)
	id, err := s.Criar(Compra{Data: "2026-12-14T10:00", Origem: "qrcode", Status: "review", TotalCentavos: 1040,
		Itens: []Item{
			{NomeBruto: "LEIT INT PIRAC 1L", Quantidade: 2, Unidade: "un", PrecoUnitarioCentavos: 520, TotalCentavos: 1040,
				CategoriaID: 3, SugestaoIA: true, NovoProdutoNome: "Leite Integral Piracanjuba 1L"},
			{NomeBruto: "LEIT INT PIRAC 1L", Quantidade: 1, Unidade: "un", PrecoUnitarioCentavos: 520, TotalCentavos: 520,
				CategoriaID: 3, SugestaoIA: true, NovoProdutoNome: "Leite Integral Piracanjuba 1L"},
		}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c.Itens[0].NovoProdutoNome == "" {
		t.Fatal("proposta de produto não persistiu no rascunho")
	}
	if err := s.Confirmar(c); err != nil {
		t.Fatal(err)
	}
	// Um produto só (as duas linhas compartilham a proposta), com alias aprendido.
	prods, err := cat.ListarProdutos("")
	if err != nil || len(prods) != 1 {
		t.Fatalf("produtos = %d (%v), esperava 1", len(prods), err)
	}
	if prods[0].Nome != "Leite Integral Piracanjuba 1L" || prods[0].CategoriaID != 3 {
		t.Fatalf("produto criado errado: %+v", prods[0])
	}
	pid, _ := cat.ProdutoPorAlias("LEIT INT PIRAC 1L")
	if pid != prods[0].ID {
		t.Fatal("alias não apontou para o produto criado")
	}
	c2, _ := s.Obter(id)
	for _, it := range c2.Itens {
		if it.ProdutoID != prods[0].ID || it.NovoProdutoNome != "" || it.SugestaoIA {
			t.Fatalf("item não resolvido após confirmar: %+v", it)
		}
	}
}

func TestExcluirRemoveItens(t *testing.T) {
	s, _ := montar(t)
	id, err := s.Criar(Compra{Data: "2026-12-10T18:30", Origem: "manual", TotalCentavos: 100,
		Itens: []Item{{NomeBruto: "ITEM", Quantidade: 1, TotalCentavos: 100}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Excluir(id); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.C.QueryRow("SELECT COUNT(*) FROM items WHERE purchase_id=?", id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("itens órfãos: %d", n)
	}
}