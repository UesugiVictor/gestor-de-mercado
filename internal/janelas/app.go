// Package janelas é a ponte entre a tela (window.go.janelas.App) e os pacotes de dentro.
package janelas

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"gestor/internal/analises"
	"gestor/internal/banco"
	"gestor/internal/captura"
	"gestor/internal/catalogo"
	"gestor/internal/compras"
	"gestor/internal/config"
	"gestor/internal/extracao"
	"gestor/internal/unidades"
)

type App struct {
	pasta  string
	versao string
	db     *banco.DB
	cat    *catalogo.Servico
	comp   *compras.Servico
	ana    *analises.Servico
	// O Wails v2 roda cada método ligado numa goroutine própria: importação/classificação
	// leem o cfg enquanto SalvarConfig o troca. Leitura só por config() (cópia sob RLock).
	cfgMu        sync.RWMutex
	cfg          config.Config
	ctx          context.Context
	avisoInicial string
	cap          *captura.Servidor
	// fabricaIA troca o adaptador real de IA por um falso nos testes; nil em produção.
	fabricaIA func(config.Config) extracao.Classificador
}

func NovoApp(pasta, caminhoDB, versao string) (*App, error) {
	db, err := banco.Abrir(caminhoDB)
	if err != nil {
		return nil, fmt.Errorf("não consegui abrir o banco: %w", err)
	}
	cfg, err := config.Carregar(pasta)
	var aviso string
	if err != nil {
		var cor *config.ErrConfigCorrompido
		if !errors.As(err, &cor) {
			db.Fechar()
			return nil, fmt.Errorf("não consegui ler a configuração: %w", err)
		}
		aviso = cor.Error()
	}
	cat := &catalogo.Servico{C: db.C}
	return &App{
		pasta:        pasta,
		versao:       versao,
		db:           db,
		cat:          cat,
		comp:         &compras.Servico{C: db.C, Cat: cat},
		ana:          &analises.Servico{C: db.C},
		cfg:          cfg,
		avisoInicial: aviso,
	}, nil
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	cfg := a.config()
	serv, err := captura.Iniciar(cfg.PortaCaptura, cfg.TokenCaptura, a.receberCapturaLocal)
	if err != nil {
		// Porta ocupada não derruba o app: o resto funciona e o aviso explica.
		if a.avisoInicial != "" {
			a.avisoInicial += " "
		}
		a.avisoInicial += "Captura do navegador indisponível: " + err.Error()
		return
	}
	a.cap = serv
}

func (a *App) shutdown(context.Context) {
	if a.cap != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = a.cap.Fechar(ctx)
		cancel()
	}
	_ = a.db.Fechar()
}

func (a *App) Versao() string { return a.versao }

// AvisoInicial devolve o aviso de abertura (ex.: config corrompido resetado), ou "".
func (a *App) AvisoInicial() string { return a.avisoInicial }

// ---- Configuração ----

// config devolve uma cópia da configuração atual: quem lê trabalha com um retrato
// consistente (provedor + chave + orçamento da mesma versão), mesmo se SalvarConfig rodar.
func (a *App) config() config.Config {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.cfg
}

func (a *App) ObterConfig() config.Config { return a.config() }

// Tetos de sanidade: valor digitado errado (1e9, NaN) desligaria o portão de orçamento
// ou faria a estimativa em reais virar lixo na tela.
const (
	maxOrcamentoMensalUSD = 1000
	maxCotacaoDolarBRL    = 100
)

func (a *App) SalvarConfig(c config.Config) error {
	// Espaço colado junto com a chave/URL quebra a autenticação sem mensagem clara.
	c.Provedor = strings.TrimSpace(c.Provedor)
	c.ChaveAPI = strings.TrimSpace(c.ChaveAPI)
	c.Modelo = strings.TrimSpace(c.Modelo)
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	if c.Provedor != "gemini" && c.Provedor != "openai" {
		return fmt.Errorf("provedor inválido: use gemini ou openai")
	}
	if c.Provedor == "openai" {
		if err := extracao.ValidarBaseURL(c.BaseURL); err != nil {
			return err
		}
	}
	if !finitoEntre(c.OrcamentoMensalUSD, maxOrcamentoMensalUSD) {
		return fmt.Errorf("orçamento mensal de IA inválido: use um valor maior que zero e até US$ %d", maxOrcamentoMensalUSD)
	}
	if !finitoEntre(c.CotacaoDolarBRL, maxCotacaoDolarBRL) {
		return fmt.Errorf("cotação do dólar inválida: use um valor maior que zero e até R$ %d", maxCotacaoDolarBRL)
	}
	if c.PortaCaptura != 0 && (c.PortaCaptura < 1024 || c.PortaCaptura > 65535) {
		return fmt.Errorf("porta de captura inválida: use uma porta entre 1024 e 65535 (ou 0 para manter a atual)")
	}
	// Grava o arquivo e troca a memória sob o mesmo Lock: dois salvamentos simultâneos
	// não deixam disco e memória com versões diferentes.
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	// A tela de configurações não envia porta/token: zero/vazio significa "manter".
	// Nunca apagar o token acidentalmente ao salvar outras configurações.
	if c.PortaCaptura == 0 {
		c.PortaCaptura = a.cfg.PortaCaptura
	}
	if c.TokenCaptura == "" {
		c.TokenCaptura = a.cfg.TokenCaptura
	}
	if err := config.Salvar(a.pasta, c); err != nil {
		return err
	}
	a.cfg = c
	return nil
}

