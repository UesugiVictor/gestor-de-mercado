package extracao

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Um servidor que redireciona para outro host: com a política naoSeguirRedirect,
// a chave nunca chega ao segundo servidor.
func TestRedirectNaoRepassaChave(t *testing.T) {
	var chegouNoDestino bool
	destino := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chegouNoDestino = true
		w.WriteHeader(200)
	}))
	defer destino.Close()
	origem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destino.URL, http.StatusFound)
	}))
	defer origem.Close()

	for _, cliente := range []*http.Client{(&Gemini{}).cliente(), (&OpenAI{}).cliente()} {
		if cliente.CheckRedirect == nil {
			t.Fatal("cliente sem política de redirect: a chave poderia ser repassada a outro host")
		}
		req, _ := http.NewRequestWithContext(context.Background(), "GET", origem.URL, nil)
		req.Header.Set("x-goog-api-key", "chave-secreta")
		req.Header.Set("Authorization", "Bearer chave-secreta")
		resp, err := cliente.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("esperava o 302 original, veio %d", resp.StatusCode)
		}
	}
	if chegouNoDestino {
		t.Fatal("o redirect foi seguido: a chave teria vazado para o outro host")
	}
}

func TestValidarBaseURL(t *testing.T) {
	casos := []struct {
		url  string
		ok   bool
	}{
		{"", true},
		{"https://api.deepseek.com", true},
		{"https://dashscope-intl.aliyuncs.com/compatible-mode/v1", true},
		{"http://localhost:8080/v1", true},
		{"http://127.0.0.1:11434/v1", true},
		{"http://api.deepseek.com", false},        // chave em texto puro na rede
		{"http://evil.example.com", false},
		{"https://", false},
		{"nota-url", false},
	}
	for _, c := range casos {
		err := ValidarBaseURL(c.url)
		if (err == nil) != c.ok {
			t.Errorf("ValidarBaseURL(%q) = %v, esperava ok=%v", c.url, err, c.ok)
		}
	}
}