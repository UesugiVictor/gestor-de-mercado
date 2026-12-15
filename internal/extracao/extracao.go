// Package extracao transforma a foto da nota em dados estruturados. Hoje via LLM com visão
// (Gemini ou qualquer endpoint OpenAI-compatível); o QR/SEFAZ entra na F3 (PLANO.md §8).
package extracao

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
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

// Extrator é um provedor de visão. A foto só sai da máquina aqui — a UI avisa e permite desligar.
type Extrator interface {
	Extrair(ctx context.Context, imagem []byte, mime string) (Resultado, error)
}

const prompt = `Você extrai dados de notas fiscais e cupons de supermercado brasileiros a partir da foto.
Responda SOMENTE com um JSON válido neste formato exato:
{"store_name":"nome do mercado","cnpj":"CNPJ se legível senão vazio","purchased_at":"AAAA-MM-DDTHH:MM (data/hora da compra; se só a data, use T00:00)","items":[{"name":"nome do item EXATAMENTE como impresso","quantity":1,"unit":"un|kg|g|L|ml","unit_price_cents":0,"total_cents":0,"ean":"código de barras se visível senão vazio"}],"total_cents":0,"payment_method":"dinheiro|crédito|débito|pix|vale|outro ou vazio","access_key":"chave de acesso de 44 dígitos se legível senão vazio"}
Regras:
- Todos os valores monetários em CENTAVOS inteiros (R$ 5,20 → 520). Nunca use float para dinheiro.
- quantity: número de unidades ou peso (ex.: 0.35 para 350 g). unit: use kg/L para pesados, un para embalagens.
- unit_price_cents é o preço por unidade/kg/L; total_cents é o valor total da linha.
- Não invente itens: se um trecho estiver ilegível, omita o item. Não some nem arredonde o total da nota.
- Inclua TODOS os itens visíveis, na ordem da nota. Descontos por item já devem estar refletidos no total da linha.`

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
		for _, leiaute := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
			if t, err := time.Parse(leiaute, strings.TrimSpace(r.Data)); err == nil {
				r.Data = t.Format("2006-01-02T15:04")
				break
			}
		}
	}
	var soma int64
	for i := range r.Itens {
		it := &r.Itens[i]
		it.Nome = strings.TrimSpace(it.Nome)
		if it.Unidade == "" {
			it.Unidade = "un"
		}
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

// decodificarJSON aceita o JSON puro ou cercado de ```json … ```.
func decodificarJSON(texto string) (Resultado, error) {
	texto = limparCercas(texto)
	var r Resultado
	if err := json.Unmarshal([]byte(texto), &r); err != nil {
		return r, fmt.Errorf("a resposta da IA não é o JSON esperado: %w", err)
	}
	if len(r.Itens) == 0 {
		return r, fmt.Errorf("a IA não encontrou itens na foto; confira a imagem e tente de novo")
	}
	return sanitizar(r), nil
}