// RegenerarTokenCaptura sorteia um token novo, persiste e atualiza o listener em
// execução — o favorito antigo no navegador deixa de funcionar.
func (a *App) RegenerarTokenCaptura() (string, error) {
	token, err := config.GerarTokenCaptura()
	if err != nil {
		return "", err
	}
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	c := a.cfg
	c.TokenCaptura = token
	if err := config.Salvar(a.pasta, c); err != nil {
		return "", err
	}
	a.cfg = c
	if a.cap != nil {
		a.cap.AtualizarToken(token)
	}
	return token, nil
}

// finitoEntre diz se v é finito, > 0 e ≤ max.
func finitoEntre(v, max float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0 && v <= max
}

func (a *App) TestarConexao() error {
	cfg := a.config()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if cfg.Provedor == "openai" {
		return extracao.TestarChaveOpenAI(ctx, cfg.BaseURL, cfg.ChaveAPI)
	}
	return extracao.TestarChaveGemini(ctx, cfg.ChaveAPI)
}

// ExportarBanco salva uma cópia consistente do banco (.db) onde o usuário escolher.
// Devolve "" se o usuário cancelar o diálogo.
func (a *App) ExportarBanco() (string, error) {
	destino, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Exportar cópia do banco",
		DefaultFilename: fmt.Sprintf("gestor-de-mercado-%s.db", time.Now().Format("2006-01-02")),
		Filters:         []runtime.FileFilter{{DisplayName: "Banco SQLite (*.db)", Pattern: "*.db"}},
	})
	if err != nil {
		return "", err
	}
	if destino == "" {
		return "", nil
	}
	if err := a.db.CopiarPara(destino); err != nil {
		return "", fmt.Errorf("não consegui exportar a cópia: %w", err)
	}
	return destino, nil
}

// classificador é o único uso de IA do app: raciocínio sobre nomes (texto, sem foto).
// Sem chave configurada, devolve nil e a importação segue sem sugestões.
func (a *App) classificador(cfg config.Config) extracao.Classificador {
	if cfg.ChaveAPI == "" {
		return nil
	}
	if a.fabricaIA != nil {
		return a.fabricaIA(cfg)
	}
	if cfg.Provedor == "openai" {
		return &extracao.OpenAI{BaseURL: cfg.BaseURL, Chave: cfg.ChaveAPI, Modelo: cfg.Modelo}
	}
	return &extracao.Gemini{Chave: cfg.ChaveAPI, Modelo: cfg.Modelo}
}

// ---- Dashboard / análises ----

func (a *App) Meses() ([]string, error) { return a.ana.Meses() }

func (a *App) ResumoDoMes(mes string) (analises.ResumoMes, error) { return a.ana.ResumoDoMes(mes) }

func (a *App) HistoricoPrecos(produtoID int64) ([]analises.PontoPreco, error) {
	return a.ana.HistoricoPrecos(produtoID)
}

func (a *App) RankingMercados() ([]analises.EstatMercado, error) { return a.RankingMercadosJanela(0) }

// ---- Comparador de mercados (Fase 3) ----

func (a *App) RankingMercadosJanela(dias int) ([]analises.EstatMercado, error) {
	return a.ana.RankingMercados(dias)
}

func (a *App) IndiceCestaMercados(dias int) ([]analises.IndiceMercado, error) {
	return a.ana.IndiceCestaMercados(dias)
}

func (a *App) MelhorMercadoPorCategoria(dias int) ([]analises.RankingCategoriaMercados, error) {
	return a.ana.MelhorMercadoPorCategoria(dias)
}

func (a *App) ComparativoPorGrupo(grupoID int64, dias int) (analises.ComparativoGrupo, error) {
	return a.ana.ComparativoPorGrupo(grupoID, dias)
}

// ---- Padrões de gasto (Fase 4) ----

func (a *App) ObterMetas() (analises.Metas, error) { return a.ana.ObterMetas() }

func (a *App) SalvarMetas(m analises.Metas) error { return a.ana.SalvarMetas(m) }

func (a *App) EvolucaoMensal(mesRef string, numMeses int) (analises.Evolucao, error) {
	return a.ana.EvolucaoMensal(mesRef, numMeses)
}

func (a *App) DetalheCategoriaNoMes(mes string, categoriaID int64) (analises.DetalheCategoria, error) {
	return a.ana.DetalheCategoriaNoMes(mes, categoriaID)
}

func (a *App) ParetoItens(diasJanela, limite int) ([]analises.ItemPareto, error) {
	return a.ana.ParetoItens(diasJanela, limite)
}

func (a *App) InflacaoPessoal(diasJanela int) (analises.ResumoInflacao, error) {
	return a.ana.InflacaoPessoal(diasJanela)
}

func (a *App) PadraoFrequencia(mes string, diasJanela int) (analises.PadraoFrequencia, error) {
	return a.ana.PadraoFrequencia(mes, diasJanela)
}

// ---- Compras ----

func (a *App) ListarCompras(mes string) ([]compras.Resumo, error) { return a.comp.Listar(mes) }

