package extracao

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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

type GrupoRef struct {
	ID        int64  `json:"id"`
	Nome      string `json:"nome"`
	Categoria int64  `json:"categoria_id"`
	Unidade   string `json:"unidade_base"`
}

type PedidoClassificacao struct {
	Categorias []CategoriaRef `json:"categorias"`
	Grupos     []GrupoRef     `json:"grupos"`
	Produtos   []ProdutoRef   `json:"produtos"`
	Itens      []string       `json:"itens"`
}

type Sugestao struct {
	Nome        string  `json:"nome"`
	CategoriaID int64   `json:"categoria_id"`
	GrupoID     int64   `json:"grupo_id"`
	NomeGrupo   string  `json:"nome_grupo"`
	Essencial   *bool   `json:"essencial,omitempty"`
	ProdutoID   int64   `json:"produto_id"`
	NomeProduto string  `json:"nome_produto"`
	PackSize    float64 `json:"pack_size"`
	PackUnit    string  `json:"pack_unit"`
}

type Classificador interface {
	Classificar(ctx context.Context, pedido PedidoClassificacao) ([]Sugestao, Uso, error)
}

// Uso são os tokens que a API reportou — base do orçamento mensal.
type Uso struct {
	TokensEntrada int64 `json:"tokens_entrada"`
	TokensSaida   int64 `json:"tokens_saida"`
}

// Tetos por chamada com folga: 60 nomes × ~45 tokens de JSON ≈ 2700 tokens de saída,
// contra 8192 permitidos (~3×). Entrada típica ~4-5k tokens contra 1M de contexto.
// Se ainda assim truncar, o finishReason MAX_TOKENS/length vira erro explícito na tela.
const maxTokensSaida = 8192
const maxNomesPorChamada = 60

const promptClassificacao = `Você classifica itens de notas fiscais de supermercado brasileiras. Receberá um JSON com:
- categorias: lista {id, nome} das categorias do usuário
- grupos: lista {id, nome, categoria_id, unidade_base} dos itens genéricos (famílias) já conhecidos
- produtos: lista {id, nome} dos produtos (SKUs/marcas) já conhecidos
- itens: nomes crus e abreviados como impressos na nota
Para CADA item, devolva:
- categoria_id: o id da categoria mais adequada; se nenhuma servir, use a categoria "Outros".
- grupo_id: o id de um item genérico da lista grupos (ex.: "Leite Integral", "Café Torrado", "Arroz Branco", "Peito de Frango", "Sabão Líquido") — sem marca e sem tamanho. Se não existir em grupos, devolva grupo_id 0 e preencha nome_grupo.
- nome_grupo: se grupo_id for 0, um nome curto genérico em português, sem marca e sem peso/volume (ex.: "Café Torrado", "Leite Integral"); se grupo_id > 0, devolva "".
- essencial: true para alimentação básica, hortifruti, carnes comuns, limpeza e higiene essenciais; false para doces, chocolates, salgadinhos, refrigerantes, bebidas alcoólicas, sobremesas, conveniências/indulgências.
- produto_id: o id de um produto da lista SOMENTE se for o mesmo produto (mesma marca, variante e tamanho). Ex.: "LEIT INT PIRAC 1L" é "Leite Piracanjuba Integral 1L". Tamanhos diferentes (1L vs 200ml), marcas diferentes ou variantes diferentes (integral vs desnatado) NÃO são o mesmo produto → produto_id 0.
- nome_produto: se produto_id for 0, sugira um nome canônico legível com marca/tamanho quando dedutíveis (ex.: "Banana Prata (kg)"); se produto_id > 0, devolva "".
- pack_size e pack_unit: se o item for vendido em embalagem com conteúdo líquido identificável no nome, informe o conteúdo (ex.: "CAFÉ PILÃO 500G" → pack_size 500, pack_unit "g"; "LEITE PIRAC 1L" → pack_size 1, pack_unit "L"; "PAPEL HIG 12UN" → pack_size 12, pack_unit "un"). Para itens pesados na balança (KG) ou sem tamanho identificável, devolva pack_size 0 e pack_unit "".
Responda SOMENTE com JSON: {"sugestoes":[{"nome":"<nome cru>","categoria_id":0,"grupo_id":0,"nome_grupo":"","essencial":true,"produto_id":0,"nome_produto":"","pack_size":0,"pack_unit":""}]}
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
						"grupo_id":     map[string]any{"type": "integer"},
						"nome_grupo":   map[string]any{"type": "string"},
						"essencial":    map[string]any{"type": "boolean"},
						"produto_id":   map[string]any{"type": "integer"},
						"nome_produto": map[string]any{"type": "string"},
						"pack_size":    map[string]any{"type": "number"},
						"pack_unit":    map[string]any{"type": "string"},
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

func (g *Gemini) Classificar(ctx context.Context, pedido PedidoClassificacao) ([]Sugestao, Uso, error) {
	if g.Chave == "" {
		return nil, Uso{}, fmt.Errorf("configure a chave da API Gemini em Configurações")
	}
	entrada, err := json.Marshal(pedido)
	if err != nil {
		return nil, Uso{}, err
	}
	corpo := map[string]any{
		"contents": []any{map[string]any{
			"parts": []any{map[string]any{"text": promptClassificacao + "\n\n" + string(entrada)}},
		}},
		"generationConfig": map[string]any{
			"temperature":      0,
			"maxOutputTokens":  maxTokensSaida,
			"responseMimeType": "application/json",
			"responseSchema":   esquemaClassificacao(),
		},
	}
	dados, err := json.Marshal(corpo)
	if err != nil {
		return nil, Uso{}, err
	}
	url := "https://generativelanguage.googleapis.com/v1beta/models/" + g.modelo() + ":generateContent"
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(dados))
	if err != nil {
		return nil, Uso{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", g.Chave)
	resp, err := g.cliente().Do(req)
	if err != nil {
		return nil, Uso{}, fmt.Errorf("não consegui falar com o Gemini: %w", err)
	}
	defer resp.Body.Close()
	bruto, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, Uso{}, err
	}
	if resp.StatusCode != 200 {
		return nil, Uso{}, fmt.Errorf("Gemini respondeu %d: %s", resp.StatusCode, trecho(bruto))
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
		UsageMetadata struct {
			PromptTokenCount     int64 `json:"promptTokenCount"`
			CandidatesTokenCount int64 `json:"candidatesTokenCount"`
			ThoughtsTokenCount   int64 `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(bruto, &estrutura); err != nil {
		return nil, Uso{}, fmt.Errorf("resposta inesperada do Gemini: %w", err)
	}
	// Thinking é cobrado como saída: entra no orçamento junto com o JSON visível.
	uso := Uso{TokensEntrada: estrutura.UsageMetadata.PromptTokenCount,
		TokensSaida: estrutura.UsageMetadata.CandidatesTokenCount + estrutura.UsageMetadata.ThoughtsTokenCount}
	if len(estrutura.Candidates) > 0 && estrutura.Candidates[0].FinishReason == "MAX_TOKENS" {
		return nil, uso, fmt.Errorf("resposta truncada pelo teto de tokens (MAX_TOKENS)")
	}
	if len(estrutura.Candidates) == 0 || len(estrutura.Candidates[0].Content.Parts) == 0 {
		return nil, uso, fmt.Errorf("o Gemini não devolveu sugestões")
	}
	var texto string
	for _, p := range estrutura.Candidates[0].Content.Parts {
		texto += p.Text
	}
	if uso.TokensEntrada == 0 && uso.TokensSaida == 0 {
		uso = estimarUso(len(dados), len(texto))
	}
	sug, err := decodificarSugestoes(texto)
	return sug, uso, err
}

