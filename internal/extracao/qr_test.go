package extracao

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// Roundtrip de verdade: gera um QR com o encoder da gozxing, rasteriza em PNG e
// decodifica com o mesmo caminho que o app usa na foto da nota.
func TestDecodificarQRRoundtrip(t *testing.T) {
	payload := "http://nfce.fazenda.mg.gov.br/portalnfce/sistema/qrcode.xhtml?p=" + chaveFixture + "|2|1|1|0|0|0"
	matriz, err := qrcode.NewQRCodeWriter().EncodeWithoutHint(payload, gozxing.BarcodeFormat_QR_CODE, 400, 400)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 400, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 400; x++ {
			if matriz.Get(x, y) {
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
	texto, err := DecodificarQR(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if texto != payload {
		t.Fatalf("QR decodificado ≠ payload:\n%s\n%s", texto, payload)
	}
	p, err := ParsearPayload(texto)
	if err != nil {
		t.Fatal(err)
	}
	if p.Chave != chaveFixture {
		t.Fatalf("chave errada: %q", p.Chave)
	}
	if p.URL == "" {
		t.Fatal("URL não extraída")
	}
}

func TestDecodificarQRImagemSemQR(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodificarQR(buf.Bytes()); err == nil {
		t.Fatal("esperava erro em imagem sem QR")
	}
}

func TestParsearPayload(t *testing.T) {
	casos := []struct {
		texto string
		chave string
		url   bool
		erro  bool
	}{
		{"http://nfce.fazenda.mg.gov.br/portalnfce/sistema/qrcode.xhtml?p=" + chaveFixture + "|2|1", chaveFixture, true, false},
		{"https://portalsped.fazenda.mg.gov.br/portalnfce/sistema/qrcode.xhtml?p=3126 1200 0000 0000 0000 0000 0000 0000 0000 0000 0004", chaveFixture, true, false},
		{chaveFixture, chaveFixture, false, false},
		{"texto qualquer sem qr", "", false, true},
		// DV errado: não vira chave; sem URL, o payload não serve.
		{"31261200000000000000000000000000000000000000", "", false, true},
		// URL com chave de DV errado: a URL segue, a chave fica vazia.
		{"http://nfce.fazenda.mg.gov.br/portalnfce/sistema/qrcode.xhtml?p=31261200000000000000000000000000000000000000|2|1", "", true, false},
	}
	for _, c := range casos {
		p, err := ParsearPayload(c.texto)
		if (err != nil) != c.erro {
			t.Errorf("ParsearPayload(%q) err=%v, esperava erro=%v", c.texto, err, c.erro)
			continue
		}
		if p.Chave != c.chave || (p.URL != "") != c.url {
			t.Errorf("ParsearPayload(%q) = %+v", c.texto, p)
		}
	}
}

func TestComRecoverConvertePanicEmErro(t *testing.T) {
	_, err := comRecover(func() (string, error) { panic("foto corrompida") })
	if err == nil {
		t.Fatal("panic do decodificador deveria virar erro, não derrubar o app")
	}
	texto, err := comRecover(func() (string, error) { return "ok", nil })
	if err != nil || texto != "ok" {
		t.Fatalf("caminho normal alterado: %q %v", texto, err)
	}
}