func (a *App) ObterCompra(id int64) (compras.Compra, error) { return a.comp.Obter(id) }

func (a *App) PendentesDeRevisao() (int, error) { return a.comp.PendentesDeRevisao() }

// SalvarCompraManual grava a compra digitada e a confirma (aprende os aliases). Nasce
// como rascunho e só vira confirmada no Confirmar; se ele falhar, o rascunho é apagado —
// senão a nova tentativa do usuário criaria uma compra DUPLICADA.
func (a *App) SalvarCompraManual(c compras.Compra) (int64, error) {
	c.Origem = "manual"
	c.Status = "review"
	// Manual não tem foto; um caminho vindo da tela seria apagado pelo Excluir abaixo.
	c.CaminhoImagem = ""
	id, err := a.comp.Criar(c)
	if err != nil {
		return 0, err
	}
	c.ID = id
	if err := a.comp.Confirmar(c); err != nil {
		_ = a.comp.Excluir(id)
		return 0, err
	}
	return id, nil
}

func (a *App) ConfirmarCompra(c compras.Compra) error { return a.comp.Confirmar(c) }

func (a *App) ExcluirCompra(id int64) error { return a.comp.Excluir(id) }

// ImagemDaNota devolve a foto salva como data URL para o preview na revisão.
func (a *App) ImagemDaNota(id int64) (string, error) {
	c, err := a.comp.Obter(id)
	if err != nil {
		return "", err
	}
	if c.CaminhoImagem == "" {
		return "", nil
	}
	dados, err := os.ReadFile(c.CaminhoImagem)
	if err != nil {
		return "", nil // a foto sumiu do disco: segue sem preview
	}
	return "data:" + http.DetectContentType(dados) + ";base64," + base64.StdEncoding.EncodeToString(dados), nil
}

// Importacao é o resultado da tentativa de importar uma nota: compra pronta para revisão,
// ou aviso de que não deu (QR ilegível / SEFAZ sem dados) com os caminhos alternativos.
type Importacao struct {
	Compra        *compras.Compra `json:"compra"`
	PrecisaManual bool            `json:"precisa_manual"`
	Aviso         string          `json:"aviso"`
	AvisoIA       string          `json:"aviso_ia"`
	URLConsulta   string          `json:"url_consulta"`
	Chave         string          `json:"chave"`
}

// ImportarFoto lê o QR LOCALMENTE (gozxing, sem IA), consulta a SEFAZ pela URL do QR e
// grava um rascunho para revisão. Se não der dados, avisa e oferece manual/colar HTML —
// nenhuma IA lê a foto (decisão do usuário: Gemini só para raciocínio).
func (a *App) ImportarFoto(b64, nomeArquivo string) (Importacao, error) {
	if i := strings.Index(b64, ","); strings.HasPrefix(b64, "data:") && i > 0 {
		b64 = b64[i+1:]
	}
	imagem, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return Importacao{}, fmt.Errorf("imagem inválida: %w", err)
	}
	if len(imagem) == 0 || len(imagem) > 20<<20 {
		return Importacao{}, fmt.Errorf("a imagem deve ter entre 1 byte e 20 MB")
	}
	mime := http.DetectContentType(imagem)
	if !strings.HasPrefix(mime, "image/") {
		return Importacao{}, fmt.Errorf("o arquivo não é uma imagem (%s)", mime)
	}
	ext := map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif"}[mime]
	if ext == "" {
		ext = ".img"
	}
	sufixo := make([]byte, 4)
	_, _ = rand.Read(sufixo)
	caminho := filepath.Join(a.pasta, "notas", time.Now().Format("2006-01-02-150405")+"-"+hex.EncodeToString(sufixo)+ext)
	if err := os.MkdirAll(filepath.Dir(caminho), 0700); err != nil {
		return Importacao{}, err
	}
	if err := os.WriteFile(caminho, imagem, 0600); err != nil {
		return Importacao{}, err
	}

	texto, err := extracao.DecodificarQR(imagem)
	if err != nil {
		_ = os.Remove(caminho)
		return Importacao{PrecisaManual: true, Aviso: "Não consegui ler o QR code desta foto. Tente uma foto nítida e inteira do QR, ou insira a compra manualmente."}, nil
	}
	payload, err := extracao.ParsearPayload(texto)
	if err != nil {
		_ = os.Remove(caminho)
		return Importacao{PrecisaManual: true, Aviso: "O QR foi lido, mas não contém URL de consulta nem chave de acesso. Insira a compra manualmente."}, nil
	}
	if payload.Chave != "" {
		if ja, _ := a.comp.ChaveJaExiste(payload.Chave); ja {
			_ = os.Remove(caminho)
			return Importacao{Aviso: "Esta nota já foi importada (chave " + resumoChave(payload.Chave) + ")."}, nil
		}
	}
	url, ok := urlDeConsulta(payload)
	if !ok {
		// QR de terceiros apontando para fora da SEFAZ: não busca nem oferece abrir no
		// navegador (URLConsulta vazia esconde o botão) — só as rotas seguras.
		_ = os.Remove(caminho)
		return Importacao{
			PrecisaManual: true,
			Aviso:         "O QR aponta para um endereço que não é portal da SEFAZ (" + hostDe(payload.URL) + "); por segurança o app não consulta nem abre esse endereço. Digite a chave impressa na nota, cole o HTML da consulta feita no portal da SEFAZ ou insira a compra manualmente.",
			Chave:         payload.Chave,
		}, nil
	}
	return a.consultarSEFAZ(url, payload.Chave, caminho)
}

