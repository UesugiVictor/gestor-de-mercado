package extracao

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"regexp"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// DecodificarQR lê o QR da foto LOCALMENTE (gozxing, puro Go): sem IA, sem rede, custo zero.
func DecodificarQR(imagem []byte) (string, error) {
	return comRecover(func() (string, error) {
		img, _, err := image.Decode(bytes.NewReader(imagem))
		if err != nil {
			return "", fmt.Errorf("não consegui abrir a imagem: %w", err)
		}
		bmp, err := gozxing.NewBinaryBitmapFromImage(img)
		if err != nil {
			return "", err
		}
		reader := qrcode.NewQRCodeReader()
		res, err := reader.Decode(bmp, map[gozxing.DecodeHintType]interface{}{
			gozxing.DecodeHintType_TRY_HARDER: true,
		})
		if err != nil {
			return "", fmt.Errorf("QR não legível nesta foto")
		}
		return res.GetText(), nil
	})
}

// comRecover converte panic do decodificador (foto corrompida) em erro: um crash do
// gozxing não pode derrubar o app inteiro.
func comRecover(f func() (string, error)) (texto string, err error) {
	defer func() {
		if r := recover(); r != nil {
			texto, err = "", fmt.Errorf("o leitor de QR travou nesta foto (%v); tente outra foto", r)
		}
	}()
	return f()
}

type PayloadQR struct {
	URL   string `json:"url"`
	Chave string `json:"chave"`
}

var re44 = regexp.MustCompile(`\d{44}`)
var reParamP = regexp.MustCompile(`[?&]p=([^&]+)`)
var reNaoDigito = regexp.MustCompile(`\D`)

// ParsearPayload extrai a URL de consulta e a chave de acesso (44 dígitos) do texto do QR.
func ParsearPayload(texto string) (PayloadQR, error) {
	texto = strings.TrimSpace(texto)
	var p PayloadQR
	if strings.HasPrefix(texto, "http://") || strings.HasPrefix(texto, "https://") {
		// Payload de QR não tem espaços legítimos; remove os que vieram formatados.
		p.URL = strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
				return -1
			}
			return r
		}, texto)
	}
	if m := re44.FindString(texto); m != "" {
		p.Chave = m
	} else if m := reParamP.FindStringSubmatch(texto); m != nil {
		d := reNaoDigito.ReplaceAllString(m[1], "")
		if len(d) >= 44 {
			p.Chave = d[:44]
		}
	}
	if p.URL == "" && p.Chave == "" {
		return p, fmt.Errorf("o QR não contém URL de consulta nem chave de acesso")
	}
	return p, nil
}