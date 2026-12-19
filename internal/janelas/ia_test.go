package janelas

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"gestor/internal/catalogo"
	"gestor/internal/compras"
	"gestor/internal/config"
	"gestor/internal/extracao"
)

func novoAppTeste(t *testing.T) *App {
	t.Helper()
	pasta := t.TempDir()
	app, err := NovoApp(pasta, filepath.Join(pasta, "dados.db"), "teste")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.db.Fechar() })
	return app
}

func TestPortaoDeOrcamento(t *testing.T) {
	app := novoAppTeste(t)
	if !app.iaDentroDoOrcamento(app.config()) {
		t.Fatal("com orçamento padrão e uso zero deveria estar dentro")
	}
	// Estoura o orçamento do mês: 3 US$ de custo registrado vs 2 US$ de limite.
	app.registrarUsoIA(extracao.Uso{TokensEntrada: 2_000_000, TokensSaida: 0}, "gemini") // 2M × 1,5 = 3 US$
	if app.iaDentroDoOrcamento(app.config()) {
		t.Fatal("orçamento estourado deveria bloquear novas chamadas")
	}
	u, err := app.ObterUsoIA()
	if err != nil {
		t.Fatal(err)
	}
	if u.Chamadas != 1 || u.CustoMicroUSD != 3_000_000 {
		t.Fatalf("uso registrado errado: %+v", u)
	}
}

const fixtureHTMLSalvo = `<html><body>
<table><thead><tr><th><h4><b>SUPERMERCADOS BH COM. DE ALIMENTOS S.A</b></h4></th></tr></thead>
<tbody><tr><td>CNPJ: 04641376047604</td></tr></tbody></table>
<table><tbody>
<tr><td>PAP HIG SUPRA 30M (Código: 3474808)</td><td>Qtde total de ítens: 1.000</td><td>UN: PT</td><td>Valor total R$: R$ 19,90</td></tr>
</tbody></table>
<div class="row"><div><strong>Valor total R$</strong></div><div><strong>19.90</strong></div></div>
<div id="pag"><strong>04 - Cartão de Débito</strong></div>
</body></html>`

