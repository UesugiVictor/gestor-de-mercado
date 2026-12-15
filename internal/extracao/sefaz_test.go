package extracao

import (
	"errors"
	"testing"
)

const fixtureTabResult = `<html><body>
<div class="txtTopo">MERCADO TESTE LTDA</div>
<div>Emissão: 10/12/2026 18:30:00</div>
<table id="tabResult">
<tr><td><span class="txtTit">LEIT INT PIRAC 1L</span></td>
<td><span class="qtd">Qtde.:2</span><span>UN: UN</span><span class="vlUnit">Vl. Unit.: 5,20</span></td>
<td><span class="valor">10,40</span></td></tr>
<tr><td><span class="txtTit">BANANA PRATA KG</span></td>
<td><span class="qtd">Qtde.:0,350</span><span>UN: KG</span><span class="vlUnit">Vl. Unit.: 8,00</span></td>
<td><span class="valor">2,80</span></td></tr>
</table>
<div>Valor total R$ 13,20</div>
</body></html>`

const fixtureTabelaCabecalho = `<html><body>
<table>
<tr><th>Descrição</th><th>Qtd</th><th>Un</th><th>Vl Unit</th><th>Total</th></tr>
<tr><td>ARROZ T1 5KG</td><td>1</td><td>UN</td><td>25,00</td><td>25,00</td></tr>
</table>
</body></html>`

func TestParsearHTMLTabResult(t *testing.T) {
	url := "http://nfce.fazenda.mg.gov.br/portalnfce/sistema/qrcode.xhtml?p=31261200000000000000000000000000000000000000|2|1"
	r, err := ParsearHTML(fixtureTabResult, url)
	if err != nil {
		t.Fatal(err)
	}
	if r.NomeLoja != "MERCADO TESTE LTDA" || r.Data != "2026-12-10T18:30" || r.TotalCentavos != 1320 {
		t.Fatalf("cabeçalho errado: %+v", r)
	}
	if len(r.Itens) != 2 {
		t.Fatalf("itens = %d", len(r.Itens))
	}
	if r.Itens[0].PrecoUnitarioCentavos != 520 || r.Itens[0].TotalCentavos != 1040 || r.Itens[0].Quantidade != 2 {
		t.Fatalf("item 0 errado: %+v", r.Itens[0])
	}
	if r.Itens[1].Quantidade != 0.35 || r.Itens[1].Unidade != "kg" || r.Itens[1].TotalCentavos != 280 {
		t.Fatalf("item pesado errado: %+v", r.Itens[1])
	}
	if r.ChaveAcesso != "31261200000000000000000000000000000000000000" {
		t.Fatalf("chave não veio da URL: %q", r.ChaveAcesso)
	}
}

func TestParsearHTMLTabelaCabecalho(t *testing.T) {
	r, err := ParsearHTML(fixtureTabelaCabecalho, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Itens) != 1 || r.Itens[0].Nome != "ARROZ T1 5KG" || r.Itens[0].TotalCentavos != 2500 {
		t.Fatalf("itens: %+v", r.Itens)
	}
	if r.Itens[0].PrecoUnitarioCentavos != 2500 {
		t.Fatalf("coluna Vl Unit mapeada errado: %+v", r.Itens[0])
	}
}

func TestParsearHTMLDesafioCloudflare(t *testing.T) {
	html := `<html><script src="https://challenges.cloudflare.com/turnstile/v0/api.js"></script></html>`
	_, err := ParsearHTML(html, "")
	if !errors.Is(err, ErrDesafio) {
		t.Fatalf("esperava ErrDesafio, veio %v", err)
	}
}

func TestParsearHTMLSemItens(t *testing.T) {
	if _, err := ParsearHTML("<html><body>página qualquer</body></html>", ""); err == nil {
		t.Fatal("esperava erro sem tabela de itens")
	}
}

// Layout real da SEFAZ-MG observado no screenshot da consulta pós-desafio (2026-12-14):
// linhas sem cabeçalho, quantidade com ponto decimal de 3 casas, loja antes da linha CNPJ.
const fixtureMGReal = `<html><body>
<div>SUPERMERCADOS BH COM. DE ALIMENTOS S.A</div>
<div>CNPJ: 04641376047604 -, Inscrição Estadual: 0053854481004</div>
<table>
<tr><td>PAP HIG SUPRA 30M (Código: 3474808)</td><td>Qtde total de ítens: 1.000</td><td>UN: PT</td><td>Valor total R$: R$ 19,90</td></tr>
<tr><td>MELANCIA BABY (Código: 809092)</td><td>Qtde total de ítens: 2.035</td><td>UN: kg</td><td>Valor total R$: R$ 20,31</td></tr>
<tr><td>LTE L V BH SEMI DESN (Código: 3484319)</td><td>Qtde total de ítens: 6.000</td><td>UN: TP</td><td>Valor total R$: R$ 34,08</td></tr>
</table>
<div>Valor total R$: R$ 74,29</div>
</body></html>`

