package janelas

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"

	"gestor/internal/catalogo"
	"gestor/internal/compras"
	"gestor/internal/extracao"
)

// chaveComDV completa 43 dígitos com o DV módulo 11 correto (mesma regra da extração).
func chaveComDV(base43 string) string {
	soma, peso := 0, 2
	for i := len(base43) - 1; i >= 0; i-- {
		soma += int(base43[i]-'0') * peso
		peso++
		if peso > 9 {
			peso = 2
		}
	}
	dv := 0
	if r := soma % 11; r >= 2 {
		dv = 11 - r
	}
	return base43 + string(rune('0'+dv))
}

var (
	chaveMG = chaveComDV("3126120464137604760465005000011941173835233")
	chaveSP = chaveComDV("3526120464137604760465005000011941173835233")
)

func contarCompras(t *testing.T, app *App) int {
	t.Helper()
	var n int
	if err := app.db.C.QueryRow("SELECT COUNT(*) FROM purchases").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestChavesDeTesteValidas(t *testing.T) {
	for _, k := range []string{chaveMG, chaveSP} {
		if !extracao.ChaveValida(k) {
			t.Fatalf("fixture com DV errado: %s", k)
		}
	}
}

func TestSalvarCompraManualFalhaNaoDeixaCompra(t *testing.T) {
	app := novoAppTeste(t)
	// Categoria inexistente: a FK barra já na gravação do rascunho.
	_, err := app.SalvarCompraManual(compras.Compra{Data: "2026-12-10T10:00",
		Itens: []compras.Item{{NomeBruto: "ARROZ", Quantidade: 1, TotalCentavos: 100, CategoriaID: 9999}}})
	if err == nil {
		t.Fatal("esperava erro de FK")
	}
	if n := contarCompras(t, app); n != 0 {
		t.Fatalf("falha deixou %d compra(s)", n)
	}
}

func TestSalvarCompraManualConfirmarFalhaApagaRascunho(t *testing.T) {
	app := novoAppTeste(t)
	// Simula falha SÓ no Confirmar (o UPDATE para confirmed); o INSERT do rascunho passa.
	if _, err := app.db.C.Exec(`CREATE TRIGGER falha_confirmar BEFORE UPDATE ON purchases
		WHEN NEW.status='confirmed' BEGIN SELECT RAISE(ABORT, 'falha simulada'); END`); err != nil {
		t.Fatal(err)
	}
	compra := compras.Compra{Data: "2026-12-10T10:00",
		Itens: []compras.Item{{NomeBruto: "ARROZ", Quantidade: 1, TotalCentavos: 100}}}
	for tentativa := 0; tentativa < 2; tentativa++ {
		if _, err := app.SalvarCompraManual(compra); err == nil {
			t.Fatal("esperava a falha simulada")
		}
		if n := contarCompras(t, app); n != 0 {
			t.Fatalf("tentativa %d deixou %d compra(s): a próxima duplicaria", tentativa+1, n)
		}
	}
	// Sem a falha, salva normal e confirmada.
	if _, err := app.db.C.Exec("DROP TRIGGER falha_confirmar"); err != nil {
		t.Fatal(err)
	}
	id, err := app.SalvarCompraManual(compra)
	if err != nil {
		t.Fatal(err)
	}
	c, err := app.comp.Obter(id)
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != "confirmed" || c.Origem != "manual" || contarCompras(t, app) != 1 {
		t.Fatalf("compra manual não ficou confirmada: %+v", c)
	}
}

func TestSalvarCompraManualIgnoraCaminhoDeImagem(t *testing.T) {
	app := novoAppTeste(t)
	alheio := filepath.Join(t.TempDir(), "nao-apague.txt")
	if err := os.WriteFile(alheio, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := app.SalvarCompraManual(compras.Compra{Data: "2026-12-10T10:00", CaminhoImagem: alheio,
		Itens: []compras.Item{{NomeBruto: "ARROZ", Quantidade: 1, TotalCentavos: 100, CategoriaID: 9999}}})
	if err == nil {
		t.Fatal("esperava erro")
	}
	if _, err := os.Stat(alheio); err != nil {
		t.Fatal("arquivo fora de notas/ foi apagado pela limpeza do rascunho")
	}
}

func TestImportarPorChaveForaDeMGNaoConsulta(t *testing.T) {
	app := novoAppTeste(t)
	r, err := app.ImportarPorChave(chaveSP)
	if err != nil {
		t.Fatal(err)
	}
	if !r.PrecisaManual || r.URLConsulta != "" || r.Chave != chaveSP {
		t.Fatalf("retorno inesperado: %+v", r)
	}
	if !strings.Contains(r.Aviso, "só cobre MG") || !strings.Contains(r.Aviso, "35") {
		t.Fatalf("aviso não explica a UF: %q", r.Aviso)
	}
}

func TestAbrirConsultaRecusaForaDaSEFAZ(t *testing.T) {
	app := novoAppTeste(t)
	for _, u := range []string{"https://exemplo.com/nfce", "file:///etc/passwd", "javascript:alert(1)", "https://gov.br.exemplo.com/"} {
		if err := app.AbrirConsulta(u); err == nil {
			t.Errorf("abriu %q", u)
		}
	}
}

func TestURLDeConsulta(t *testing.T) {
	gov := "https://portalsped.fazenda.mg.gov.br/portalnfce/sistema/qrcode.xhtml?p=" + chaveMG
	casos := []struct {
		nome string
		p    extracao.PayloadQR
		url  string
		ok   bool
	}{
		{"gov.br vale como veio", extracao.PayloadQR{URL: gov, Chave: chaveMG}, gov, true},
		{"fora da SEFAZ com chave MG vira URL oficial", extracao.PayloadQR{URL: "https://golpe.example/x", Chave: chaveMG}, extracao.URLConsultaMG(chaveMG), true},
		{"fora da SEFAZ com chave de outro estado", extracao.PayloadQR{URL: "https://golpe.example/x", Chave: chaveSP}, "", false},
		{"fora da SEFAZ sem chave", extracao.PayloadQR{URL: "https://golpe.example/x"}, "", false},
		{"só chave MG", extracao.PayloadQR{Chave: chaveMG}, extracao.URLConsultaMG(chaveMG), true},
	}
	for _, c := range casos {
		url, ok := urlDeConsulta(c.p)
		if url != c.url || ok != c.ok {
			t.Errorf("%s: (%q, %v), esperava (%q, %v)", c.nome, url, ok, c.url, c.ok)
		}
	}
}

// qrPNG gera a foto (PNG em base64) de um QR com o texto dado.
func qrPNG(t *testing.T, texto string) string {
	t.Helper()
	m, err := qrcode.NewQRCodeWriter().EncodeWithoutHint(texto, gozxing.BarcodeFormat_QR_CODE, 400, 400)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 400, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 400; x++ {
			if m.Get(x, y) {
				img.Set(x, y, color.Black)
			} else {
				img.Set(x, y, color.White)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func fotosSalvas(t *testing.T, app *App) int {
	t.Helper()
	arqs, err := os.ReadDir(filepath.Join(app.pasta, "notas"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return len(arqs)
}

func TestImportarFotoQRForaDaSEFAZ(t *testing.T) {
	app := novoAppTeste(t)
	r, err := app.ImportarFoto(qrPNG(t, "https://golpe.example/nfce?p="+chaveSP+"|2|1"), "foto.png")
	if err != nil {
		t.Fatal(err)
	}
	if !r.PrecisaManual || r.URLConsulta != "" || r.Compra != nil {
		t.Fatalf("QR fora da SEFAZ não pode virar consulta nem botão de abrir: %+v", r)
	}
	if !strings.Contains(r.Aviso, "golpe.example") || !strings.Contains(r.Aviso, "SEFAZ") {
		t.Fatalf("aviso não explica: %q", r.Aviso)
	}
	if n := fotosSalvas(t, app); n != 0 {
		t.Fatalf("foto órfã em notas/: %d arquivo(s)", n)
	}
}

func TestGravarRascunhoFalhaRemoveFoto(t *testing.T) {
	app := novoAppTeste(t)
	foto := filepath.Join(app.pasta, "notas", "foto.png")
	if err := os.MkdirAll(filepath.Dir(foto), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(foto, []byte("png"), 0600); err != nil {
		t.Fatal(err)
	}
	// Data impossível: o Criar recusa a compra.
	res := extracao.Resultado{Data: "2026-13-45T99:99", Itens: []extracao.ItemExtraido{{Nome: "X", Quantidade: 1, TotalCentavos: 100}}}
	if _, err := app.gravarRascunho(res, "", "", foto); err == nil {
		t.Fatal("esperava erro do Criar")
	}
	if _, err := os.Stat(foto); !os.IsNotExist(err) {
		t.Fatal("foto ficou órfã depois da falha do Criar")
	}
}

func TestImportarHTMLUsaChaveEfetiva(t *testing.T) {
	app := novoAppTeste(t)
	// O HTML não traz chave; a da tela (com espaços, como impressa) vale se for válida.
	impressa := chaveMG[:4] + " " + chaveMG[4:20] + " " + chaveMG[20:]
	r, err := app.ImportarHTML(fixtureHTMLSalvo, impressa, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Compra == nil || r.Compra.ChaveAcesso != chaveMG {
		t.Fatalf("chave efetiva não gravada: %+v", r.Compra)
	}
	// Mesma nota de novo: o dedup precisa olhar a MESMA chave que foi gravada.
	if _, err := app.ImportarHTML(fixtureHTMLSalvo, chaveMG, ""); err == nil || !strings.Contains(err.Error(), "já foi importada") {
		t.Fatalf("duplicata passou: %v", err)
	}
	// Chave curta/inválida da tela não quebra (nada de fatiar [:12]) e entra sem chave.
	r, err = app.ImportarHTML(fixtureHTMLSalvo, "123", "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Compra.ChaveAcesso != "" {
		t.Fatalf("chave inválida foi gravada: %q", r.Compra.ChaveAcesso)
	}
}

func TestResumoChave(t *testing.T) {
	if got := resumoChave("123"); got != "123" {
		t.Fatalf("curta: %q", got)
	}
	if got := resumoChave(chaveMG); got != chaveMG[:12]+"…" {
		t.Fatalf("longa: %q", got)
	}
}

func TestMontarCompraCasaEANComSeparadores(t *testing.T) {
	app := novoAppTeste(t)
	id, err := app.cat.SalvarProduto(catalogo.Produto{Nome: "Café 500g", Unidade: "un", EAN: "7891234567895"})
	if err != nil {
		t.Fatal(err)
	}
	res := extracao.Resultado{Itens: []extracao.ItemExtraido{
		{Nome: "CAFE X 500G", Quantidade: 1, TotalCentavos: 1500, EAN: " 789 1234-567895 "},
		{Nome: "OUTRO", Quantidade: 1, TotalCentavos: 100, EAN: "SEM GTIN"},
	}}
	c := app.montarCompra(res, "", "", "")
	if c.Itens[0].ProdutoID != id {
		t.Fatalf("EAN com separadores não casou: %+v", c.Itens[0])
	}
	if c.Itens[1].ProdutoID != 0 {
		t.Fatalf("SEM GTIN casou com algo: %+v", c.Itens[1])
	}
}
