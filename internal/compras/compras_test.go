package compras

import (
	"os"
	"path/filepath"
	"strings"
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
	// Chave impressa (grupos com espaço) acha a mesma compra.
	ja, err = s.ChaveJaExiste("3126 1200 0000 0000 0000 0000 0000 0000 0000 0000 0000")
	if err != nil || !ja {
		t.Fatalf("dedup com espaços falhou: ja=%v err=%v", ja, err)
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

func contar(t *testing.T, s *Servico, q string, args ...any) int {
	t.Helper()
	var n int
	if err := s.C.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Falha tardia na confirmação (depois de criar produto, regravar itens e/ou aprender alias)
// não pode deixar nada para trás: nem produto órfão, nem alias, nem status confirmado.
func TestConfirmarAtomico(t *testing.T) {
	casos := []struct {
		nome  string
		mexer func(t *testing.T, s *Servico, cat *catalogo.Servico, c *Compra)
	}{
		{"categoria inexistente no último item (FK)", func(t *testing.T, _ *Servico, _ *catalogo.Servico, c *Compra) {
			c.Itens = append(c.Itens, Item{NomeBruto: "ITEM RUIM", Quantidade: 1, TotalCentavos: 50, CategoriaID: 9999})
		}},
		{"falha ao aprender o último alias", func(t *testing.T, s *Servico, cat *catalogo.Servico, c *Compra) {
			if _, err := s.C.Exec(`CREATE TRIGGER falha_alias BEFORE INSERT ON product_aliases
				WHEN NEW.alias = 'BOOM' BEGIN SELECT RAISE(ABORT, 'falha forçada'); END`); err != nil {
				t.Fatal(err)
			}
			pid, err := cat.SalvarProduto(catalogo.Produto{Nome: "Existente"})
			if err != nil {
				t.Fatal(err)
			}
			c.Itens = append(c.Itens, Item{NomeBruto: "BOOM", Quantidade: 1, TotalCentavos: 50, ProdutoID: pid})
		}},
	}
	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			s, cat := montar(t)
			id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Origem: "qrcode", Itens: []Item{
				{NomeBruto: "ITEM NOVO", Quantidade: 1, TotalCentavos: 100, CategoriaID: 3, SugestaoIA: true,
					NovoProdutoNome: "Produto Novo"},
			}})
			if err != nil {
				t.Fatal(err)
			}
			c, err := s.Obter(id)
			if err != nil {
				t.Fatal(err)
			}
			tc.mexer(t, s, cat, &c)
			if err := s.Confirmar(c); err == nil {
				t.Fatal("Confirmar deveria falhar")
			}
			if n := contar(t, s, "SELECT COUNT(*) FROM products WHERE canonical_name='Produto Novo'"); n != 0 {
				t.Fatalf("produto órfão criado: %d", n)
			}
			if n := contar(t, s, "SELECT COUNT(*) FROM product_aliases"); n != 0 {
				t.Fatalf("alias aprendido pela metade: %d", n)
			}
			c2, err := s.Obter(id)
			if err != nil {
				t.Fatal(err)
			}
			if c2.Status != "review" || len(c2.Itens) != 1 || c2.Itens[0].NovoProdutoNome != "Produto Novo" || !c2.Itens[0].SugestaoIA {
				t.Fatalf("rascunho alterado por confirmação que falhou: status=%s itens=%+v", c2.Status, c2.Itens)
			}
			// A conexão única foi liberada: a confirmação corrigida passa.
			if err := s.Confirmar(c2); err != nil {
				t.Fatal(err)
			}
			if n := contar(t, s, "SELECT COUNT(*) FROM products WHERE canonical_name='Produto Novo'"); n != 1 {
				t.Fatalf("produto não criado na confirmação válida: %d", n)
			}
		})
	}
}