func TestParsearHTMLLayoutMGReal(t *testing.T) {
	r, err := ParsearHTML(fixtureMGReal, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.NomeLoja != "SUPERMERCADOS BH COM. DE ALIMENTOS S.A" {
		t.Fatalf("loja errada: %q", r.NomeLoja)
	}
	if len(r.Itens) != 3 {
		t.Fatalf("itens = %d, esperava 3", len(r.Itens))
	}
	if r.Itens[0].Nome != "PAP HIG SUPRA 30M" || r.Itens[0].Quantidade != 1 || r.Itens[0].Unidade != "pt" || r.Itens[0].TotalCentavos != 1990 {
		t.Fatalf("item 0: %+v", r.Itens[0])
	}
	if r.Itens[1].Quantidade != 2.035 || r.Itens[1].Unidade != "kg" || r.Itens[1].TotalCentavos != 2031 {
		t.Fatalf("item pesado: %+v", r.Itens[1])
	}
	if r.Itens[1].PrecoUnitarioCentavos != 998 { // 2031 / 2.035 ≈ 998,03
		t.Fatalf("preço unit derivado: %d", r.Itens[1].PrecoUnitarioCentavos)
	}
	if r.Itens[2].Quantidade != 6 || r.Itens[2].TotalCentavos != 3408 {
		t.Fatalf("item 2: %+v", r.Itens[2])
	}
	if r.TotalCentavos != 7429 { // resumo no fim, não o primeiro "Valor total" de linha
		t.Fatalf("total = %d, esperava 7429", r.TotalCentavos)
	}
}

func TestNumeroQtdPortal(t *testing.T) {
	casos := map[string]float64{"1.000": 1, "6.000": 6, "2.035": 2.035, "0.520": 0.52, "3": 3, "1.234,5": 1234.5}
	for s, esperado := range casos {
		if v := numeroQtdPortal(s); v != esperado {
			t.Errorf("numeroQtdPortal(%q) = %g, esperava %g", s, v, esperado)
		}
	}
}

func TestNormalizarChaveEURL(t *testing.T) {
	k, err := NormalizarChave("3126 1204 6413 7604 7604 6500 5000 0119 4117 3835 2330")
	if err != nil {
		t.Fatal(err)
	}
	if k != "31261204641376047604650050000119411738352330" {
		t.Fatalf("chave normalizada errada: %q", k)
	}
	if _, err := NormalizarChave("123"); err == nil {
		t.Fatal("esperava erro para chave curta")
	}
	url := URLConsultaMG(k)
	if url != "https://portalsped.fazenda.mg.gov.br/portalnfce/sistema/qrcode.xhtml?p="+k {
		t.Fatalf("URL errada: %s", url)
	}
}

func TestNumeroBR(t *testing.T) {
	casos := map[string]int64{"5,20": 520, "1.234,56": 123456, "13.20": 1320, "0,35": 35}
	for s, esperado := range casos {
		if v := centavosBR(s); v != esperado {
			t.Errorf("centavosBR(%q) = %d, esperava %d", s, v, esperado)
		}
	}
}

func TestParsearHTMLDataEmissaoEANeCNPJ(t *testing.T) {
	html := `<html><body>
<div>Validade: 01/01/2020</div>
<div>Emissão: 10/12/2026 18:37</div>
<table><thead><tr><th><h4><b>SUPERMERCADOS BH</b></h4></th></tr></thead>
<tbody><tr><td>CNPJ: 04.641.376/0476-04</td></tr></tbody></table>
<table><tbody>
<tr><td>LEITE X (Código: 7891234567890)</td><td>Qtde total de ítens: 1.000</td><td>UN: UN</td><td>Valor total R$: R$ 5,00</td></tr>
<tr><td>PAP HIG (Código: 3474808)</td><td>Qtde total de ítens: 2.000</td><td>UN: PT</td><td>Valor total R$: R$ 19,90</td></tr>
</tbody></table>
</body></html>`
	r, err := ParsearHTML(html, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Data != "2026-12-10T18:37" {
		t.Fatalf("data = %q, esperava a de emissão (não a validade solta)", r.Data)
	}
	if r.CNPJ != "04641376047604" {
		t.Fatalf("CNPJ = %q", r.CNPJ)
	}
	if len(r.Itens) != 2 {
		t.Fatalf("itens = %d", len(r.Itens))
	}
	if r.Itens[0].EAN != "7891234567890" {
		t.Fatalf("EAN de 13 díg. não extraído: %q", r.Itens[0].EAN)
	}
	if r.Itens[1].EAN != "" {
		t.Fatalf("código interno de 7 díg. não pode virar EAN: %q", r.Itens[1].EAN)
	}
}