package extracao

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// chaveComDV completa 43 dígitos com o DV correto: fixture com DV inválido seria
// (corretamente) recusada pelo parser.
func chaveComDV(base43 string) string {
	return base43 + string(rune('0'+dvChave(base43)))
}

var chaveFixture = chaveComDV("3126120000000000000000000000000000000000000")

func TestChaveValida(t *testing.T) {
	if chaveFixture != "31261200000000000000000000000000000000000004" {
		t.Fatalf("DV da fixture mudou: %s", chaveFixture)
	}
	casos := []struct {
		chave string
		ok    bool
	}{
		{"52060433009911002506550120000007800267301615", true}, // exemplo do Manual da NF-e (DV 5)
		{"31261204641376047604650050000119411738352330", true}, // resto < 2 → DV 0
		{chaveFixture, true},
		{"52060433009911002506550120000007800267301614", false}, // DV trocado
		{"52060433009911002506550120000007800267301651", false}, // dígitos transpostos
		{"5206043300991100250655012000000780026730161", false},  // 43 dígitos
		{"520604330099110025065501200000078002673016150", false},
		{"5206043300991100250655012000000780026730161X", false},
		{"", false},
	}
	for _, c := range casos {
		if ChaveValida(c.chave) != c.ok {
			t.Errorf("ChaveValida(%q) = %v, esperava %v", c.chave, !c.ok, c.ok)
		}
	}
}

func TestNormalizarChaveRejeitaDV(t *testing.T) {
	_, err := NormalizarChave("3126 1200 0000 0000 0000 0000 0000 0000 0000 0000 0000")
	if err == nil || !strings.Contains(err.Error(), "dígito verificador") {
		t.Fatalf("esperava erro de DV, veio %v", err)
	}
	k, err := NormalizarChave("3126 1200 0000 0000 0000 0000 0000 0000 0000 0000 0004")
	if err != nil || k != chaveFixture {
		t.Fatalf("chave válida recusada: %q %v", k, err)
	}
}

func TestParsearPayloadPrefereChaveValida(t *testing.T) {
	// Primeira sequência de 44 dígitos tem DV errado; a segunda é a chave.
	p, err := ParsearPayload("protocolo 31261200000000000000000000000000000000000000 chave " + chaveFixture)
	if err != nil || p.Chave != chaveFixture {
		t.Fatalf("chave = %q, err = %v; esperava a de DV válido", p.Chave, err)
	}
	// Chave válida embutida num número maior não é chave (janela arbitrária de 44).
	if p, err := ParsearPayload("9" + chaveFixture); err == nil || p.Chave != "" {
		t.Fatalf("janela de 44 dentro de 45 dígitos virou chave: %+v", p)
	}
}

func TestParsearHTMLPrefereChaveValida(t *testing.T) {
	html := `<html><body>
<div>Protocolo: 31261200000000000000000000000000000000000000</div>
<div>Chave de acesso: ` + chaveFixture + `</div>
<table>
<tr><th>Descrição</th><th>Qtd</th><th>Un</th><th>Vl Unit</th><th>Total</th></tr>
<tr><td>ARROZ T1 5KG</td><td>1</td><td>UN</td><td>25,00</td><td>25,00</td></tr>
</table></body></html>`
	r, err := ParsearHTML(html, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.ChaveAcesso != chaveFixture {
		t.Fatalf("chave = %q, esperava a de DV válido", r.ChaveAcesso)
	}
	// Só chave inválida no HTML e na URL: fica vazia (não gravar dedup com chave errada).
	r, err = ParsearHTML(strings.Replace(html, chaveFixture, "", 1), "http://x.mg.gov.br/q?p=31261200000000000000000000000000000000000000|2")
	if err != nil {
		t.Fatal(err)
	}
	if r.ChaveAcesso != "" {
		t.Fatalf("chave de DV inválido aceita: %q", r.ChaveAcesso)
	}
}

func TestUFDaChave(t *testing.T) {
	if uf := UFDaChave(chaveFixture); uf != CodigoUFMG {
		t.Fatalf("UF = %q, esperava %q", uf, CodigoUFMG)
	}
	if uf := UFDaChave("52060433009911002506550120000007800267301615"); uf != "52" {
		t.Fatalf("UF = %q, esperava 52 (GO)", uf)
	}
	if uf := UFDaChave("3126"); uf != "" {
		t.Fatalf("chave curta deveria dar UF vazia: %q", uf)
	}
}

func TestURLConsultaPermitida(t *testing.T) {
	casos := []struct {
		url string
		ok  bool
	}{
		{"https://portalsped.fazenda.mg.gov.br/portalnfce/sistema/qrcode.xhtml?p=" + chaveFixture, true},
		{"http://www.fazenda.sp.gov.br", true},
		{"http://nfce.fazenda.mg.gov.br/portalnfce/sistema/qrcode.xhtml?p=1|2", true},
		{"HTTPS://NFCE.SEFAZ.RS.GOV.BR/x", true},
		{"http://localhost:8080", false},
		{"http://127.0.0.1/admin", false},
		{"http://192.168.0.1", false},
		{"http://[::1]/", false},
		{"https://evil.com/x.gov.br", false},
		{"https://gov.br.evil.com", false},
		{"https://user@x.fazenda.mg.gov.br", false},
		{"https://user:senha@x.fazenda.mg.gov.br", false},
		{"ftp://x.fazenda.mg.gov.br", false},
		{"file:///etc/passwd", false},
		{"https://evil.com%2F.gov.br/", false},
		{"https://gov.br", false},
		{"", false},
		{"nota-url", false},
	}
	for _, c := range casos {
		if URLConsultaPermitida(c.url) != c.ok {
			t.Errorf("URLConsultaPermitida(%q) = %v, esperava %v", c.url, !c.ok, c.ok)
		}
	}
}

func TestConsultarRecusaURLNaoPermitida(t *testing.T) {
	var chegou bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chegou = true
	}))
	defer srv.Close()
	_, _, err := Consultar(context.Background(), srv.URL+"/admin")
	if err == nil {
		t.Fatal("Consultar aceitou URL fora de .gov.br")
	}
	host := strings.TrimPrefix(srv.URL, "http://")
	if !strings.Contains(err.Error(), host) {
		t.Fatalf("o erro deveria citar o host %s: %v", host, err)
	}
	if chegou {
		t.Fatal("a requisição saiu mesmo com a URL recusada")
	}
}

