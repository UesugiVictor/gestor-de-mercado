package extracao

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Gemini usa a API generateContent do Google AI Studio (chave em aistudio.google.com).
// Tier pago não usa os dados para treinamento; o free tier usa (PLANO.md §4.1).
type Gemini struct {
	Chave  string
	Modelo string
	HTTP   *http.Client
}

func (g *Gemini) cliente() *http.Client {
	if g.HTTP != nil {
		return g.HTTP
	}
	return &http.Client{Timeout: 120 * time.Second, CheckRedirect: naoSeguirRedirect}
}

func (g *Gemini) modelo() string {
	if g.Modelo != "" {
		return g.Modelo
	}
	return "gemini-flash-latest"
}

// esquema é o responseSchema: força o JSON estruturado no lado do Google.
func esquema() map[string]any {
	item := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name":             map[string]any{"type": "string"},
			"quantity":         map[string]any{"type": "number"},
			"unit":             map[string]any{"type": "string"},
			"unit_price_cents": map[string]any{"type": "integer"},
			"total_cents":      map[string]any{"type": "integer"},
			"ean":              map[string]any{"type": "string"},
		},
		"required": []string{"name", "quantity", "unit", "unit_price_cents", "total_cents"},
	}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"store_name":     map[string]any{"type": "string"},
			"cnpj":           map[string]any{"type": "string"},
			"purchased_at":   map[string]any{"type": "string"},
			"items":          map[string]any{"type": "array", "items": item},
			"total_cents":    map[string]any{"type": "integer"},
			"payment_method": map[string]any{"type": "string"},
			"access_key":     map[string]any{"type": "string"},
		},
		"required": []string{"store_name", "purchased_at", "items", "total_cents"},
	}
}

func (g *Gemini) Extrair(ctx context.Context, imagem []byte, mime string) (Resultado, error) {
	if g.Chave == "" {
		return Resultado{}, fmt.Errorf("configure a chave da API Gemini em Configurações")
	}
	corpo := map[string]any{
		"contents": []any{map[string]any{
			"parts": []any{
				map[string]any{"text": prompt},
				map[string]any{"inline_data": map[string]any{
					"mime_type": mime,
					"data":      base64.StdEncoding.EncodeToString(imagem),
				}},
			},
		}},
		"generationConfig": map[string]any{
			"temperature":      0,
			"responseMimeType": "application/json",
			"responseSchema":   esquema(),
		},
	}
	dados, err := json.Marshal(corpo)
	if err != nil {
		return Resultado{}, err
	}
	url := "https://generativelanguage.googleapis.com/v1beta/models/" + g.modelo() + ":generateContent"
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(dados))
	if err != nil {
		return Resultado{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", g.Chave)
	resp, err := g.cliente().Do(req)
	if err != nil {
		return Resultado{}, fmt.Errorf("não consegui falar com o Gemini: %w", err)
	}
	defer resp.Body.Close()
	bruto, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return Resultado{}, err
	}
	if resp.StatusCode != 200 {
		return Resultado{}, fmt.Errorf("Gemini respondeu %d: %s", resp.StatusCode, trecho(bruto))
	}
	var estrutura struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
		Feedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
	}
	if err := json.Unmarshal(bruto, &estrutura); err != nil {
		return Resultado{}, fmt.Errorf("resposta inesperada do Gemini: %w", err)
	}
	if estrutura.Feedback.BlockReason != "" {
		return Resultado{}, fmt.Errorf("o Gemini recusou a imagem (%s)", estrutura.Feedback.BlockReason)
	}
	if len(estrutura.Candidates) == 0 || len(estrutura.Candidates[0].Content.Parts) == 0 {
		return Resultado{}, fmt.Errorf("o Gemini não devolveu conteúdo; tente outra foto")
	}
	var texto string
	for _, p := range estrutura.Candidates[0].Content.Parts {
		texto += p.Text
	}
	return decodificarJSON(texto)
}

// TestarChave valida a chave sem gastar geração: lista os modelos disponíveis.
func TestarChaveGemini(ctx context.Context, chave string) error {
	if chave == "" {
		return fmt.Errorf("informe a chave da API")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://generativelanguage.googleapis.com/v1beta/models?pageSize=1", nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", chave)
	resp, err := (&http.Client{Timeout: 30 * time.Second, CheckRedirect: naoSeguirRedirect}).Do(req)
	if err != nil {
		return fmt.Errorf("não consegui falar com o Gemini: %w", err)
	}
	defer resp.Body.Close()
	bruto, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return fmt.Errorf("Gemini respondeu %d: %s", resp.StatusCode, trecho(bruto))
	}
	return nil
}

func trecho(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}