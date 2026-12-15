package janelas

import (
	"path/filepath"
	"testing"

	"gestor/internal/compras"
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
	if !app.iaDentroDoOrcamento() {
		t.Fatal("com orçamento padrão e uso zero deveria estar dentro")
	}
	// Estoura o orçamento do mês: 3 US$ de custo registrado vs 2 US$ de limite.
	app.registrarUsoIA(extracao.Uso{TokensEntrada: 2_000_000, TokensSaida: 0}) // 2M × 1,5 = 3 US$
	if app.iaDentroDoOrcamento() {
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
	app.registrarUsoIA(extracao.Uso{TokensEntrada: 2_000_000})
	status = app.sugerirClassificacao(&c)
	if status == "" {
		t.Fatal("status vazio com orçamento estourado")
	}
}

func TestRegistrarUsoZeroAindaContaChamada(t *testing.T) {
	app := novoAppTeste(t)
	app.registrarUsoIA(extracao.Uso{})
	u, err := app.ObterUsoIA()
	if err != nil {
		t.Fatal(err)
	}
	if u.Chamadas != 1 {
		t.Fatalf("chamada com usage zero não contou no orçamento: %+v", u)
	}
}