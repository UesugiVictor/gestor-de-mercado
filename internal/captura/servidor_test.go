package captura

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

const tokenTeste = "abc123"

func iniciarTeste(t *testing.T, aoReceber ReceptorFunc) *Servidor {
	t.Helper()
	s, err := Iniciar(0, tokenTeste, aoReceber) // porta 0 = efêmera, só 127.0.0.1
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Fechar(ctx)
	})
	return s
}

func urlAPI(s *Servidor) string { return fmt.Sprintf("http://127.0.0.1:%d/api/captura", s.Porta()) }

func post(t *testing.T, s *Servidor, token, corpo string) *http.Response {
	t.Helper()
	req, err := http.NewRequest("POST", urlAPI(s), strings.NewReader(corpo))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-Gestor-Token", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestTokenAusenteOuInvalido(t *testing.T) {
	s := iniciarTeste(t, func(html, url string) (int64, string, error) {
		t.Error("callback não deveria rodar sem token válido")
		return 0, "", nil
	})
	for _, token := range []string{"", "errado"} {
		resp := post(t, s, token, `{"html":"<html>x</html>"}`)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("token %q: status = %d, esperava 401", token, resp.StatusCode)
		}
		var corpo map[string]string
		if err := json.NewDecoder(resp.Body).Decode(&corpo); err != nil || corpo["erro"] != "token inválido" {
			t.Errorf("corpo do 401: %v %v", corpo, err)
		}
	}
}

func TestOptionsCorsEPrivateNetwork(t *testing.T) {
	s := iniciarTeste(t, func(html, url string) (int64, string, error) { return 0, "", nil })
	req, _ := http.NewRequest("OPTIONS", urlAPI(s), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("OPTIONS: status = %d, esperava 204", resp.StatusCode)
	}
	for cab, valor := range map[string]string{
		"Access-Control-Allow-Origin":          "*",
		"Access-Control-Allow-Methods":         "POST, OPTIONS",
		"Access-Control-Allow-Headers":         "Content-Type, X-Gestor-Token",
		"Access-Control-Allow-Private-Network": "true",
	} {
		if got := resp.Header.Get(cab); got != valor {
			t.Errorf("%s = %q, esperava %q", cab, got, valor)
		}
	}
}

func TestMetodoGetRejeitado(t *testing.T) {
	s := iniciarTeste(t, func(html, url string) (int64, string, error) { return 0, "", nil })
	resp, err := http.Get(urlAPI(s))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET: status = %d, esperava 405", resp.StatusCode)
	}
}

func TestRotaDesconhecida404(t *testing.T) {
	s := iniciarTeste(t, func(html, url string) (int64, string, error) { return 0, "", nil })
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/outra", s.Porta()))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("rota desconhecida: status = %d, esperava 404", resp.StatusCode)
	}
}

func TestCorpoAcimaDe8MB(t *testing.T) {
	s := iniciarTeste(t, func(html, url string) (int64, string, error) {
		t.Error("callback não deveria rodar com corpo gigante")
		return 0, "", nil
	})
	corpo := `{"html":"` + strings.Repeat("a", 9<<20) + `"}`
	resp := post(t, s, tokenTeste, corpo)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("corpo > 8 MB: status = %d, esperava 400", resp.StatusCode)
	}
}

func TestHTMLVazio(t *testing.T) {
	s := iniciarTeste(t, func(html, url string) (int64, string, error) {
		t.Error("callback não deveria rodar com HTML vazio")
		return 0, "", nil
	})
	resp := post(t, s, tokenTeste, `{"html":"   "}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("HTML vazio: status = %d, esperava 400", resp.StatusCode)
	}
	var corpo map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&corpo); err != nil || corpo["erro"] != "HTML vazio" {
		t.Fatalf("corpo do 400: %v %v", corpo, err)
	}
}

func TestPostValidoChamaCallback(t *testing.T) {
	var htmlRecebido, urlRecebida string
	s := iniciarTeste(t, func(html, url string) (int64, string, error) {
		htmlRecebido, urlRecebida = html, url
		return 42, "confira a data", nil
	})
	resp := post(t, s, tokenTeste, `{"html":"<html>nota</html>","url":"https://portalsped.fazenda.mg.gov.br/x"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST válido: status = %d, esperava 200", resp.StatusCode)
	}
	var corpo struct {
		OK       bool   `json:"ok"`
		CompraID int64  `json:"compra_id"`
		Aviso    string `json:"aviso"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&corpo); err != nil {
		t.Fatal(err)
	}
	if !corpo.OK || corpo.CompraID != 42 || corpo.Aviso != "confira a data" {
		t.Fatalf("resposta: %+v", corpo)
	}
	if htmlRecebido != "<html>nota</html>" || urlRecebida != "https://portalsped.fazenda.mg.gov.br/x" {
		t.Fatalf("callback recebeu %q / %q", htmlRecebido, urlRecebida)
	}
}

func TestURLForaDeGovBrDescartada(t *testing.T) {
	var urlRecebida string
	s := iniciarTeste(t, func(html, url string) (int64, string, error) {
		urlRecebida = url
		return 7, "", nil
	})
	resp := post(t, s, tokenTeste, `{"html":"<html>nota</html>","url":"https://evil.example.com/x"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("HTML válido com URL ruim: status = %d, esperava 200 (URL descartada)", resp.StatusCode)
	}
	if urlRecebida != "" {
		t.Fatalf("URL fora de .gov.br não foi descartada: %q", urlRecebida)
	}
}

func TestErroDoCallbackVira422(t *testing.T) {
	s := iniciarTeste(t, func(html, url string) (int64, string, error) {
		return 0, "", fmt.Errorf("esta nota já foi importada")
	})
	resp := post(t, s, tokenTeste, `{"html":"<html>nota</html>"}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("erro do callback: status = %d, esperava 422", resp.StatusCode)
	}
	var corpo map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&corpo); err != nil || corpo["erro"] != "esta nota já foi importada" {
		t.Fatalf("corpo do 422: %v %v", corpo, err)
	}
}

func TestAtualizarToken(t *testing.T) {
	s := iniciarTeste(t, func(html, url string) (int64, string, error) { return 1, "", nil })
	s.AtualizarToken("novo-token")
	if resp := post(t, s, tokenTeste, `{"html":"<html>x</html>"}`); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("token antigo deveria falhar: %d", resp.StatusCode)
	}
	if resp := post(t, s, "novo-token", `{"html":"<html>x</html>"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("token novo deveria valer: %d", resp.StatusCode)
	}
}

func TestPortaOcupadaDevolveErro(t *testing.T) {
	s := iniciarTeste(t, func(html, url string) (int64, string, error) { return 0, "", nil })
	if _, err := Iniciar(s.Porta(), tokenTeste, nil); err == nil {
		t.Fatal("porta ocupada deveria devolver erro, não derrubar o app")
	}
}