func TestRedirectConsulta(t *testing.T) {
	req := func(raw string) *http.Request {
		u, _ := url.Parse(raw)
		return &http.Request{URL: u}
	}
	anterior := []*http.Request{req("http://nfce.fazenda.mg.gov.br/x")}
	if err := redirectConsulta(req("https://portalsped.fazenda.mg.gov.br/y"), anterior); err != nil {
		t.Fatalf("redirect entre portais .gov.br recusado: %v", err)
	}
	if err := redirectConsulta(req("http://192.168.0.1/"), anterior); err == nil {
		t.Fatal("redirect para a LAN aceito")
	}
	cinco := make([]*http.Request, 5)
	for i := range cinco {
		cinco[i] = anterior[0]
	}
	if err := redirectConsulta(req("https://portalsped.fazenda.mg.gov.br/y"), cinco); err == nil {
		t.Fatal("mais de 5 redirects aceitos")
	}
}

func TestSanitizarDataInvalidaFicaVazia(t *testing.T) {
	if d := sanitizar(Resultado{Data: "2026-02-31T10:00"}).Data; d != "" {
		t.Fatalf("data impossível mantida: %q", d)
	}
	if d := sanitizar(Resultado{Data: "lixo"}).Data; d != "" {
		t.Fatalf("data ilegível mantida: %q", d)
	}
	if d := sanitizar(Resultado{Data: "2026-02-28 10:00"}).Data; d != "2026-02-28T10:00" {
		t.Fatalf("data válida alterada: %q", d)
	}
}

func TestSanitizarNormalizaUnidades(t *testing.T) {
	r := sanitizar(Resultado{Itens: []ItemExtraido{
		{Nome: "a", Unidade: "KG"}, {Nome: "b", Unidade: "LT"}, {Nome: "c", Unidade: "UN"},
		{Nome: "d", Unidade: ""}, {Nome: "e", Unidade: "PT"}, {Nome: "f", Unidade: " Ml "},
	}})
	esperado := []string{"kg", "L", "un", "un", "pt", "ml"}
	for i, e := range esperado {
		if r.Itens[i].Unidade != e {
			t.Errorf("item %d: unidade %q, esperava %q", i, r.Itens[i].Unidade, e)
		}
	}
}

func TestCentavosBRArredondaNegativo(t *testing.T) {
	casos := map[string]int64{"-5,20": -520, "0,29": 29, "-0,35": -35}
	for s, esperado := range casos {
		if v := centavosBR(s); v != esperado {
			t.Errorf("centavosBR(%q) = %d, esperava %d", s, v, esperado)
		}
	}
}

// Dois cabeçalhos candidatos à mesma coluna ("Descrição" e "Produto (marca)"; "Valor total"
// e "Total c/ desconto"): o mapeamento tem de ser sempre o da PRIMEIRA coluna, e
// "Código do produto" é EAN, não o nome.
func TestParsearHTMLLayout2Deterministico(t *testing.T) {
	html := `<html><body><table>
<tr><th>Código do produto</th><th>Descrição</th><th>Produto (marca)</th><th>Qtd</th><th>Un</th><th>Vl Unit</th><th>Valor total</th><th>Total c/ desconto</th></tr>
<tr><td>7891234567890</td><td>ARROZ T1 5KG</td><td>TIO JOAO</td><td>2</td><td>LT</td><td>25,00</td><td>50,00</td><td>45,00</td></tr>
</table></body></html>`
	for i := 0; i < 50; i++ {
		r, err := ParsearHTML(html, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Itens) != 1 {
			t.Fatalf("itens = %d", len(r.Itens))
		}
		it := r.Itens[0]
		if it.Nome != "ARROZ T1 5KG" || it.EAN != "7891234567890" || it.Quantidade != 2 ||
			it.Unidade != "L" || it.PrecoUnitarioCentavos != 2500 || it.TotalCentavos != 5000 {
			t.Fatalf("iteração %d: mapeamento de colunas errado/não determinístico: %+v", i, it)
		}
	}
}
