package extracao

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

const respostaModelo = `{"store_name":"Mercado Teste","cnpj":"","purchased_at":"2026-12-10 18:30",
"items":[{"name":"LEIT INT PIRAC 1L","quantity":2,"unit":"un","unit_price_cents":520,"total_cents":1040,"ean":""},
{"name":"BANANA PRATA","quantity":0.35,"unit":"kg","unit_price_cents":800,"total_cents":0,"ean":""}],
"total_cents":1320,"payment_method":"débito","access_key":"3126 1200 0000 0000 0000 0000 0000 0000 0000 0000 0000"}`

func TestGeminiExtrair(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "chave-teste" {
			w.WriteHeader(401)
			return
		}
		var corpo map[string]any
		json.NewDecoder(r.Body).Decode(&corpo)
		if corpo["generationConfig"] == nil {
			t.Error("generationConfig ausente")
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{map[string]any{
				"content": map[string]any{"parts": []any{map[string]any{"text": respostaModelo}}},
			}},
		})
	}))
	defer srv.Close()

	g := &Gemini{Chave: "chave-teste", Modelo: "teste"}
	// Aponta o cliente para o servidor de teste via transporte que reescreve a URL.
	g.HTTP = &http.Client{Transport: rewrite{srv.URL}}
	res, err := g.Extrair(context.Background(), []byte("foto-falsa"), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if res.NomeLoja != "Mercado Teste" || len(res.Itens) != 2 {
		t.Fatalf("resultado errado: %+v", res)
	}
	if res.Itens[1].TotalCentavos != 280 { // 0,35 kg × 800 = 280, recalculado
		t.Fatalf("total do item pesado = %d, esperava 280", res.Itens[1].TotalCentavos)
	}
	if res.Data != "2026-12-10T18:30" {
		t.Fatalf("data não normalizada: %q", res.Data)
	}
	if len(res.ChaveAcesso) != 44 {
		t.Fatalf("chave de acesso = %q, esperava 44 dígitos", res.ChaveAcesso)
	}
}

func TestOpenAIExtrairComCercas(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer chave-teste" {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{"content": "```json\n" + respostaModelo + "\n```"},
			}},
		})
	}))
	defer srv.Close()

	o := &OpenAI{BaseURL: srv.URL, Chave: "chave-teste", Modelo: "deepseek-flash"}
	res, err := o.Extrair(context.Background(), []byte("foto-falsa"), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if res.TotalCentavos != 1320 || len(res.Itens) != 2 {
		t.Fatalf("resultado errado: %+v", res)
	}
}

func TestClassificarGemini(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{map[string]any{
				"content": map[string]any{"parts": []any{map[string]any{
					"text": `{"sugestoes":[{"nome":"BANANA PRATA KG","categoria_id":1,"produto_id":0,"nome_produto":"Banana Prata (kg)"},{"nome":"LEIT INT PIRAC 1L","categoria_id":3,"produto_id":7,"nome_produto":""}]}`,
				}}},
			}},
		})
	}))
	defer srv.Close()

	g := &Gemini{Chave: "chave-teste", Modelo: "teste", HTTP: &http.Client{Transport: rewrite{srv.URL}}}
	sug, err := g.Classificar(context.Background(), PedidoClassificacao{
		Categorias: []CategoriaRef{{ID: 1, Nome: "Hortifruti"}, {ID: 3, Nome: "Laticínios e Frios"}},
		Produtos:   []ProdutoRef{{ID: 7, Nome: "Leite Integral 1L"}},
		Itens:      []string{"BANANA PRATA KG", "LEIT INT PIRAC 1L"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sug) != 2 || sug[0].CategoriaID != 1 || sug[1].ProdutoID != 7 {
		t.Fatalf("sugestões erradas: %+v", sug)
	}
}

func TestClassificarOpenAICercas(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{"content": "```json\n{\"sugestoes\":[{\"nome\":\"SABAO OMO 1KG\",\"categoria_id\":7,\"produto_id\":0,\"nome_produto\":\"Sabão Omo 1kg\"}]}\n```"},
			}},
		})
	}))
	defer srv.Close()

	o := &OpenAI{BaseURL: srv.URL, Chave: "chave-teste", Modelo: "deepseek-flash"}
	sug, err := o.Classificar(context.Background(), PedidoClassificacao{Itens: []string{"SABAO OMO 1KG"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(sug) != 1 || sug[0].CategoriaID != 7 {
		t.Fatalf("sugestões erradas: %+v", sug)
	}
}

func TestErroSemChave(t *testing.T) {
	g := &Gemini{}
	if _, err := g.Extrair(context.Background(), nil, "image/jpeg"); err == nil {
		t.Fatal("esperava erro sem chave")
	}
	o := &OpenAI{Modelo: "x"}
	if _, err := o.Extrair(context.Background(), nil, "image/jpeg"); err == nil {
		t.Fatal("esperava erro sem chave")
	}
}

// rewrite manda toda request para o servidor de teste, preservando método/corpo/headers.
type rewrite struct{ destino string }

func (rw rewrite) RoundTrip(r *http.Request) (*http.Response, error) {
	nova := r.Clone(r.Context())
	alvo, _ := r.URL.Parse(rw.destino + r.URL.Path)
	nova.URL = alvo
	nova.RequestURI = ""
	return http.DefaultTransport.RoundTrip(nova)
}