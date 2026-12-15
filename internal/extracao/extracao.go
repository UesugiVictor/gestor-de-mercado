// Package extracao transforma a foto da nota em dados estruturados: QR local (gozxing) +
// consulta SEFAZ (goquery), com chave impressa/colar HTML/manual como alternativas.
// A IA (Gemini ou OpenAI-compatível) só classifica nomes em texto — nunca lê fotos.
package extracao

import (
	"math"
	"net/http"
	"strings"
	"time"

	"gestor/internal/unidades"
)

// naoSeguirRedirect: APIs de IA não redirecionam. Seguir um redirect poderia repassar a chave
// a outro host — o Go remove Authorization/Cookie automaticamente, mas NÃO headers customizados
// como x-goog-api-key. Com ErrUseLastResponse, um 3xx vira erro e a chave não sai do destino original.
func naoSeguirRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

type ItemExtraido struct {
	Nome                  string  `json:"name"`
	Quantidade            float64 `json:"quantity"`
	Unidade               string  `json:"unit"`
	PrecoUnitarioCentavos int64   `json:"unit_price_cents"`
	TotalCentavos         int64   `json:"total_cents"`
	EAN                   string  `json:"ean"`
}

type Resultado struct {
	NomeLoja       string         `json:"store_name"`
	CNPJ           string         `json:"cnpj"`
	Data           string         `json:"purchased_at"`
	Itens          []ItemExtraido `json:"items"`
	TotalCentavos  int64          `json:"total_cents"`
	FormaPagamento string         `json:"payment_method"`
	ChaveAcesso    string         `json:"access_key"`
}

// sanitizar aplica defaults e recalcula o que der, sem inventar dados.
func sanitizar(r Resultado) Resultado {
	r.NomeLoja = strings.TrimSpace(r.NomeLoja)
	r.ChaveAcesso = strings.Map(func(c rune) rune {
		if c >= '0' && c <= '9' {
			return c
		}
		return -1
	}, r.ChaveAcesso)
	if r.Data != "" {
		valida := false
		for _, leiaute := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
			if t, err := time.Parse(leiaute, strings.TrimSpace(r.Data)); err == nil {
				r.Data = t.Format("2006-01-02T15:04")
				valida = true
				break
			}
		}
		// Data impossível (página truncada, "31/02") faria a importação inteira falhar
		// depois; vazia, o app usa hoje e avisa o usuário para conferir.
		if !valida {
			r.Data = ""
		}
	}
	var soma int64
	for i := range r.Itens {
		it := &r.Itens[i]
		it.Nome = strings.TrimSpace(it.Nome)
		// Unidade canônica ("KG"/"Kg" → kg, "LT" → L, vazia → un): senão o histórico
		// de preços mistura bases para o mesmo produto.
		it.Unidade = unidades.Normalizar(it.Unidade)
		if it.Quantidade <= 0 {
			it.Quantidade = 1
		}
		if it.TotalCentavos == 0 && it.PrecoUnitarioCentavos > 0 {
			it.TotalCentavos = int64(math.Round(float64(it.PrecoUnitarioCentavos) * it.Quantidade))
		}
		if it.PrecoUnitarioCentavos == 0 && it.TotalCentavos > 0 && it.Quantidade > 0 {
			it.PrecoUnitarioCentavos = int64(math.Round(float64(it.TotalCentavos) / it.Quantidade))
		}
		soma += it.TotalCentavos
	}
	if r.TotalCentavos == 0 {
		r.TotalCentavos = soma
	}
	return r
}

// limparCercas remove ```json … ``` que alguns modelos insistem em devolver.
func limparCercas(texto string) string {
	texto = strings.TrimSpace(texto)
	if strings.HasPrefix(texto, "```") {
		texto = strings.TrimPrefix(texto, "```json")
		texto = strings.TrimPrefix(texto, "```")
		if i := strings.LastIndex(texto, "```"); i >= 0 {
			texto = texto[:i]
		}
		texto = strings.TrimSpace(texto)
	}
	return texto
}
