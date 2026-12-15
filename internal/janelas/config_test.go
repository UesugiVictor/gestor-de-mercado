package janelas

import (
	"math"
	"strings"
	"sync"
	"testing"

	"gestor/internal/compras"
	"gestor/internal/config"
	"gestor/internal/extracao"
)

func configValida() config.Config {
	c := config.Padrao()
	c.ChaveAPI = "chave"
	return c
}

// Roda com -race: SalvarConfig escrevendo enquanto importação/tela leem a config.
func TestConfigSemCorridaEntreSalvarELer(t *testing.T) {
	app := novoAppTeste(t)
	falso := &classificadorFalso{}
	app.fabricaIA = func(config.Config) extracao.Classificador { return falso }
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 40; i++ {
			c := configValida()
			c.IADesligada = i%2 == 0
			if err := app.SalvarConfig(c); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 40; i++ {
			_ = app.ObterConfig()
			_, _ = app.ObterUsoIA()
			c := compras.Compra{Itens: []compras.Item{{NomeBruto: "ITEM QUALQUER"}}}
			if app.sugerirClassificacao(&c) == "" {
				t.Error("status vazio")
				return
			}
		}
	}()
	wg.Wait()
}

func TestSalvarConfigValidaOrcamentoECotacao(t *testing.T) {
	app := novoAppTeste(t)
	ruins := []struct {
		nome string
		muda func(*config.Config)
	}{
		{"orçamento zero", func(c *config.Config) { c.OrcamentoMensalUSD = 0 }},
		{"orçamento negativo", func(c *config.Config) { c.OrcamentoMensalUSD = -1 }},
		{"orçamento NaN", func(c *config.Config) { c.OrcamentoMensalUSD = math.NaN() }},
		{"orçamento infinito", func(c *config.Config) { c.OrcamentoMensalUSD = math.Inf(1) }},
		{"orçamento acima do teto", func(c *config.Config) { c.OrcamentoMensalUSD = 1000.01 }},
		{"cotação zero", func(c *config.Config) { c.CotacaoDolarBRL = 0 }},
		{"cotação NaN", func(c *config.Config) { c.CotacaoDolarBRL = math.NaN() }},
		{"cotação infinita", func(c *config.Config) { c.CotacaoDolarBRL = math.Inf(-1) }},
		{"cotação acima do teto", func(c *config.Config) { c.CotacaoDolarBRL = 100.5 }},
	}
	for _, r := range ruins {
		c := configValida()
		r.muda(&c)
		if err := app.SalvarConfig(c); err == nil {
			t.Errorf("%s: esperava erro", r.nome)
		}
	}
	// Nada inválido chegou à memória.
	if got := app.ObterConfig(); got.OrcamentoMensalUSD != 2 || got.CotacaoDolarBRL != 5.5 {
		t.Fatalf("config inválida vazou: %+v", got)
	}
	// Limites inclusivos.
	c := configValida()
	c.OrcamentoMensalUSD, c.CotacaoDolarBRL = 1000, 100
	if err := app.SalvarConfig(c); err != nil {
		t.Fatalf("limites deveriam valer: %v", err)
	}
}

func TestSalvarConfigAparaEspacos(t *testing.T) {
	app := novoAppTeste(t)
	c := configValida()
	c.Provedor = "openai"
	c.ChaveAPI = "  sk-123 \n"
	c.Modelo = " deepseek-chat "
	c.BaseURL = " https://api.deepseek.com "
	if err := app.SalvarConfig(c); err != nil {
		t.Fatal(err)
	}
	for _, got := range []config.Config{app.ObterConfig(), mustCarregar(t, app.pasta)} {
		if got.ChaveAPI != "sk-123" || got.Modelo != "deepseek-chat" || got.BaseURL != "https://api.deepseek.com" {
			t.Fatalf("espaços não aparados: %+v", got)
		}
	}
}

func mustCarregar(t *testing.T, pasta string) config.Config {
	t.Helper()
	c, err := config.Carregar(pasta)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSalvarConfigMensagemEmPortugues(t *testing.T) {
	app := novoAppTeste(t)
	c := configValida()
	c.OrcamentoMensalUSD = 5000
	err := app.SalvarConfig(c)
	if err == nil || !strings.Contains(err.Error(), "orçamento") {
		t.Fatalf("erro inesperado: %v", err)
	}
}