func (o *OpenAI) Classificar(ctx context.Context, pedido PedidoClassificacao) ([]Sugestao, Uso, error) {
	if o.Chave == "" {
		return nil, Uso{}, fmt.Errorf("configure a chave da API em Configurações")
	}
	if o.Modelo == "" {
		return nil, Uso{}, fmt.Errorf("configure o modelo em Configurações")
	}
	entrada, err := json.Marshal(pedido)
	if err != nil {
		return nil, Uso{}, err
	}
	corpo := map[string]any{
		"model":           o.Modelo,
		"temperature":     0,
		"max_tokens":      maxTokensSaida,
		"response_format": map[string]any{"type": "json_object"},
		"messages": []any{
			map[string]any{"role": "system", "content": promptClassificacao},
			map[string]any{"role": "user", "content": string(entrada)},
		},
	}
	dados, err := json.Marshal(corpo)
	if err != nil {
		return nil, Uso{}, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", o.base()+"/chat/completions", bytes.NewReader(dados))
	if err != nil {
		return nil, Uso{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+o.Chave)
	resp, err := o.cliente().Do(req)
	if err != nil {
		return nil, Uso{}, fmt.Errorf("não consegui falar com a API: %w", err)
	}
	defer resp.Body.Close()
	bruto, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, Uso{}, err
	}
	if resp.StatusCode != 200 {
		return nil, Uso{}, fmt.Errorf("a API respondeu %d: %s", resp.StatusCode, trecho(bruto))
	}
	var estrutura struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(bruto, &estrutura); err != nil {
		return nil, Uso{}, fmt.Errorf("resposta inesperada da API: %w", err)
	}
	uso := Uso{TokensEntrada: estrutura.Usage.PromptTokens, TokensSaida: estrutura.Usage.CompletionTokens}
	if len(estrutura.Choices) > 0 && estrutura.Choices[0].FinishReason == "length" {
		return nil, uso, fmt.Errorf("resposta truncada pelo teto de tokens (length)")
	}
	if len(estrutura.Choices) == 0 {
		return nil, uso, fmt.Errorf("a API não devolveu sugestões")
	}
	if uso.TokensEntrada == 0 && uso.TokensSaida == 0 {
		uso = estimarUso(len(dados), len(estrutura.Choices[0].Message.Content))
	}
	sug, err := decodificarSugestoes(estrutura.Choices[0].Message.Content)
	return sug, uso, err
}

// estimarUso é o fallback quando o endpoint não reporta usage (~4 bytes por token):
// sem ele a chamada ficaria invisível no orçamento mensal.
func estimarUso(entradaBytes, saidaBytes int) Uso {
	return Uso{TokensEntrada: int64(entradaBytes / 4), TokensSaida: int64(saidaBytes / 4)}
}
