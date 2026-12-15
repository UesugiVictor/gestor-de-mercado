package extracao

import (
	"context"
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