// urlDeConsulta decide o que buscar a partir do QR. URL de portal .gov.br vale como veio;
// fora disso (ou sem URL), uma chave válida de MG ainda dá a consulta oficial montada
// pelo app. ok=false: a URL do QR não é da SEFAZ e não há como trocá-la por uma segura.
func urlDeConsulta(p extracao.PayloadQR) (url string, ok bool) {
	if p.URL != "" && extracao.URLConsultaPermitida(p.URL) {
		return p.URL, true
	}
	if extracao.ChaveValida(p.Chave) && extracao.UFDaChave(p.Chave) == extracao.CodigoUFMG {
		return extracao.URLConsultaMG(p.Chave), true
	}
	if p.URL != "" {
		return "", false
	}
	return "", true // sem URL: consultarSEFAZ cai no aviso com as rotas manuais
}

// hostDe devolve só o host da URL para o aviso (a URL inteira do QR pode ser enorme).
func hostDe(raw string) string {
	if u, err := neturl.Parse(strings.TrimSpace(raw)); err == nil && u.Host != "" {
		return u.Host
	}
	return "endereço inválido"
}

// resumoChave encurta a chave para mensagens ("312612…") sem nunca fatiar além do tamanho.
func resumoChave(k string) string {
	if len(k) <= 12 {
		return k
	}
	return k[:12] + "…"
}

// ImportarPorChave usa a chave de acesso IMPRESSA na nota — rota gratuita quando o QR não
// é legível na foto (toda NFC-e imprime a chave de 44 dígitos).
func (a *App) ImportarPorChave(chave string) (Importacao, error) {
	k, err := extracao.NormalizarChave(chave)
	if err != nil {
		return Importacao{}, err
	}
	if ja, _ := a.comp.ChaveJaExiste(k); ja {
		return Importacao{Aviso: "Esta nota já foi importada (chave " + resumoChave(k) + ")."}, nil
	}
	// A URL montada é a do portal de MG: chave de outro estado lá só daria erro.
	if uf := extracao.UFDaChave(k); uf != extracao.CodigoUFMG {
		return Importacao{
			PrecisaManual: true,
			Aviso:         "A consulta automática só cobre MG (código da UF na chave: " + uf + "); cole o HTML da consulta do seu estado ou insira manualmente.",
			Chave:         k,
		}, nil
	}
	return a.consultarSEFAZ(extracao.URLConsultaMG(k), k, "")
}

// consultarSEFAZ consulta, parseia e grava o rascunho; se não der dados, devolve o aviso
// com a URL pronta para abrir no navegador e colar o HTML (ou entrada manual).
func (a *App) consultarSEFAZ(url, chave, caminho string) (Importacao, error) {
	var res extracao.Resultado
	var bruto string
	var errSefaz error
	if url != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		res, bruto, errSefaz = extracao.Consultar(ctx, url)
		cancel()
	} else {
		errSefaz = fmt.Errorf("sem URL de consulta")
	}
	if errSefaz != nil {
		// Sem compra gravada, a foto viraria órfã em notas/: remove em vez de acumular.
		if caminho != "" {
			_ = os.Remove(caminho)
		}
		if !extracao.URLConsultaPermitida(url) {
			url = "" // o botão "abrir no navegador" só abre portal da SEFAZ
		}
		return Importacao{
			PrecisaManual: true,
			Aviso:         "A consulta à SEFAZ não devolveu os itens: " + errSefaz.Error() + ". Abra a consulta no navegador (passe o desafio se houver) e cole o HTML da página, ou insira manualmente.",
			URLConsulta:   url,
			Chave:         chave,
		}, nil
	}
	if chave == "" && extracao.ChaveValida(res.ChaveAcesso) {
		chave = res.ChaveAcesso
	}
	return a.gravarRascunho(res, bruto, chave, caminho)
}

// gravarRascunho monta a compra, pede as sugestões de IA e grava o rascunho para revisão.
// Duplicata é barrada ANTES da IA (não gasta orçamento com nota já importada). Se a
// gravação falhar, a foto salva em notas/ é removida: sem compra, ela ficaria órfã.
func (a *App) gravarRascunho(res extracao.Resultado, bruto, chave, caminho string) (Importacao, error) {
	removerFoto := func() {
		if caminho != "" {
			_ = os.Remove(caminho)
		}
	}
	if chave != "" {
		if ja, _ := a.comp.ChaveJaExiste(chave); ja {
			removerFoto()
			return Importacao{Aviso: "Esta nota já foi importada (chave " + resumoChave(chave) + ")."}, nil
		}
	}
	c := a.montarCompra(res, bruto, chave, caminho)
	statusIA := a.sugerirClassificacao(&c)
	id, err := a.comp.Criar(c)
	if err != nil {
		removerFoto()
		return Importacao{}, err
	}
	compra, err := a.comp.Obter(id)
	if err != nil {
		return Importacao{}, err
	}
	return Importacao{Compra: &compra, AvisoIA: statusIA, Aviso: avisoDataNota(c)}, nil
}

