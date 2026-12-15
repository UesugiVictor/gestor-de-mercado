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

// OpenAI fala com qualquer endpoint OpenAI-compatível: DeepSeek (api.deepseek.com,
// modelo deepseek-flash com visão), Qwen/DashScope, OpenAI etc.
type OpenAI struct {
	BaseURL string
	Chave   string
	Modelo  string
	HTTP    *http.Client
}

func (o *OpenAI) cliente() *http.Client {
	if o.HTTP != nil {
		return o.HTTP
	}
	return &http.Client{Timeout: 120 * time.Second}
}

func (o *OpenAI) base() string {
	b := strings.TrimRight(o.BaseURL, "/")
	if b == "" {
		b = "https://api.deepseek.com"
	}
	return b
}

func (o *OpenAI) Extrair(ctx context.Context, imagem []byte, mime string) (Resultado, error) {
	if o.Chave == "" {
		return Resultado{}, fmt.Errorf("configure a chave da API em Configurações")
	}
	if o.Modelo == "" {
		return Resultado{}, fmt.Errorf("configure o modelo (ex.: deepseek-flash) em Configurações")
	}
	corpo := map[string]any{
		"model":           o.Modelo,
		"temperature":     0,
		"response_format": map[string]any{"type": "json_object"},
		"messages": []any{
			map[string]any{"role": "system", "content": prompt},
			map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "text", "text": "Extraia os dados desta nota fiscal."},
				map[string]any{"type": "image_url", "image_url": map[string]any{
					"url": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(imagem),
				}},
			}},
		},
	}
	dados, err := json.Marshal(corpo)
	if err != nil {
		return Resultado{}, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", o.base()+"/chat/completions", bytes.NewReader(dados))
	if err != nil {
		return Resultado{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+o.Chave)
	resp, err := o.cliente().Do(req)
	if err != nil {
		return Resultado{}, fmt.Errorf("não consegui falar com a API: %w", err)
	}
	defer resp.Body.Close()
	bruto, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return Resultado{}, err
	}
	if resp.StatusCode != 200 {
		return Resultado{}, fmt.Errorf("a API respondeu %d: %s", resp.StatusCode, trecho(bruto))
	}
	var estrutura struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(bruto, &estrutura); err != nil {
		return Resultado{}, fmt.Errorf("resposta inesperada da API: %w", err)
	}
	if len(estrutura.Choices) == 0 {
		return Resultado{}, fmt.Errorf("a API não devolveu conteúdo; tente outra foto")
	}
	return decodificarJSON(estrutura.Choices[0].Message.Content)
}

// TestarChaveOpenAI valida a chave listando os modelos do endpoint.
func TestarChaveOpenAI(ctx context.Context, baseURL, chave string) error {
	if chave == "" {
		return fmt.Errorf("informe a chave da API")
	}
	b := strings.TrimRight(baseURL, "/")
	if b == "" {
		b = "https://api.deepseek.com"
	}
	req, err := http.NewRequestWithContext(ctx, "GET", b+"/models", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+chave)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("não consegui falar com a API: %w", err)
	}
	defer resp.Body.Close()
	bruto, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return fmt.Errorf("a API respondeu %d: %s", resp.StatusCode, trecho(bruto))
	}
	return nil
}