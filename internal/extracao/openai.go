package extracao

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
	return &http.Client{Timeout: 120 * time.Second, CheckRedirect: naoSeguirRedirect}
}

// ValidarBaseURL exige https para a chave não trafegar em texto puro.
// http só é aceito em loopback (proxy local do próprio usuário).
func ValidarBaseURL(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil // vazio = usa o padrão (https)
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return fmt.Errorf("URL base inválida: %q", raw)
	}
	if u.Scheme == "https" {
		return nil
	}
	h := u.Hostname()
	if u.Scheme == "http" && (h == "localhost" || h == "127.0.0.1" || h == "::1") {
		return nil
	}
	return fmt.Errorf("a URL base precisa ser https (http só para localhost): %q", raw)
}

func (o *OpenAI) base() string {
	b := strings.TrimRight(o.BaseURL, "/")
	if b == "" {
		b = "https://api.deepseek.com"
	}
	return b
}

// TestarChaveOpenAI valida a chave listando os modelos do endpoint.
func TestarChaveOpenAI(ctx context.Context, baseURL, chave string) error {
	if chave == "" {
		return fmt.Errorf("informe a chave da API")
	}
	if err := ValidarBaseURL(baseURL); err != nil {
		return err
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
	resp, err := (&http.Client{Timeout: 30 * time.Second, CheckRedirect: naoSeguirRedirect}).Do(req)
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