// avisoDataNota avisa quando a consulta não trouxe data de emissão: o fallback é hoje,
// e isso jogaria a compra no mês errado sem o usuário perceber.
func avisoDataNota(c compras.Compra) string {
	if c.Data == "" {
		return "A consulta não trouxe data de emissão; a compra entrou com a data de hoje — confira antes de confirmar."
	}
	return ""
}

// ImportarHTML processa o HTML da consulta SEFAZ colado pelo usuário (rota gratuita quando
// o portal exige desafio anti-bot: o humano passa no navegador, o app parseia local).
func (a *App) ImportarHTML(html, chave, urlConsulta string) (Importacao, error) {
	res, err := extracao.ParsearHTML(html, urlConsulta)
	if err != nil {
		return Importacao{}, fmt.Errorf("não consegui extrair itens deste HTML: %w", err)
	}
	// Chave efetiva: a da página vence; senão a que a tela trouxe (do QR/digitada), se
	// válida. É ela que vai para o dedup E para a compra — antes o dedup olhava só a da
	// página e a compra gravava a da tela, deixando passar nota repetida.
	efetiva := ""
	if extracao.ChaveValida(res.ChaveAcesso) {
		efetiva = res.ChaveAcesso
	} else if k, err := extracao.NormalizarChave(chave); err == nil {
		efetiva = k
	}
	if efetiva != "" {
		if ja, _ := a.comp.ChaveJaExiste(efetiva); ja {
			return Importacao{}, fmt.Errorf("esta nota já foi importada (chave %s)", resumoChave(efetiva))
		}
	}
	return a.gravarRascunho(res, html, efetiva, "")
}

// ---- Captura do navegador (bookmarklet → listener local) ----

// InfoCaptura é o estado do listener local + o favorito arrastável para o navegador.
type InfoCaptura struct {
	Ativo       bool   `json:"ativo"`
	Porta       int    `json:"porta"`
	Token       string `json:"token"`
	Bookmarklet string `json:"bookmarklet"`
}

func (a *App) ObterInfoCaptura() InfoCaptura {
	cfg := a.config()
	info := InfoCaptura{Porta: cfg.PortaCaptura, Token: cfg.TokenCaptura}
	if a.cap != nil {
		info.Ativo = true
		info.Porta = a.cap.Porta()
	}
	info.Bookmarklet = bookmarkletCaptura(info.Porta, cfg.TokenCaptura)
	return info
}

// bookmarkletCaptura monta o favorito numa linha só: envia o HTML da página ao listener
// local; se a conexão falhar (Safari/mixed-content, CSP, app fechado), copia o HTML para
// colar com ⌘V na tela Compras.
func bookmarkletCaptura(porta int, token string) string {
	return fmt.Sprintf(`javascript:(function(){var h=document.documentElement.outerHTML;fetch('http://127.0.0.1:%d/api/captura',{method:'POST',headers:{'Content-Type':'application/json','X-Gestor-Token':'%s'},body:JSON.stringify({html:h,url:location.href})}).then(function(r){if(r.ok){var d=document.createElement('div');d.textContent='Nota enviada ao Gestor de Mercado!';d.style.cssText='position:fixed;top:0;left:0;right:0;z-index:2147483647;background:#16a34a;color:#fff;text-align:center;padding:10px;font:14px sans-serif';document.body.appendChild(d);setTimeout(function(){d.remove();},3000);}else{r.json().then(function(j){alert('Gestor de Mercado: '+(j.erro||('erro '+r.status)));},function(){alert('Gestor de Mercado: erro '+r.status);});}}).catch(function(){var m='Não consegui conectar ao app (está aberto? Safari bloqueia envio direto). O HTML foi copiado — abra o Gestor de Mercado e aperte ⌘V na tela Compras.';navigator.clipboard.writeText(h).then(function(){alert(m);},function(){alert('Não consegui conectar ao app (está aberto? Safari bloqueia envio direto) e não consegui copiar o HTML. Copie o código-fonte da página e cole na tela Compras.');});});})();`, porta, token)
}

// receberCapturaLocal é o callback do listener: importa o HTML como rascunho, traz a
// janela para frente e abre o editor direto no frontend via evento.
func (a *App) receberCapturaLocal(html, urlOrigem string) (int64, string, error) {
	imp, err := a.ImportarHTML(html, "", urlOrigem)
	if err != nil {
		return 0, "", err
	}
	if imp.Compra == nil {
		return 0, imp.Aviso, fmt.Errorf("%s", imp.Aviso)
	}
	if a.ctx != nil {
		runtime.WindowUnminimise(a.ctx)
		runtime.Show(a.ctx)
		runtime.EventsEmit(a.ctx, "nota:importada", imp)
	}
	return imp.Compra.ID, imp.Aviso, nil
}

