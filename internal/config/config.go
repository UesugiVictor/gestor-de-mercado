// Package config guarda as preferências em config.json (0600) na pasta de dados.
// A chave de API fica aqui, nunca no banco nem em exportações.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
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
	// Captura rápida do navegador: listener só em 127.0.0.1; o token autentica o
	// bookmarklet (segredo vive aqui, nunca no banco nem em exportações).
	PortaCaptura int    `json:"porta_captura"` // padrão 47821; 0 usa padrão
	TokenCaptura string `json:"token_captura"` // 32 bytes aleatórios em hex (64 caracteres)
}

// PortaCapturaPadrao é a porta do listener local de captura.
const PortaCapturaPadrao = 47821

// GerarTokenCaptura sorteia 32 bytes aleatórios e devolve em hex (64 caracteres).
func GerarTokenCaptura() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("não consegui gerar o token de captura: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func Padrao() Config {
	return Config{
		Provedor:           "gemini",
		Modelo:             "gemini-flash-latest",
		BaseURL:            "https://api.deepseek.com",
		OrcamentoMensalUSD: 2.0,
		CotacaoDolarBRL:    5.5,
		PortaCaptura:       PortaCapturaPadrao,
	}
}

// ErrConfigCorrompido avisa que o config.json ilegível foi preservado em .bak e o app
// abriu com os padrões: o usuário precisa reconfigurar a chave em Configurações.
type ErrConfigCorrompido struct {
	Backup string // caminho da cópia preservada; "" se não consegui preservar
}

func (e *ErrConfigCorrompido) Error() string {
	if e.Backup == "" {
		return "config.json estava corrompido e não consegui preservar uma cópia; abri com as configurações padrão. Reconfigure a chave de API em Configurações."
	}
	return fmt.Sprintf("config.json estava corrompido; cópia preservada em %s. Abri com as configurações padrão — reconfigure a chave de API em Configurações.", e.Backup)
}

func Carregar(pasta string) (Config, error) {
	c := Padrao()
	caminho := filepath.Join(pasta, "config.json")
	dados, err := os.ReadFile(caminho)
	if os.IsNotExist(err) {
		completarCaptura(pasta, &c, true)
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(dados, &c); err != nil {
		// JSON truncado não pode trancar o app: guarda os bytes em .bak e segue com padrões.
		backup := caminho + ".corrompido-" + time.Now().Format("2006-01-02-150405") + ".bak"
		if err := os.Rename(caminho, backup); err != nil {
			backup = ""
		}
		c = Padrao()
		// Token só em memória: recriar o config.json aqui apagaria o sinal de que o
		// usuário precisa reconfigurar (o próximo SalvarConfig persiste o token).
		completarCaptura(pasta, &c, false)
		return c, &ErrConfigCorrompido{Backup: backup}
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
	completarCaptura(pasta, &c, true)
	return c, nil
}

// completarCaptura garante porta válida e token de captura. Persiste o token novo no
// config.json (troca atômica); diretório read-only não pode trancar a abertura — nesse
// caso o token segue só em memória.
func completarCaptura(pasta string, c *Config, persistir bool) {
	if c.PortaCaptura <= 0 || c.PortaCaptura > 65535 {
		c.PortaCaptura = PortaCapturaPadrao
	}
	if c.TokenCaptura == "" {
		token, err := GerarTokenCaptura()
		if err != nil {
			return
		}
		c.TokenCaptura = token
		if persistir {
			_ = Salvar(pasta, *c)
		}
	}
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
	// Temp no MESMO diretório + rename: troca atômica. Queda de energia no meio da
	// escrita deixa o config.json anterior intacto, nunca um JSON truncado.
	tmp, err := os.CreateTemp(pasta, "config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op depois que o rename leva o arquivo
	if _, err := tmp.Write(dados); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0600); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), caminho)
}
