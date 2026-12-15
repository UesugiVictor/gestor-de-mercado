// Package config guarda as preferências em config.json (0600) na pasta de dados.
// A chave de API fica aqui, nunca no banco nem em exportações.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type Config struct {
	Provedor string `json:"provedor"` // "gemini" ou "openai" (OpenAI-compatível: DeepSeek, Qwen, OpenAI…)
	Modelo   string `json:"modelo"`
	ChaveAPI string `json:"chave_api"`
	BaseURL  string `json:"base_url"` // só para o provedor openai
	// Orçamento de IA: a única chamada permitida é a classificação (texto). Ao estourar o
	// orçamento do mês, as sugestões param até o mês seguinte; o resto do app continua.
	OrcamentoMensalUSD float64 `json:"orcamento_mensal_usd"`
	IADesligada        bool    `json:"ia_desligada"`
	// Cotação só para EXIBIR a estimativa em reais (a conta Google cobra em BRL na taxa
	// dela + impostos); o orçamento interno continua em US$.
	CotacaoDolarBRL float64 `json:"cotacao_dolar_brl"`
}

func Padrao() Config {
	return Config{
		Provedor:           "gemini",
		Modelo:             "gemini-flash-latest",
		BaseURL:            "https://api.deepseek.com",
		OrcamentoMensalUSD: 2.0,
		CotacaoDolarBRL:    5.5,
	}
}

func Carregar(pasta string) (Config, error) {
	c := Padrao()
	dados, err := os.ReadFile(filepath.Join(pasta, "config.json"))
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(dados, &c); err != nil {
		return c, err
	}
	if c.Provedor == "" {
		c.Provedor = "gemini"
	}
	if c.OrcamentoMensalUSD <= 0 {
		c.OrcamentoMensalUSD = 2.0
	}
	if c.CotacaoDolarBRL <= 0 {
		c.CotacaoDolarBRL = 5.5
	}
	return c, nil
}

func Salvar(pasta string, c Config) error {
	if err := os.MkdirAll(pasta, 0700); err != nil {
		return err
	}
	dados, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	caminho := filepath.Join(pasta, "config.json")
	if err := os.WriteFile(caminho, dados, 0600); err != nil {
		return err
	}
	// WriteFile não muda a permissão de arquivo já existente: garante 0600 sempre.
	return os.Chmod(caminho, 0600)
}