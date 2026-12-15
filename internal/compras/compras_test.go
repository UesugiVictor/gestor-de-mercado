package compras

import (
	"os"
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

func TestCorrecaoDeAliasReaponta(t *testing.T) {
	s, cat := montar(t)
	a, err := cat.SalvarProduto(catalogo.Produto{Nome: "Produto A"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := cat.SalvarProduto(catalogo.Produto{Nome: "Produto B"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Itens: []Item{
		{NomeBruto: "ITEM X", Quantidade: 1, TotalCentavos: 100, ProdutoID: a},
	}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Confirmar(c); err != nil {
		t.Fatal(err)
	}
	// O usuário corrige o mesmo nome cru para o produto B numa compra posterior.
	id2, err := s.Criar(Compra{Data: "2026-12-11T10:00", Itens: []Item{
		{NomeBruto: "ITEM X", Quantidade: 1, TotalCentavos: 100, ProdutoID: b},
	}})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := s.Obter(id2)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Confirmar(c2); err != nil {
		t.Fatal(err)
	}
	pid, err := cat.ProdutoPorAlias("ITEM X")
	if err != nil || pid != b {
		t.Fatalf("correção ignorada: alias aponta para %d, esperava B (%d); err=%v", pid, b, err)
	}
	// A próxima nota com o mesmo nome cru resolve sozinha para o produto corrigido.
	id3, err := s.Criar(Compra{Data: "2026-12-12T10:00", Itens: []Item{
		{NomeBruto: "ITEM X", Quantidade: 1, TotalCentavos: 100},
	}})
	if err != nil {
		t.Fatal(err)
	}
	c3, err := s.Obter(id3)
	if err != nil {
		t.Fatal(err)
	}
	if c3.Itens[0].ProdutoID != b {
		t.Fatalf("nova compra resolveu para %d, esperava B (%d)", c3.Itens[0].ProdutoID, b)
	}
}

func TestTotalDerivadoDoPrecoUnitario(t *testing.T) {
	s, _ := montar(t)
	id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Itens: []Item{
		{NomeBruto: "ITEM Y", Quantidade: 3, PrecoUnitarioCentavos: 500},
		{NomeBruto: "ITEM Z", Quantidade: 1, TotalCentavos: 250},
	}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c.Itens[0].TotalCentavos != 1500 {
		t.Fatalf("total do item derivado = %d, esperava 1500", c.Itens[0].TotalCentavos)
	}
	if c.TotalCentavos != 1750 {
		t.Fatalf("total da compra = %d, esperava 1750 (1500 + 250)", c.TotalCentavos)
	}
}

func TestConfirmarRecalculaTotalDosItens(t *testing.T) {
	s, _ := montar(t)
	id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Itens: []Item{
		{NomeBruto: "ITEM Y", Quantidade: 1, TotalCentavos: 100},
	}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	// Revisão: usuário informa só o preço unitário; totais zerados.
	c.TotalCentavos = 0
	c.Itens[0].TotalCentavos = 0
	c.Itens[0].PrecoUnitarioCentavos = 700
	c.Itens[0].Quantidade = 2
	if err := s.Confirmar(c); err != nil {
		t.Fatal(err)
	}
	c2, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c2.TotalCentavos != 1400 || c2.Itens[0].TotalCentavos != 1400 {
		t.Fatalf("totais após confirmar = %d / %d, esperava 1400 / 1400", c2.TotalCentavos, c2.Itens[0].TotalCentavos)
	}
}

func TestValoresNegativosRejeitados(t *testing.T) {
	s, _ := montar(t)
	valido := []Item{{NomeBruto: "ITEM", Quantidade: 1, TotalCentavos: 100}}
	casos := []struct {
		nome string
		c    Compra
	}{
		{"total da compra", Compra{TotalCentavos: -500, Itens: valido}},
		{"desconto", Compra{DescontoCentavos: -100, Itens: valido}},
		{"total do item", Compra{Itens: []Item{{NomeBruto: "ITEM", Quantidade: 1, TotalCentavos: -500}}}},
		{"preço unitário", Compra{Itens: []Item{{NomeBruto: "ITEM", Quantidade: 1, PrecoUnitarioCentavos: -500}}}},
		{"quantidade", Compra{Itens: []Item{{NomeBruto: "ITEM", Quantidade: -2, TotalCentavos: 100}}}},
	}
	for _, tc := range casos {
		tc.c.Data = "2026-12-10T10:00"
		if _, err := s.Criar(tc.c); err == nil {
			t.Errorf("%s negativo aceito; esperava erro", tc.nome)
		}
	}
	var n int
	if err := s.C.QueryRow("SELECT COUNT(*) FROM purchases").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("compras inválidas persistidas: %d", n)
	}
	// Confirmar usa a mesma fronteira de validação.
	id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Itens: valido})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	c.Itens[0].TotalCentavos = -1
	if err := s.Confirmar(c); err == nil {
		t.Fatal("Confirmar aceitou item negativo; esperava erro")
	}
}

func TestDescontoRegistradoComItensIntactos(t *testing.T) {
	s, _ := montar(t)
	id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Origem: "qrcode", TotalCentavos: 1000,
		Itens: []Item{
			{NomeBruto: "A", Quantidade: 1, TotalCentavos: 700},
			{NomeBruto: "B", Quantidade: 1, TotalCentavos: 500},
		}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c.TotalCentavos != 1000 || c.DescontoCentavos != 200 {
		t.Fatalf("rascunho: total=%d desconto=%d, esperava 1000/200", c.TotalCentavos, c.DescontoCentavos)
	}
	if c.Itens[0].TotalCentavos != 700 || c.Itens[1].TotalCentavos != 500 {
		t.Fatal("itens não podem ser alterados pelo desconto")
	}
	if err := s.Confirmar(c); err != nil {
		t.Fatal(err)
	}
	c2, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c2.TotalCentavos != 1000 || c2.DescontoCentavos != 200 {
		t.Fatalf("confirmada: total=%d desconto=%d, esperava 1000/200", c2.TotalCentavos, c2.DescontoCentavos)
	}
	// Reconfirmar sem mudar nada não perde nem duplica o desconto.
	if err := s.Confirmar(c2); err != nil {
		t.Fatal(err)
	}
	c3, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c3.DescontoCentavos != 200 || c3.TotalCentavos != 1000 {
		t.Fatalf("reconfirmação mudou totais: total=%d desconto=%d", c3.TotalCentavos, c3.DescontoCentavos)
	}
}

func TestItensFaltantesPreservamTotalDaNota(t *testing.T) {
	s, _ := montar(t)
	id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Origem: "qrcode", TotalCentavos: 1500,
		Itens: []Item{{NomeBruto: "A", Quantidade: 1, TotalCentavos: 1000}}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c.TotalCentavos != 1500 || c.DescontoCentavos != 0 {
		t.Fatalf("total=%d desconto=%d, esperava 1500/0 (itens faltantes)", c.TotalCentavos, c.DescontoCentavos)
	}
}

func TestManualTotalSegueOsItens(t *testing.T) {
	s, _ := montar(t)
	id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Origem: "manual", TotalCentavos: 100,
		Itens: []Item{{NomeBruto: "A", Quantidade: 1, TotalCentavos: 300}}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c.TotalCentavos != 300 || c.DescontoCentavos != 0 {
		t.Fatalf("manual: total=%d desconto=%d, esperava 300/0", c.TotalCentavos, c.DescontoCentavos)
	}
}

func TestConfirmarVinculaProdutoExistenteEmVezDeDuplicar(t *testing.T) {
	s, cat := montar(t)
	pid, err := cat.SalvarProduto(catalogo.Produto{Nome: "Leite X"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Origem: "qrcode", Itens: []Item{
		{NomeBruto: "LEIT X", Quantidade: 1, TotalCentavos: 100, NovoProdutoNome: "Leite X", SugestaoIA: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Confirmar(c); err != nil {
		t.Fatal(err)
	}
	prods, err := cat.ListarProdutos("")
	if err != nil || len(prods) != 1 {
		t.Fatalf("produtos = %d (%v), esperava 1 (vínculo, não duplicata)", len(prods), err)
	}
	c2, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c2.Itens[0].ProdutoID != pid {
		t.Fatalf("item não vinculou ao existente: %d != %d", c2.Itens[0].ProdutoID, pid)
	}
}

func TestExcluirRemoveSidecarHTML(t *testing.T) {
	s, _ := montar(t)
	pasta := t.TempDir()
	foto := filepath.Join(pasta, "nota.png")
	if err := os.WriteFile(foto, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(foto+".html", []byte("<html></html>"), 0600); err != nil {
		t.Fatal(err)
	}
	id, err := s.Criar(Compra{Data: "2026-12-10T10:00", CaminhoImagem: foto,
		Itens: []Item{{NomeBruto: "A", Quantidade: 1, TotalCentavos: 100}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Excluir(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(foto); !os.IsNotExist(err) {
		t.Fatalf("foto não removida: %v", err)
	}
	if _, err := os.Stat(foto + ".html"); !os.IsNotExist(err) {
		t.Fatalf("sidecar .html não removido: %v", err)
	}
}

func TestQuantidadeZeroRespeitada(t *testing.T) {
	s, _ := montar(t)
	id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Itens: []Item{
		{NomeBruto: "A", Quantidade: 0, PrecoUnitarioCentavos: 500},
	}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c.Itens[0].Quantidade != 0 || c.Itens[0].TotalCentavos != 0 {
		t.Fatalf("campo apagado virou preço cheio: qtd=%v total=%d", c.Itens[0].Quantidade, c.Itens[0].TotalCentavos)
	}
}

func TestExcluirCategoriaBloqueadaPorItens(t *testing.T) {
	s, cat := montar(t)
	_, err := s.Criar(Compra{Data: "2026-12-10T10:00", Itens: []Item{
		{NomeBruto: "A", Quantidade: 1, TotalCentavos: 100, CategoriaID: 1},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := cat.ExcluirCategoria(1); err == nil {
		t.Fatal("categoria em uso por item de compra deveria bloquear exclusão com mensagem clara")
	}
}

func TestListarMesCompletoSemLimit(t *testing.T) {
	s, _ := montar(t)
	for i := 0; i < 201; i++ {
		if _, err := s.C.Exec(`INSERT INTO purchases (purchased_at, total_cents, source, status)
			VALUES ('2026-12-10T10:00', 100, 'manual', 'confirmed')`); err != nil {
			t.Fatal(err)
		}
	}
	mes, err := s.Listar("2026-12")
	if err != nil || len(mes) != 201 {
		t.Fatalf("mês filtrado truncado: %d (%v), esperava 201", len(mes), err)
	}
	todas, err := s.Listar("")
	if err != nil || len(todas) != 200 {
		t.Fatalf("'Todas' deveria capar em 200: %d (%v)", len(todas), err)
	}
}