// ImportarTextoEntrada aceita uma URL de QR (.gov.br) OU uma chave de 44 dígitos e
// decide pelo conteúdo: http(s):// consulta pela URL; senão tenta a chave impressa.
func (a *App) ImportarTextoEntrada(texto string) (Importacao, error) {
	texto = strings.TrimSpace(texto)
	if !strings.HasPrefix(texto, "http://") && !strings.HasPrefix(texto, "https://") {
		return a.ImportarPorChave(texto)
	}
	payload, err := extracao.ParsearPayload(texto)
	if err != nil {
		return Importacao{}, err
	}
	if payload.Chave != "" {
		if ja, _ := a.comp.ChaveJaExiste(payload.Chave); ja {
			return Importacao{Aviso: "Esta nota já foi importada (chave " + resumoChave(payload.Chave) + ")."}, nil
		}
	}
	url, ok := urlDeConsulta(payload)
	if !ok {
		return Importacao{
			PrecisaManual: true,
			Aviso:         "A URL aponta para um endereço que não é portal da SEFAZ (" + hostDe(payload.URL) + "); por segurança o app não consulta esse endereço. Digite a chave impressa na nota, cole o HTML da consulta feita no portal da SEFAZ ou insira a compra manualmente.",
			Chave:         payload.Chave,
		}, nil
	}
	return a.consultarSEFAZ(url, payload.Chave, "")
}

// AbrirConsulta abre a URL da NFC-e no navegador padrão do usuário. Só portal da SEFAZ
// (.gov.br): a URL pode ter vindo de um QR de terceiros.
func (a *App) AbrirConsulta(url string) error {
	if url == "" {
		return fmt.Errorf("sem URL de consulta para abrir")
	}
	if !extracao.URLConsultaPermitida(url) {
		return fmt.Errorf("por segurança só abro endereços de portais da SEFAZ (.gov.br)")
	}
	runtime.BrowserOpenURL(a.ctx, url)
	return nil
}

func (a *App) montarCompra(res extracao.Resultado, bruto, chave, caminho string) compras.Compra {
	mercadoID, _ := a.cat.MercadoPorNota(res.NomeLoja, res.CNPJ)
	if chave == "" {
		chave = res.ChaveAcesso
	}
	c := compras.Compra{
		MercadoID:      mercadoID,
		Data:           res.Data,
		TotalCentavos:  res.TotalCentavos,
		FormaPagamento: res.FormaPagamento,
		ChaveAcesso:    chave,
		Origem:         "qrcode",
		Status:         "review",
		CaminhoImagem:  caminho,
		ExtracaoBruta:  bruto,
	}
	for _, it := range res.Itens {
		// O catálogo guarda o EAN só com dígitos; "789 1234…" ou "SEM GTIN" da nota
		// precisam da mesma forma para casar (ou virar vazio).
		produtoID, _ := a.cat.ProdutoPorEAN(soDigitos(it.EAN))
		if produtoID == 0 {
			produtoID, _ = a.cat.ProdutoPorAlias(it.Nome)
		}
		c.Itens = append(c.Itens, compras.Item{
			ProdutoID:             produtoID,
			NomeBruto:             it.Nome,
			Quantidade:            it.Quantidade,
			Unidade:               it.Unidade,
			PrecoUnitarioCentavos: it.PrecoUnitarioCentavos,
			TotalCentavos:         it.TotalCentavos,
		})
	}
	return c
}