func TestConfirmarCompraInexistente(t *testing.T) {
	s, _ := montar(t)
	err := s.Confirmar(Compra{ID: 999, Data: "2026-12-10T10:00", Itens: []Item{
		{NomeBruto: "A", Quantidade: 1, TotalCentavos: 100, NovoProdutoNome: "Produto Fantasma"},
	}})
	if err == nil || !strings.Contains(err.Error(), "compra não encontrada") {
		t.Fatalf("erro = %v, esperava 'compra não encontrada'", err)
	}
	if n := contar(t, s, "SELECT COUNT(*) FROM products"); n != 0 {
		t.Fatalf("produto criado para compra inexistente: %d", n)
	}
}

// A origem é do banco: o cliente que omite (ou adultera) a origem não zera o desconto
// de nota importada nem ganha desconto em compra manual.
func TestConfirmarUsaOrigemDoBanco(t *testing.T) {
	casos := []struct {
		nome          string
		origemBanco   string
		origemCliente string
		totalCliente  int64
		total, descto int64
	}{
		{"importada, cliente omite origem", "qrcode", "", 1000, 1000, 200},
		{"importada, cliente diz manual", "qrcode", "manual", 1000, 1000, 200},
		{"importada, total re-parseado do cliente vale", "qrcode", "", 1100, 1100, 100},
		{"manual, cliente diz qrcode", "manual", "qrcode", 1000, 1200, 0},
	}
	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			s, _ := montar(t)
			id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Origem: tc.origemBanco, TotalCentavos: 1000,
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
			c.Origem, c.TotalCentavos = tc.origemCliente, tc.totalCliente
			if err := s.Confirmar(c); err != nil {
				t.Fatal(err)
			}
			c2, err := s.Obter(id)
			if err != nil {
				t.Fatal(err)
			}
			if c2.TotalCentavos != tc.total || c2.DescontoCentavos != tc.descto || c2.Origem != tc.origemBanco {
				t.Fatalf("total=%d desconto=%d origem=%s, esperava %d/%d/%s",
					c2.TotalCentavos, c2.DescontoCentavos, c2.Origem, tc.total, tc.descto, tc.origemBanco)
			}
		})
	}
}

func TestPrepararTotais(t *testing.T) {
	itens := func() []Item {
		return []Item{{NomeBruto: "A", Quantidade: 1, TotalCentavos: 700}, {NomeBruto: "B", Quantidade: 2, PrecoUnitarioCentavos: 250}}
	}
	casos := []struct {
		nome          string
		origem        string
		total         int64
		wTotal, wDesc int64
	}{
		{"manual: total segue os itens", "manual", 100, 1200, 0},
		{"importada: diferença vira desconto", "qrcode", 1000, 1000, 200},
		{"importada: itens faltantes não geram desconto", "llm", 1500, 1500, 0},
		{"total 0 vira a soma", "qrcode", 0, 1200, 0},
	}
	for _, tc := range casos {
		c := Compra{Origem: tc.origem, TotalCentavos: tc.total, DescontoCentavos: 999, Itens: itens()}
		if err := prepararTotais(&c); err != nil {
			t.Fatalf("%s: %v", tc.nome, err)
		}
		if c.TotalCentavos != tc.wTotal || c.DescontoCentavos != tc.wDesc {
			t.Errorf("%s: total=%d desconto=%d, esperava %d/%d", tc.nome, c.TotalCentavos, c.DescontoCentavos, tc.wTotal, tc.wDesc)
		}
	}
	if err := prepararTotais(&Compra{Itens: []Item{{NomeBruto: "  "}}}); err == nil {
		t.Error("item sem nome aceito")
	}
}

