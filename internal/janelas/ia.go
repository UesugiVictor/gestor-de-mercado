package janelas

import (
	"database/sql"
	"time"

	"gestor/internal/extracao"
)

// Portão de orçamento da IA. A única chamada de IA do app é a classificação (texto);
// aqui ficam o registro de uso real (tokens reportados pela API) e o limite mensal.
// Estourou o orçamento do mês → sugestões param até o mês seguinte; o resto do app continua.

type UsoIA struct {
	Mes               string `json:"mes"`
	Chamadas          int64  `json:"chamadas"`
	TokensEntrada     int64  `json:"tokens_entrada"`
	TokensSaida       int64  `json:"tokens_saida"`
	CustoMicroUSD     int64  `json:"custo_micro_usd"`
	OrcamentoMicroUSD int64  `json:"orcamento_micro_usd"`
	Desligada         bool   `json:"desligada"`
	UltimoStatus      string `json:"ultimo_status"`
	UltimoErro        string `json:"ultimo_erro"`
	Quando            string `json:"quando"`
}

func mesAtual() string { return time.Now().Format("2006-01") }

func (a *App) usoDoMes() (UsoIA, error) {
	u := UsoIA{
		Mes:               mesAtual(),
		OrcamentoMicroUSD: int64(a.cfg.OrcamentoMensalUSD * 1e6),
		Desligada:         a.cfg.IADesligada,
	}
	err := a.db.C.QueryRow("SELECT chamadas, tokens_entrada, tokens_saida, custo_micro_usd FROM ia_uso WHERE mes=?", u.Mes).
		Scan(&u.Chamadas, &u.TokensEntrada, &u.TokensSaida, &u.CustoMicroUSD)
	if err != nil && err != sql.ErrNoRows {
		return u, err
	}
	_ = a.db.C.QueryRow("SELECT status, erro, quando FROM ia_status WHERE id=1").
		Scan(&u.UltimoStatus, &u.UltimoErro, &u.Quando)
	return u, nil
}

// registrarStatusIA deixa visível na tela o resultado da última tentativa de IA —
// nada falha em silêncio (foi o que aconteceu na primeira importação do usuário).
func (a *App) registrarStatusIA(status, erro string) {
	_, _ = a.db.C.Exec(`INSERT INTO ia_status (id, status, erro, quando) VALUES (1,?,?,?)
		ON CONFLICT(id) DO UPDATE SET status=excluded.status, erro=excluded.erro, quando=excluded.quando`,
		status, erro, time.Now().Format(time.RFC3339))
}

func (a *App) ObterUsoIA() (UsoIA, error) { return a.usoDoMes() }

func (a *App) iaDentroDoOrcamento() bool {
	u, err := a.usoDoMes()
	if err != nil {
		return false // na dúvida, não gasta
	}
	return u.CustoMicroUSD < u.OrcamentoMicroUSD
}

// custoMicro estima o custo em micro-US$ com preços conservadores por token:
// Gemini Flash pós-promo (1,5/7,5 por M) e DeepSeek/OpenAI-compatível em pico (0,30/1,20 por M).
func custoMicro(uso extracao.Uso, provedor string) int64 {
	in, out := 1.5, 7.5
	if provedor == "openai" {
		in, out = 0.30, 1.20
	}
	return int64(float64(uso.TokensEntrada)*in + float64(uso.TokensSaida)*out + 0.5)
}

func (a *App) registrarUsoIA(uso extracao.Uso) {
	custo := custoMicro(uso, a.cfg.Provedor)
	_, _ = a.db.C.Exec(`INSERT INTO ia_uso (mes, chamadas, tokens_entrada, tokens_saida, custo_micro_usd)
		VALUES (?,1,?,?,?)
		ON CONFLICT(mes) DO UPDATE SET
			chamadas = chamadas + 1,
			tokens_entrada = tokens_entrada + excluded.tokens_entrada,
			tokens_saida = tokens_saida + excluded.tokens_saida,
			custo_micro_usd = custo_micro_usd + excluded.custo_micro_usd`,
		mesAtual(), uso.TokensEntrada, uso.TokensSaida, custo)
}