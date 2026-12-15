package extracao

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Classificação por IA (PLANO.md §5, passo 3): só texto, sem foto — barato.
// Vale para qualquer origem dos itens, inclusive QR/SEFAZ (nomes também vêm abreviados).
// O resultado é SUGESTÃO: a revisão mostra o selo "IA" e o usuário confirma ou corrige.

type CategoriaRef struct {
	ID   int64  `json:"id"`
	Nome string `json:"nome"`
}

type ProdutoRef struct {
	ID   int64  `json:"id"`
	Nome string `json:"nome"`
}

type PedidoClassificacao struct {
	Categorias []CategoriaRef `json:"categorias"`
	Produtos   []ProdutoRef   `json:"produtos"`
	Itens      []string       `json:"itens"`
}

type Sugestao struct {
	Nome        string `json:"nome"`
	CategoriaID int64  `json:"categoria_id"`
	ProdutoID   int64  `json:"produto_id"`
	NomeProduto string `json:"nome_produto"`
}

type Classificador interface {
	Classificar(ctx context.Context, pedido PedidoClassificacao) ([]Sugestao, error)
}

const promptClassificacao = `Você classifica itens de notas fiscais de supermercado brasileiras. Receberá um JSON com:
- categorias: lista {id, nome} das categorias do usuário
- produtos: lista {id, nome} dos produtos já conhecidos
- itens: nomes crus e abreviados como impressos na nota
Para CADA item, devolva:
- categoria_id: o id da categoria mais adequada; se nenhuma servir, use a categoria "Outros".
- produto_id: o id de um produto da lista SOMENTE se for o mesmo produto (mesma marca, variante e tamanho). Ex.: "LEIT INT PIRAC 1L" é "Leite Piracanjuba Integral 1L". Tamanhos diferentes (1L vs 200ml), marcas diferentes ou variantes diferentes (integral vs desnatado) NÃO são o mesmo produto → produto_id 0.
- nome_produto: se produto_id for 0, sugira um nome canônico legível com marca/tamanho quando dedutíveis (ex.: "Banana Prata (kg)"); se produto_id > 0, devolva "".
Responda SOMENTE com JSON: {"sugestoes":[{"nome":"<nome cru>","categoria_id":0,"produto_id":0,"nome_produto":""}]}
Nunca invente ids que não estejam nas listas. Na dúvida entre produtos, prefira produto_id 0.`

func esquemaClassificacao() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"sugestoes": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"nome":         map[string]any{"type": "string"},
						"categoria_id": map[string]any{"type": "integer"},
						"produto_id":   map[string]any{"type": "integer"},
						"nome_produto": map[string]any{"type": "string"},
					},
					"required": []string{"nome", "categoria_id", "produto_id"},
				},
			},
		},
		"required": []string{"sugestoes"},
	}
}

func decodificarSugestoes(texto string) ([]Sugestao, error) {
	texto = limparCercas(texto)
	var corpo struct {
		Sugestoes []Sugestao `json:"sugestoes"`
	}
	if err := json.Unmarshal([]byte(texto), &corpo); err != nil {
		return nil, fmt.Errorf("a resposta da IA não é o JSON de sugestões esperado: %w", err)
	}
	return corpo.Sugestoes, nil
}

func (g *Gemini) Classificar(ctx context.Context, pedido PedidoClassificacao) ([]Sugestao, error) {
	if g.Chave == "" {
		return nil, fmt.Errorf("configure a chave da API Gemini em Configurações")
	}
	entrada, err := json.Marshal(pedido)
	if err != nil {
		return nil, err
	}
	corpo := map[string]any{
		"contents": []any{map[string]any{
			"parts": []any{map[string]any{"text": promptClassificacao + "\n\n" + string(entrada)}},
		}},
		"generationConfig": map[string]any{
			"temperature":      0,
			"responseMimeType": "application/json",
			"responseSchema":   esquemaClassificacao(),
		},
	}
	dados, err := json.Marshal(corpo)
	if err != nil {
		return nil, err
	}
	url := "https://generativelanguage.googleapis.com/v1beta/models/" + g.modelo() + ":generateContent"
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(dados))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", g.Chave)
	resp, err := g.cliente().Do(req)
	if err != nil {
		return nil, fmt.Errorf("não consegui falar com o Gemini: %w", err)
	}
	defer resp.Body.Close()
	bruto, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Gemini respondeu %d: %s", resp.StatusCode, trecho(bruto))
	}
	var estrutura struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(bruto, &estrutura); err != nil {
		return nil, fmt.Errorf("resposta inesperada do Gemini: %w", err)
	}
	if len(estrutura.Candidates) == 0 || len(estrutura.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("o Gemini não devolveu sugestões")
	}
	var texto string
	for _, p := range estrutura.Candidates[0].Content.Parts {
		texto += p.Text
	}
	return decodificarSugestoes(texto)
}

func (o *OpenAI) Classificar(ctx context.Context, pedido PedidoClassificacao) ([]Sugestao, error) {
	if o.Chave == "" {
		return nil, fmt.Errorf("configure a chave da API em Configurações")
	}
	if o.Modelo == "" {
		return nil, fmt.Errorf("configure o modelo em Configurações")
	}
	entrada, err := json.Marshal(pedido)
	if err != nil {
		return nil, err
	}
	corpo := map[string]any{
		"model":           o.Modelo,
		"temperature":     0,
		"response_format": map[string]any{"type": "json_object"},
		"messages": []any{
			map[string]any{"role": "system", "content": promptClassificacao},
			map[string]any{"role": "user", "content": string(entrada)},
		},
	}
	dados, err := json.Marshal(corpo)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", o.base()+"/chat/completions", bytes.NewReader(dados))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+o.Chave)
	resp, err := o.cliente().Do(req)
	if err != nil {
		return nil, fmt.Errorf("não consegui falar com a API: %w", err)
	}
	defer resp.Body.Close()
	bruto, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("a API respondeu %d: %s", resp.StatusCode, trecho(bruto))
	}
	var estrutura struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(bruto, &estrutura); err != nil {
		return nil, fmt.Errorf("resposta inesperada da API: %w", err)
	}
	if len(estrutura.Choices) == 0 {
		return nil, fmt.Errorf("a API não devolveu sugestões")
	}
	return decodificarSugestoes(estrutura.Choices[0].Message.Content)
}

// SanitizarNomes normaliza para casar a resposta da IA com os itens (mesma regra dos aliases).
func SanitizarNomes(s string) string {
	return strings.Join(strings.Fields(strings.ToUpper(s)), " ")
}