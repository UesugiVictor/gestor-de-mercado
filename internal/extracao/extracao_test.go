package extracao

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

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
	sug, _, err := g.Classificar(context.Background(), PedidoClassificacao{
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
	sug, _, err := o.Classificar(context.Background(), PedidoClassificacao{Itens: []string{"SABAO OMO 1KG"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(sug) != 1 || sug[0].CategoriaID != 7 {
		t.Fatalf("sugestões erradas: %+v", sug)
	}
}

func TestErroSemChave(t *testing.T) {
	g := &Gemini{}
	if _, _, err := g.Classificar(context.Background(), PedidoClassificacao{Itens: []string{"X"}}); err == nil {
		t.Fatal("esperava erro sem chave")
	}
	o := &OpenAI{Modelo: "x"}
	if _, _, err := o.Classificar(context.Background(), PedidoClassificacao{Itens: []string{"X"}}); err == nil {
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

func TestGeminiUsoSomaThinking(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{map[string]any{
				"content": map[string]any{"parts": []any{map[string]any{"text": `{"sugestoes":[]}`}}},
			}},
			"usageMetadata": map[string]any{"promptTokenCount": 100, "candidatesTokenCount": 50, "thoughtsTokenCount": 70},
		})
	}))
	defer srv.Close()
	g := &Gemini{Chave: "k", Modelo: "teste", HTTP: &http.Client{Transport: rewrite{srv.URL}}}
	_, uso, err := g.Classificar(context.Background(), PedidoClassificacao{Itens: []string{"X"}})
	if err != nil {
		t.Fatal(err)
	}
	if uso.TokensEntrada != 100 || uso.TokensSaida != 120 {
		t.Fatalf("uso = %+v, esperava entrada 100 / saída 120 (50 + 70 de thinking)", uso)
	}
}

func TestUsoEstimadoQuandoAPINaoReportaUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{map[string]any{
				"content": map[string]any{"parts": []any{map[string]any{"text": `{"sugestoes":[{"nome":"X","categoria_id":1,"produto_id":0}]}`}}},
			}},
		})
	}))
	defer srv.Close()
	g := &Gemini{Chave: "k", Modelo: "teste", HTTP: &http.Client{Transport: rewrite{srv.URL}}}
	_, uso, err := g.Classificar(context.Background(), PedidoClassificacao{Itens: []string{"X"}})
	if err != nil {
		t.Fatal(err)
	}
	if uso.TokensEntrada == 0 || uso.TokensSaida == 0 {
		t.Fatalf("chamada Gemini invisível no orçamento: %+v", uso)
	}
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": `{"sugestoes":[{"nome":"X","categoria_id":1,"produto_id":0}]}`}}},
		})
	}))
	defer srv2.Close()
	o := &OpenAI{BaseURL: srv2.URL, Chave: "k", Modelo: "m"}
	_, uso2, err := o.Classificar(context.Background(), PedidoClassificacao{Itens: []string{"X"}})
	if err != nil {
		t.Fatal(err)
	}
	if uso2.TokensEntrada == 0 || uso2.TokensSaida == 0 {
		t.Fatalf("chamada OpenAI-compatível invisível no orçamento: %+v", uso2)
	}
}