func TestReprocessarNotaConsertaParserAntigo(t *testing.T) {
	app := novoAppTeste(t)
	// Compra "antiga": sem mercado/pagamento e unidade errada, mas com HTML bruto salvo.
	id, err := app.comp.Criar(compras.Compra{
		Data: "2026-12-10T18:37", Origem: "qrcode", Status: "confirmed",
		ExtracaoBruta: fixtureHTMLSalvo, TotalCentavos: 1990,
		Itens: []compras.Item{{NomeBruto: "PAP HIG SUPRA 30M", Quantidade: 1, Unidade: "un", PrecoUnitarioCentavos: 1990, TotalCentavos: 1990}},
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := app.ReprocessarNota(id)
	if err != nil {
		t.Fatal(err)
	}
	if r.Compra.ID != id {
		t.Fatalf("reprocessamento perdeu o ID: %d", r.Compra.ID)
	}
	if r.Compra.MercadoID == 0 {
		t.Fatal("mercado não foi recuperado do HTML")
	}
	if r.Compra.FormaPagamento != "débito" {
		t.Fatalf("pagamento = %q", r.Compra.FormaPagamento)
	}
	if len(r.Compra.Itens) != 1 || r.Compra.Itens[0].Unidade != "pt" {
		t.Fatalf("unidade não corrigida: %+v", r.Compra.Itens)
	}
	// Nada persistido até o usuário salvar: o banco ainda tem a versão antiga.
	antiga, _ := app.comp.Obter(id)
	if antiga.Itens[0].Unidade != "un" || antiga.MercadoID != 0 {
		t.Fatal("reprocessamento persistiu sem revisão")
	}
}

func TestSugerirAgoraRetornoUnico(t *testing.T) {
	app := novoAppTeste(t)
	id, err := app.comp.Criar(compras.Compra{Data: "2026-12-10T18:37", Origem: "manual", TotalCentavos: 100,
		Itens: []compras.Item{{NomeBruto: "ITEM X", Quantidade: 1, TotalCentavos: 100}}})
	if err != nil {
		t.Fatal(err)
	}
	// Sem chave: precisa devolver struct com status legível (nunca null na tela).
	r, err := app.SugerirAgora(id)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status == "" || r.Compra.ID != id {
		t.Fatalf("retorno inválido: %+v", r)
	}
}

func TestStatusIAVisivel(t *testing.T) {
	app := novoAppTeste(t)
	// Sem chave: o status precisa dizer o motivo, nunca falhar em silêncio.
	app.cfg.ChaveAPI = ""
	c := compras.Compra{Itens: []compras.Item{{NomeBruto: "ITEM DESCONHECIDO"}}}
	status := app.sugerirClassificacao(&c)
	if status == "" {
		t.Fatal("status vazio: a tela não mostraria o motivo")
	}
	u, _ := app.ObterUsoIA()
	if u.UltimoStatus == "" {
		t.Fatal("ia_status não registrou a tentativa")
	}
	// Com orçamento estourado, o motivo também aparece.
	app.cfg.ChaveAPI = "chave-falsa"
	app.registrarUsoIA(extracao.Uso{TokensEntrada: 2_000_000}, "gemini")
	status = app.sugerirClassificacao(&c)
	if status == "" {
		t.Fatal("status vazio com orçamento estourado")
	}
}

func TestRegistrarUsoZeroAindaContaChamada(t *testing.T) {
	app := novoAppTeste(t)
	app.registrarUsoIA(extracao.Uso{}, "gemini")
	u, err := app.ObterUsoIA()
	if err != nil {
		t.Fatal(err)
	}
	if u.Chamadas != 1 {
		t.Fatalf("chamada com usage zero não contou no orçamento: %+v", u)
	}
}

// classificadorFalso registra os pedidos e responde com a função dada (nil = nenhuma
// sugestão): testa o lado do app sem rede nem custo.
type classificadorFalso struct {
	pedidos  []extracao.PedidoClassificacao
	responde func(extracao.PedidoClassificacao) []extracao.Sugestao
}

func (f *classificadorFalso) Classificar(_ context.Context, p extracao.PedidoClassificacao) ([]extracao.Sugestao, extracao.Uso, error) {
	f.pedidos = append(f.pedidos, p)
	if f.responde == nil {
		return nil, extracao.Uso{}, nil
	}
	return f.responde(p), extracao.Uso{TokensEntrada: 10, TokensSaida: 10}, nil
}

func appComIAFalsa(t *testing.T, f *classificadorFalso) *App {
	t.Helper()
	app := novoAppTeste(t)
	c := configValida()
	if err := app.SalvarConfig(c); err != nil {
		t.Fatal(err)
	}
	app.fabricaIA = func(config.Config) extracao.Classificador { return f }
	return app
}

func TestSugerirClassificacaoDeduplicaNomes(t *testing.T) {
	cats, err := novoAppTeste(t).cat.ListarCategorias()
	if err != nil || len(cats) == 0 {
		t.Fatalf("sem categorias semeadas: %v", err)
	}
	catID := cats[0].ID
	f := &classificadorFalso{responde: func(p extracao.PedidoClassificacao) []extracao.Sugestao {
		var r []extracao.Sugestao
		for _, n := range p.Itens {
			r = append(r, extracao.Sugestao{Nome: n, CategoriaID: catID})
		}
		return r
	}}
	app := appComIAFalsa(t, f)
	c := compras.Compra{Itens: []compras.Item{
		{NomeBruto: "LEITE  INTEGRAL 1L"},
		{NomeBruto: "leite integral 1l"},
		{NomeBruto: "PAO FRANCES"},
		{NomeBruto: "PAO FRANCES"},
	}}
	status := app.sugerirClassificacao(&c)
	if len(f.pedidos) != 1 {
		t.Fatalf("esperava 1 chamada, vieram %d", len(f.pedidos))
	}
	if got := f.pedidos[0].Itens; len(got) != 2 {
		t.Fatalf("nomes repetidos não foram deduplicados: %q", got)
	}
	for _, it := range c.Itens {
		if it.CategoriaID != catID || !it.SugestaoIA {
			t.Fatalf("sugestão não voltou para todas as linhas repetidas: %+v (status %q)", c.Itens, status)
		}
	}
	if strings.Contains(status, "teto") {
		t.Fatalf("status falou de teto sem estourar: %q", status)
	}
}

func TestSugerirClassificacaoTetoDe60(t *testing.T) {
	f := &classificadorFalso{}
	app := appComIAFalsa(t, f)
	var c compras.Compra
	for i := 0; i < 65; i++ {
		c.Itens = append(c.Itens, compras.Item{NomeBruto: fmt.Sprintf("ITEM %02d", i)})
	}
	// Linha repetida de um nome que ficou de fora conta como item sem sugestão também.
	c.Itens = append(c.Itens, compras.Item{NomeBruto: "item 64"})
	status := app.sugerirClassificacao(&c)
	if len(f.pedidos) != 1 || len(f.pedidos[0].Itens) != 60 {
		t.Fatalf("pedido deveria ter 60 nomes: %+v", f.pedidos)
	}
	if f.pedidos[0].Itens[0] != "ITEM 00" || f.pedidos[0].Itens[59] != "ITEM 59" {
		t.Fatalf("deveria mandar os primeiros 60: %q…%q", f.pedidos[0].Itens[0], f.pedidos[0].Itens[59])
	}
	if !strings.Contains(status, "6 itens ficaram sem sugestão pelo teto de 60 por chamada") {
		t.Fatalf("status não avisou o corte: %q", status)
	}
}

func TestSugerirClassificacaoUsaRetratoDaConfig(t *testing.T) {
	f := &classificadorFalso{}
	app := appComIAFalsa(t, f)
	c := configValida()
	c.IADesligada = true
	if err := app.SalvarConfig(c); err != nil {
		t.Fatal(err)
	}
	compra := compras.Compra{Itens: []compras.Item{{NomeBruto: "X"}}}
	if st := app.sugerirClassificacao(&compra); !strings.Contains(st, "desligada") || len(f.pedidos) != 0 {
		t.Fatalf("IA desligada chamou o classificador: %q, %d pedidos", st, len(f.pedidos))
	}
}

// TestSugerirClassificacaoGruposEEmbalagem: propostas de grupo (id existente ou nome
// novo), embalagem e essencial são validadas e aplicadas; ids inventados e valores
// implausíveis são descartados sem derrubar o resto da sugestão.
func TestSugerirClassificacaoGruposEEmbalagem(t *testing.T) {
	app := novoAppTeste(t)
	gid, err := app.cat.SalvarGrupo(catalogo.GrupoItem{Nome: "Leite Integral", UnidadeBase: "L", Essencial: true})
	if err != nil {
		t.Fatal(err)
	}
	cats, err := app.cat.ListarCategorias()
	if err != nil || len(cats) == 0 {
		t.Fatalf("categorias: %v", err)
	}
	catID := cats[0].ID
	extra := false
	f := &classificadorFalso{responde: func(p extracao.PedidoClassificacao) []extracao.Sugestao {
		return []extracao.Sugestao{
			{Nome: "CAFE PILAO 500G", CategoriaID: catID, NomeProduto: "Café Pilão 500g",
				NomeGrupo: "Café Torrado", Essencial: &extra, PackSize: 500, PackUnit: "G"},
			{Nome: "LEIT INT X 1L", CategoriaID: catID, NomeProduto: "Leite X 1L",
				GrupoID: gid, PackSize: 1, PackUnit: "L"},
			{Nome: "ITEM RUIM", NomeProduto: "Item Ruim", GrupoID: 99999, NomeGrupo: "Grupo Inventado",
				PackSize: 200000, PackUnit: "cx"},
		}
	}}
	c := configValida()
	if err := app.SalvarConfig(c); err != nil {
		t.Fatal(err)
	}
	app.fabricaIA = func(config.Config) extracao.Classificador { return f }
	compra := compras.Compra{Itens: []compras.Item{
		{NomeBruto: "CAFE PILAO 500G"},
		{NomeBruto: "LEIT INT X 1L"},
		{NomeBruto: "ITEM RUIM"},
	}}
	status := app.sugerirClassificacao(&compra)
	if !strings.Contains(status, "3 sugestão") {
		t.Fatalf("status: %q", status)
	}
	// O grupo existente foi no pedido (a IA pode apontá-lo pelo id).
	if len(f.pedidos) != 1 || len(f.pedidos[0].Grupos) != 1 || f.pedidos[0].Grupos[0].ID != gid {
		t.Fatalf("grupos não foram no pedido: %+v", f.pedidos)
	}
	cafe := compra.Itens[0]
	if cafe.NovoProdutoNome != "Café Pilão 500g" || cafe.NovoGrupoNome != "Café Torrado" ||
		cafe.NovoPackSize != 500 || cafe.NovoPackUnit != "g" || cafe.NovoEssencial || !cafe.SugestaoIA {
		t.Fatalf("proposta do café errada: %+v", cafe)
	}
	leite := compra.Itens[1]
	if leite.GrupoID != gid || leite.NovoGrupoNome != "" || leite.NovoPackSize != 1 || leite.NovoPackUnit != "L" {
		t.Fatalf("grupo existente/embalagem do leite errados: %+v", leite)
	}
	ruim := compra.Itens[2]
	if ruim.GrupoID != 0 || ruim.NovoPackSize != 0 || ruim.NovoPackUnit != "" {
		t.Fatalf("id inventado/embalagem implausível passaram: %+v", ruim)
	}
	if ruim.NovoGrupoNome != "Grupo Inventado" || !ruim.NovoEssencial {
		t.Fatalf("nome_grupo válido deveria ficar (essencial default true): %+v", ruim)
	}
}

// TestSugerirAgoraLimpaPropostasDeGrupo: reavaliação limpa grupo/embalagem propostos
// pela IA anterior, mas preserva o que o usuário ligou manualmente.
func TestSugerirAgoraLimpaPropostasDeGrupo(t *testing.T) {
	f := &classificadorFalso{} // responde nil: nenhuma sugestão nova
	app := appComIAFalsa(t, f)
	pid, err := app.cat.SalvarProduto(catalogo.Produto{Nome: "Produto Manual"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := app.comp.Criar(compras.Compra{Data: "2026-12-14T10:00", Origem: "qrcode", Status: "review", TotalCentavos: 100,
		Itens: []compras.Item{
			{NomeBruto: "ITEM IA", Quantidade: 1, TotalCentavos: 100, SugestaoIA: true,
				NovoProdutoNome: "Proposto IA", NovoGrupoNome: "Grupo IA", NovoPackSize: 500, NovoPackUnit: "g", NovoEssencial: false},
			{NomeBruto: "ITEM MANUAL", ProdutoID: pid, Quantidade: 1, TotalCentavos: 0},
		}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := app.SugerirAgora(id)
	if err != nil {
		t.Fatal(err)
	}
	ia := r.Compra.Itens[0]
	if ia.ProdutoID != 0 || ia.NovoProdutoNome != "" || ia.GrupoID != 0 || ia.NovoGrupoNome != "" ||
		ia.NovoPackSize != 0 || ia.NovoPackUnit != "" || ia.SugestaoIA {
		t.Fatalf("propostas de IA não foram limpas: %+v", ia)
	}
	if r.Compra.Itens[1].ProdutoID != pid {
		t.Fatalf("vínculo manual perdido: %+v", r.Compra.Itens[1])
	}
}