func soDigitos(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// maxNomesIA é o teto de nomes por chamada (espelha o do adaptador em extracao).
const maxNomesIA = 60

// sugerirClassificacao é o ÚNICO ponto de chamada de IA do app: só texto, sem foto,
// 1 chamada por importação, com tetos (60 nomes / 200 produtos por relevância / 300
// grupos / 8192 tokens de saída) e portão de orçamento mensal. Devolve um status legível
// para a tela — nada falha em silêncio. É sugestão: vai marcada para a revisão e só vira
// aprendizado ao confirmar.
func (a *App) sugerirClassificacao(c *compras.Compra) string {
	// Um retrato só: provedor, chave e orçamento da mesma versão da config, mesmo que
	// o usuário salve Configurações no meio da importação.
	cfg := a.config()
	cl := a.classificador(cfg)
	switch {
	case cl == nil:
		a.registrarStatusIA("sem chave", "")
		return "IA não configurada: sem chave em Configurações."
	case cfg.IADesligada:
		a.registrarStatusIA("desligada", "")
		return "IA desligada nas Configurações."
	case !a.iaDentroDoOrcamento(cfg):
		a.registrarStatusIA("orçamento atingido", "")
		return "Orçamento de IA do mês atingido — sugestões pausadas até o mês seguinte."
	}
	// Nomes repetidos na nota (mesmo item em 2 linhas) vão uma vez só: economiza tokens
	// e o casamento de volta já é pelo nome normalizado.
	var desconhecidos []string
	enviados := map[string]bool{}
	for _, it := range c.Itens {
		k := catalogo.Normalizar(it.NomeBruto)
		if it.ProdutoID != 0 || k == "" || enviados[k] {
			continue
		}
		enviados[k] = true
		desconhecidos = append(desconhecidos, it.NomeBruto)
	}
	if len(desconhecidos) == 0 {
		return "Todos os itens já têm produto conhecido — nada a sugerir."
	}
	// Acima do teto, manda os primeiros e diz quantos itens ficaram de fora (o usuário
	// pode apertar "Sugerir" de novo depois de confirmar parte deles).
	sufixo := ""
	if len(desconhecidos) > maxNomesIA {
		for _, n := range desconhecidos[maxNomesIA:] {
			delete(enviados, catalogo.Normalizar(n))
		}
		desconhecidos = desconhecidos[:maxNomesIA]
		fora := 0
		for _, it := range c.Itens {
			k := catalogo.Normalizar(it.NomeBruto)
			if it.ProdutoID == 0 && k != "" && !enviados[k] {
				fora++
			}
		}
		sufixo = fmt.Sprintf(" — %d itens ficaram sem sugestão pelo teto de %d por chamada", fora, maxNomesIA)
	}
	cats, err := a.cat.ListarCategorias()
	if err != nil {
		return "Erro ao ler categorias: " + err.Error()
	}
	grupos, err := a.cat.ListarGrupos("")
	if err != nil {
		return "Erro ao ler itens genéricos: " + err.Error()
	}
	if len(grupos) > 300 {
		grupos = grupos[:300]
	}
	// Relevância (frequência + recência), não ordem alfabética: o corte de 200 não pode
	// esconder justamente os produtos que o usuário compra.
	prods, err := a.cat.ListarProdutosParaIA(200)
	if err != nil {
		return "Erro ao ler produtos: " + err.Error()
	}
	pedido := extracao.PedidoClassificacao{Itens: desconhecidos}
	catValidas := map[int64]bool{}
	for _, ct := range cats {
		pedido.Categorias = append(pedido.Categorias, extracao.CategoriaRef{ID: ct.ID, Nome: ct.Nome})
		catValidas[ct.ID] = true
	}
	gruposValidos := map[int64]bool{}
	for _, g := range grupos {
		pedido.Grupos = append(pedido.Grupos, extracao.GrupoRef{ID: g.ID, Nome: g.Nome, Categoria: g.CategoriaID, Unidade: g.UnidadeBase})
		gruposValidos[g.ID] = true
	}
	prodValidos := map[int64]bool{}
	for _, p := range prods {
		pedido.Produtos = append(pedido.Produtos, extracao.ProdutoRef{ID: p.ID, Nome: p.Nome})
		prodValidos[p.ID] = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sugestoes, uso, err := cl.Classificar(ctx, pedido)
	// Toda chamada conta no orçamento, mesmo com usage zerado (estimativa no adaptador).
	a.registrarUsoIA(uso, cfg.Provedor)
	if err != nil {
		a.registrarStatusIA("erro", err.Error())
		return "Sugestões de IA falharam: " + err.Error() + sufixo
	}
	porNome := map[string]extracao.Sugestao{}
	for _, s := range sugestoes {
		porNome[catalogo.Normalizar(s.Nome)] = s
	}
	//Fallback: se a IA devolveu uma sugestão por nome na mesma ordem, casa por posição
	// (alguns modelos ecoam o nome canônico em vez do nome cru).
	if len(sugestoes) == len(desconhecidos) {
		for i, s := range sugestoes {
			if _, ok := porNome[catalogo.Normalizar(s.Nome)]; !ok {
				porNome[catalogo.Normalizar(desconhecidos[i])] = s
			}
		}
	}
	aplicadas := 0
	for i := range c.Itens {
		it := &c.Itens[i]
		if it.ProdutoID != 0 {
			continue
		}
		s, ok := porNome[catalogo.Normalizar(it.NomeBruto)]
		if !ok {
			continue
		}
		// Só aceita ids que existem no catálogo: a IA não pode inventar produto/categoria/grupo.
		aplicou := false
		if s.ProdutoID > 0 && prodValidos[s.ProdutoID] {
			it.ProdutoID = s.ProdutoID
			it.NovoProdutoNome = ""
			it.NovoGrupoNome = ""
			it.NovoPackSize = 0
			it.NovoPackUnit = ""
			it.SugestaoIA = true
			aplicou = true
		} else if strings.TrimSpace(s.NomeProduto) != "" {
			// Produto novo proposto: nasce só quando o usuário confirmar a compra.
			it.NovoProdutoNome = strings.TrimSpace(s.NomeProduto)
			it.SugestaoIA = true
			aplicou = true
			// Item genérico: id existente vence; senão a proposta de nome nasce junto.
			if s.GrupoID > 0 && gruposValidos[s.GrupoID] {
				it.GrupoID = s.GrupoID
				it.NovoGrupoNome = ""
			} else if nomeGrupo := strings.TrimSpace(s.NomeGrupo); nomeGrupo != "" {
				it.GrupoID = 0
				it.NovoGrupoNome = nomeGrupo
				it.NovoEssencial = s.Essencial == nil || *s.Essencial
			}
			// Embalagem: só valores plausíveis e unidade do vocabulário canônico.
			packUnit := unidades.Normalizar(s.PackUnit)
			if s.PackSize > 0 && s.PackSize <= 100000 &&
				(packUnit == "un" || packUnit == "kg" || packUnit == "g" || packUnit == "L" || packUnit == "ml") {
				it.NovoPackSize = s.PackSize
				it.NovoPackUnit = packUnit
			} else {
				it.NovoPackSize = 0
				it.NovoPackUnit = ""
			}
		}
		if s.CategoriaID > 0 && catValidas[s.CategoriaID] && it.CategoriaID == 0 {
			it.CategoriaID = s.CategoriaID
			it.SugestaoIA = true
			aplicou = true
		}
		if aplicou {
			aplicadas++ // conta itens, não campos: produto+categoria no mesmo item = 1
		}
	}
	if aplicadas == 0 {
		a.registrarStatusIA("sem casamento", "")
		return "A IA respondeu, mas nenhuma sugestão casou com os itens desta nota" + sufixo + "."
	}
	a.registrarStatusIA(fmt.Sprintf("%d sugestões aplicadas", aplicadas), "")
	return fmt.Sprintf("%d sugestão(ões) de categoria/produto aplicadas — selo IA na revisão", aplicadas) + sufixo + "."
}

// ResultadoIA agrupa compra + status num struct único: o Wails v2 não serializa
// retorno com 3 valores (struct, string, error) — virava null na tela.
type ResultadoIA struct {
	Compra compras.Compra `json:"compra"`
	Status string         `json:"status"`
}

// SugerirAgora re-roda a classificação numa compra já salva com o modelo ATUAL das
// Configurações (reavaliação: troca o modelo, aperta de novo). Sugestões de IA anteriores
// são limpas antes; links feitos manualmente pelo usuário são preservados.
// As sugestões novas NÃO são persistidas: o usuário revisa e salva.
func (a *App) SugerirAgora(id int64) (ResultadoIA, error) {
	c, err := a.comp.Obter(id)
	if err != nil {
		return ResultadoIA{}, err
	}
	for i := range c.Itens {
		if c.Itens[i].SugestaoIA {
			c.Itens[i].ProdutoID = 0
			c.Itens[i].CategoriaID = 0
			c.Itens[i].NovoProdutoNome = ""
			c.Itens[i].GrupoID = 0
			c.Itens[i].NovoGrupoNome = ""
			c.Itens[i].NovoPackSize = 0
			c.Itens[i].NovoPackUnit = ""
			c.Itens[i].NovoEssencial = true
			c.Itens[i].SugestaoIA = false
		}
	}
	status := a.sugerirClassificacao(&c)
	return ResultadoIA{Compra: c, Status: status}, nil
}

// ReprocessarNota re-extrai a compra do HTML bruto salvo (raw_extraction) com o parser
// atual — conserta compras importadas por versões antigas do parser sem reimportar.
// Devolve rascunho para revisão; nada é persistido até o usuário salvar.
func (a *App) ReprocessarNota(id int64) (ResultadoIA, error) {
	c, err := a.comp.Obter(id)
	if err != nil {
		return ResultadoIA{}, err
	}
	if c.ExtracaoBruta == "" {
		return ResultadoIA{}, fmt.Errorf("esta compra não tem HTML/extração bruta salva para reprocessar")
	}
	res, err := extracao.ParsearHTML(c.ExtracaoBruta, "")
	if err != nil {
		return ResultadoIA{}, fmt.Errorf("não consegui reprocessar o HTML salvo: %w", err)
	}
	novo := a.montarCompra(res, c.ExtracaoBruta, c.ChaveAcesso, c.CaminhoImagem)
	novo.ID = c.ID
	novo.Status = c.Status
	novo.Observacoes = c.Observacoes
	if novo.Data == "" {
		novo.Data = c.Data
	}
	status := a.sugerirClassificacao(&novo)
	return ResultadoIA{Compra: novo, Status: "HTML reprocessado com o parser atual. " + status}, nil
}

// ---- Catálogo ----

func (a *App) ListarCategorias() ([]catalogo.Categoria, error) { return a.cat.ListarCategorias() }

func (a *App) SalvarCategoria(c catalogo.Categoria) (int64, error) { return a.cat.SalvarCategoria(c) }

func (a *App) ExcluirCategoria(id int64) error { return a.cat.ExcluirCategoria(id) }

func (a *App) ListarMercados() ([]catalogo.Mercado, error) { return a.cat.ListarMercados() }

func (a *App) SalvarMercado(m catalogo.Mercado) (int64, error) { return a.cat.SalvarMercado(m) }

func (a *App) ListarProdutos(busca string) ([]catalogo.Produto, error) {
	return a.cat.ListarProdutos(busca)
}

func (a *App) SalvarProduto(p catalogo.Produto) (int64, error) { return a.cat.SalvarProduto(p) }

func (a *App) ExcluirProduto(id int64) error { return a.cat.ExcluirProduto(id) }

func (a *App) MesclarProdutos(origemID, destinoID int64) error {
	return a.cat.MesclarProdutos(origemID, destinoID)
}

func (a *App) MesclarMercados(origemID, destinoID int64) error {
	return a.cat.MesclarMercados(origemID, destinoID)
}

// ---- Itens genéricos (famílias) ----

func (a *App) ListarGrupos(busca string) ([]catalogo.GrupoItem, error) {
	return a.cat.ListarGrupos(busca)
}

func (a *App) SalvarGrupo(g catalogo.GrupoItem) (int64, error) { return a.cat.SalvarGrupo(g) }

func (a *App) ExcluirGrupo(id int64) error { return a.cat.ExcluirGrupo(id) }

func (a *App) MesclarGrupos(origemID, destinoID int64) error {
	return a.cat.MesclarGrupos(origemID, destinoID)
}

// HistoricoPrecosGrupo é o histórico unificado do item genérico: todas as marcas/SKUs
// do grupo, com o preço já normalizado para a unidade-base (R$/kg, R$/L, R$/un).
func (a *App) HistoricoPrecosGrupo(grupoID int64) ([]analises.PontoPrecoGrupo, error) {
	return a.ana.HistoricoPrecosGrupo(grupoID)
}