// Unidades entram canônicas; o produto criado na confirmação herda kg/L, o resto vira un.
func TestUnidadesCanonicas(t *testing.T) {
	casos := []struct {
		entrada, item, produto string
	}{
		{"KG", "kg", "kg"},
		{"Kg", "kg", "kg"},
		{"l", "L", "L"},
		{"LT", "L", "L"},
		{"", "un", "un"},
		{"UN", "un", "un"},
		{"G", "g", "un"},
		{"PCT", "pct", "un"},
	}
	s, _ := montar(t)
	var itens []Item
	for i, tc := range casos {
		itens = append(itens, Item{NomeBruto: "ITEM " + tc.entrada + string(rune('A'+i)), Quantidade: 1, TotalCentavos: 100,
			Unidade: tc.entrada, NovoProdutoNome: "Produto " + string(rune('A'+i))})
	}
	id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Origem: "qrcode", Itens: itens})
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
	for i, tc := range casos {
		var un, unProd string
		if err := s.C.QueryRow(`SELECT i.unit, p.default_unit FROM items i JOIN products p ON p.id = i.product_id
			WHERE i.purchase_id=? AND p.canonical_name=?`, id, "Produto "+string(rune('A'+i))).Scan(&un, &unProd); err != nil {
			t.Fatalf("%q: %v", tc.entrada, err)
		}
		if un != tc.item || unProd != tc.produto {
			t.Errorf("unidade %q: item=%q produto=%q, esperava %q/%q", tc.entrada, un, unProd, tc.item, tc.produto)
		}
	}
}

func TestChaveDeAcesso(t *testing.T) {
	chave := func(d string) string { return strings.Repeat(d, 44) }
	casos := []struct {
		nome, entrada, gravada string
		erro                   bool
	}{
		{"vazia", "  ", "", false},
		{"só dígitos", chave("1"), chave("1"), false},
		{"grupos com espaço", strings.TrimSpace(strings.Repeat("2222 ", 11)), chave("2"), false},
		{"pontos e espaços nas pontas", " " + strings.Repeat("3333.", 10) + "3333 ", chave("3"), false},
		{"curta", "123", "", true},
		{"43 dígitos", chave("4")[:43], "", true},
		{"com letra", chave("5")[:43] + "X", "", true},
	}
	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			s, _ := montar(t)
			id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Origem: "qrcode", ChaveAcesso: tc.entrada,
				Itens: []Item{{NomeBruto: "A", Quantidade: 1, TotalCentavos: 100}}})
			if tc.erro {
				if err == nil || !strings.Contains(err.Error(), "44 dígitos") {
					t.Fatalf("erro = %v, esperava '44 dígitos'", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			c, err := s.Obter(id)
			if err != nil {
				t.Fatal(err)
			}
			if c.ChaveAcesso != tc.gravada {
				t.Fatalf("gravada %q, esperava %q", c.ChaveAcesso, tc.gravada)
			}
			// Confirmar passa pela mesma validação (chave editada na revisão).
			c.ChaveAcesso = "999"
			if err := s.Confirmar(c); err == nil || !strings.Contains(err.Error(), "44 dígitos") {
				t.Fatalf("Confirmar aceitou chave curta: %v", err)
			}
		})
	}
}

func TestChaveDuplicadaErroAmigavel(t *testing.T) {
	s, _ := montar(t)
	k1, k2 := strings.Repeat("1", 44), strings.Repeat("2", 44)
	item := []Item{{NomeBruto: "A", Quantidade: 1, TotalCentavos: 100}}
	if _, err := s.Criar(Compra{Data: "2026-12-10T10:00", Origem: "qrcode", ChaveAcesso: k1, Itens: item}); err != nil {
		t.Fatal(err)
	}
	_, err := s.Criar(Compra{Data: "2026-12-10T10:00", Origem: "qrcode", ChaveAcesso: k1, Itens: item})
	if err == nil || err.Error() != "esta chave de acesso já pertence a outra compra" {
		t.Fatalf("Criar: erro = %v", err)
	}
	id2, err := s.Criar(Compra{Data: "2026-12-10T10:00", Origem: "qrcode", ChaveAcesso: k2, Itens: item})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id2)
	if err != nil {
		t.Fatal(err)
	}
	c.ChaveAcesso = k1 // usuário digitou na revisão a chave de outra compra
	if err := s.Confirmar(c); err == nil || err.Error() != "esta chave de acesso já pertence a outra compra" {
		t.Fatalf("Confirmar: erro = %v", err)
	}
	c2, err := s.Obter(id2)
	if err != nil {
		t.Fatal(err)
	}
	if c2.Status != "review" || c2.ChaveAcesso != k2 {
		t.Fatalf("falha deixou rastro: status=%s chave=%s", c2.Status, c2.ChaveAcesso)
	}
}

// O nome cru não é EAN: Criar não pode casar produto procurando o nome na coluna ean.
func TestCriarNaoCasaEANPeloNome(t *testing.T) {
	s, cat := montar(t)
	if _, err := cat.SalvarProduto(catalogo.Produto{Nome: "Arroz", EAN: "7891234567890"}); err != nil {
		t.Fatal(err)
	}
	id, err := s.Criar(Compra{Data: "2026-12-10T10:00", Itens: []Item{
		{NomeBruto: "7891234567890", Quantidade: 1, TotalCentavos: 100},
	}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c.Itens[0].ProdutoID != 0 {
		t.Fatalf("nome cru casou por EAN: produto %d", c.Itens[0].ProdutoID)
	}
}

// TestConfirmarCriaGrupoEEmbalagem: o item genérico e o SKU com embalagem nascem juntos
// na confirmação, numa transação única; propostas repetidas não duplicam o grupo.
func TestConfirmarCriaGrupoEEmbalagem(t *testing.T) {
	s, cat := montar(t)
	id, err := s.Criar(Compra{Data: "2026-12-14T10:00", Origem: "qrcode", Status: "review", TotalCentavos: 5590,
		Itens: []Item{
			{NomeBruto: "CAFE PILAO 500G", Quantidade: 2, Unidade: "un", PrecoUnitarioCentavos: 1800, TotalCentavos: 3600,
				CategoriaID: 4, SugestaoIA: true, NovoProdutoNome: "Café Pilão 500g",
				NovoGrupoNome: "Café Torrado", NovoPackSize: 500, NovoPackUnit: "g", NovoEssencial: true},
			{NomeBruto: "CHOCOLATE X 90G", Quantidade: 1, Unidade: "un", PrecoUnitarioCentavos: 1990, TotalCentavos: 1990,
				CategoriaID: 4, SugestaoIA: true, NovoProdutoNome: "Chocolate X 90g",
				NovoGrupoNome: "Chocolate", NovoPackSize: 90, NovoPackUnit: "g", NovoEssencial: false},
		}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c.Itens[0].NovoGrupoNome != "Café Torrado" || c.Itens[0].NovoPackSize != 500 || c.Itens[1].NovoEssencial {
		t.Fatalf("propostas não persistiram no rascunho: %+v", c.Itens)
	}
	if err := s.Confirmar(c); err != nil {
		t.Fatal(err)
	}
	grupos, err := cat.ListarGrupos("")
	if err != nil || len(grupos) != 2 {
		t.Fatalf("grupos criados = %d (%v), esperava 2", len(grupos), err)
	}
	var cafe, choc catalogo.GrupoItem
	for _, g := range grupos {
		switch g.Nome {
		case "Café Torrado":
			cafe = g
		case "Chocolate":
			choc = g
		}
	}
	if cafe.UnidadeBase != "kg" || !cafe.Essencial || cafe.NumProdutos != 1 {
		t.Fatalf("grupo do café errado: %+v", cafe)
	}
	if choc.UnidadeBase != "kg" || choc.Essencial {
		t.Fatalf("grupo do chocolate deveria ser extra: %+v", choc)
	}
	prods, err := cat.ListarProdutos("")
	if err != nil || len(prods) != 2 {
		t.Fatalf("produtos = %d (%v)", len(prods), err)
	}
	for _, p := range prods {
		if p.Nome == "Café Pilão 500g" {
			if p.GrupoID != cafe.ID || p.PackSize != 500 || p.PackUnit != "g" || !p.Essencial {
				t.Fatalf("SKU do café sem grupo/embalagem: %+v", p)
			}
		}
	}
	// Obter devolve o grupo do produto e as propostas limpas.
	c2, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range c2.Itens {
		if it.GrupoID == 0 || it.GrupoNome == "" || it.NovoGrupoNome != "" || it.NovoPackSize != 0 || it.SugestaoIA {
			t.Fatalf("item confirmado sem grupo ou com proposta sobrando: %+v", it)
		}
	}
	// Categoria herdada do grupo quando nem item nem produto têm categoria própria.
	gid, err := cat.SalvarGrupo(catalogo.GrupoItem{Nome: "Sabão Líquido", CategoriaID: 6, UnidadeBase: "L"})
	if err != nil {
		t.Fatal(err)
	}
	pid, err := cat.SalvarProduto(catalogo.Produto{Nome: "Sabão Y 1L", GrupoID: gid, PackSize: 1, PackUnit: "L"})
	if err != nil {
		t.Fatal(err)
	}
	id2, err := s.Criar(Compra{Data: "2026-12-15T10:00", Origem: "manual", TotalCentavos: 900,
		Itens: []Item{{NomeBruto: "SABAO Y 1L", ProdutoID: pid, Quantidade: 1, TotalCentavos: 900}}})
	if err != nil {
		t.Fatal(err)
	}
	c3, _ := s.Obter(id2)
	if c3.Itens[0].CategoriaID != 6 {
		t.Fatalf("categoria não herdou do grupo: %+v", c3.Itens[0])
	}
}

// TestConfirmarGrupoAtomico: falha depois da criação do grupo/produto desfaz tudo —
// nada de item genérico órfão de uma confirmação que devolveu erro.
func TestConfirmarGrupoAtomico(t *testing.T) {
	s, _ := montar(t)
	id, err := s.Criar(Compra{Data: "2026-12-14T10:00", Origem: "qrcode", Status: "review", TotalCentavos: 100,
		Itens: []Item{
			{NomeBruto: "CAFE PILAO 500G", Quantidade: 1, Unidade: "un", TotalCentavos: 100,
				SugestaoIA: true, NovoProdutoNome: "Café Pilão 500g", NovoGrupoNome: "Café Torrado", NovoPackSize: 500, NovoPackUnit: "g"},
			{NomeBruto: "BOOM", Quantidade: 1, TotalCentavos: 0},
		}})
	if err != nil {
		t.Fatal(err)
	}
	// O trigger nasce depois do rascunho: a falha é na regravação dos itens do Confirmar,
	// depois de grupo e produto já criados dentro da tx.
	if _, err := s.C.Exec(`CREATE TRIGGER falha_item BEFORE INSERT ON items
		WHEN NEW.raw_name = 'BOOM' BEGIN SELECT RAISE(ABORT, 'falha forçada'); END`); err != nil {
		t.Fatal(err)
	}
	c, err := s.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Confirmar(c); err == nil {
		t.Fatal("confirmação deveria falhar")
	}
	var n int
	if err := s.C.QueryRow("SELECT COUNT(*) FROM item_groups").Scan(&n); err != nil || n != 0 {
		t.Fatalf("grupo órfão após rollback: %d (%v)", n, err)
	}
	if err := s.C.QueryRow("SELECT COUNT(*) FROM products").Scan(&n); err != nil || n != 0 {
		t.Fatalf("produto órfão após rollback: %d (%v)", n, err)
	}
	c2, _ := s.Obter(id)
	if c2.Status != "review" {
		t.Fatalf("compra ficou confirmada após erro: %s", c2.Status)
	}
}
