// Package janelas é a ponte entre a tela (window.go.janelas.App) e os pacotes de dentro.
package janelas

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"gestor/internal/analises"
	"gestor/internal/banco"
	"gestor/internal/catalogo"
	"gestor/internal/compras"
	"gestor/internal/config"
	"gestor/internal/extracao"
)

type App struct {
	pasta    string
	versao   string
	db       *banco.DB
	cat      *catalogo.Servico
	comp     *compras.Servico
	ana      *analises.Servico
	cfg      config.Config
	ctx      context.Context
}

func NovoApp(pasta, caminhoDB, versao string) (*App, error) {
	db, err := banco.Abrir(caminhoDB)
	if err != nil {
		return nil, fmt.Errorf("não consegui abrir o banco: %w", err)
	}
	cfg, err := config.Carregar(pasta)
	if err != nil {
		db.Fechar()
		return nil, fmt.Errorf("não consegui ler a configuração: %w", err)
	}
	cat := &catalogo.Servico{C: db.C}
	return &App{
		pasta:  pasta,
		versao: versao,
		db:     db,
		cat:    cat,
		comp:   &compras.Servico{C: db.C, Cat: cat},
		ana:    &analises.Servico{C: db.C},
		cfg:    cfg,
	}, nil
}

func (a *App) startup(ctx context.Context) { a.ctx = ctx }
func (a *App) shutdown(context.Context)      { _ = a.db.Fechar() }

func (a *App) Versao() string { return a.versao }

// ---- Configuração ----

func (a *App) ObterConfig() config.Config { return a.cfg }

func (a *App) SalvarConfig(c config.Config) error {
	if c.Provedor != "gemini" && c.Provedor != "openai" {
		return fmt.Errorf("provedor inválido: use gemini ou openai")
	}
	if c.Provedor == "openai" {
		if err := extracao.ValidarBaseURL(c.BaseURL); err != nil {
			return err
		}
	}
	if err := config.Salvar(a.pasta, c); err != nil {
		return err
	}
	a.cfg = c
	return nil
}

func (a *App) TestarConexao() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if a.cfg.Provedor == "openai" {
		return extracao.TestarChaveOpenAI(ctx, a.cfg.BaseURL, a.cfg.ChaveAPI)
	}
	return extracao.TestarChaveGemini(ctx, a.cfg.ChaveAPI)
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

func (a *App) extrator() extracao.Extrator {
	if a.cfg.Provedor == "openai" {
		return &extracao.OpenAI{BaseURL: a.cfg.BaseURL, Chave: a.cfg.ChaveAPI, Modelo: a.cfg.Modelo}
	}
	return &extracao.Gemini{Chave: a.cfg.ChaveAPI, Modelo: a.cfg.Modelo}
}

// ---- Dashboard / análises ----

func (a *App) Meses() ([]string, error) { return a.ana.Meses() }

func (a *App) ResumoDoMes(mes string) (analises.ResumoMes, error) { return a.ana.ResumoDoMes(mes) }

func (a *App) HistoricoPrecos(produtoID int64) ([]analises.PontoPreco, error) {
	return a.ana.HistoricoPrecos(produtoID)
}

func (a *App) RankingMercados() ([]analises.EstatMercado, error) { return a.ana.RankingMercados() }

// ---- Compras ----

func (a *App) ListarCompras(mes string) ([]compras.Resumo, error) { return a.comp.Listar(mes) }

func (a *App) ObterCompra(id int64) (compras.Compra, error) { return a.comp.Obter(id) }

func (a *App) PendentesDeRevisao() (int, error) { return a.comp.PendentesDeRevisao() }

// SalvarCompraManual grava a compra digitada já como confirmada e aprende os aliases.
func (a *App) SalvarCompraManual(c compras.Compra) (int64, error) {
	c.Origem = "manual"
	c.Status = "confirmed"
	id, err := a.comp.Criar(c)
	if err != nil {
		return 0, err
	}
	c.ID = id
	if err := a.comp.Confirmar(c); err != nil {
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

// ImportarFoto recebe a foto em base64, salva o original, extrai os itens com o provedor
// configurado e grava um rascunho (status review) para a tela de revisão.
func (a *App) ImportarFoto(b64, nomeArquivo string) (compras.Compra, error) {
	if a.cfg.ChaveAPI == "" {
		return compras.Compra{}, fmt.Errorf("configure a chave da API em Configurações antes de importar fotos")
	}
	if i := strings.Index(b64, ","); strings.HasPrefix(b64, "data:") && i > 0 {
		b64 = b64[i+1:]
	}
	imagem, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return compras.Compra{}, fmt.Errorf("imagem inválida: %w", err)
	}
	if len(imagem) == 0 || len(imagem) > 20<<20 {
		return compras.Compra{}, fmt.Errorf("a imagem deve ter entre 1 byte e 20 MB")
	}
	mime := http.DetectContentType(imagem)
	if !strings.HasPrefix(mime, "image/") {
		return compras.Compra{}, fmt.Errorf("o arquivo não é uma imagem (%s)", mime)
	}
	ext := map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif"}[mime]
	if ext == "" {
		ext = ".img"
	}
	sufixo := make([]byte, 4)
	_, _ = rand.Read(sufixo)
	caminho := filepath.Join(a.pasta, "notas", time.Now().Format("2006-01-02-150405")+"-"+hex.EncodeToString(sufixo)+ext)
	if err := os.MkdirAll(filepath.Dir(caminho), 0700); err != nil {
		return compras.Compra{}, err
	}
	if err := os.WriteFile(caminho, imagem, 0600); err != nil {
		return compras.Compra{}, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	res, err := a.extrator().Extrair(ctx, imagem, mime)
	if err != nil {
		_ = os.Remove(caminho)
		return compras.Compra{}, err
	}
	if res.ChaveAcesso != "" {
		if jaExiste, _ := a.comp.ChaveJaExiste(res.ChaveAcesso); jaExiste {
			_ = os.Remove(caminho)
			return compras.Compra{}, fmt.Errorf("esta nota já foi importada (chave de acesso %s…)", res.ChaveAcesso[:12])
		}
	}
	mercadoID, err := a.cat.MercadoPorNome(res.NomeLoja)
	if err != nil {
		return compras.Compra{}, err
	}
	bruto, _ := json.Marshal(res)
	c := compras.Compra{
		MercadoID:      mercadoID,
		Data:           res.Data,
		TotalCentavos:  res.TotalCentavos,
		FormaPagamento: res.FormaPagamento,
		ChaveAcesso:    res.ChaveAcesso,
		Origem:         "llm",
		Status:         "review",
		CaminhoImagem:  caminho,
		ExtracaoBruta:  string(bruto),
	}
	for _, it := range res.Itens {
		produtoID, _ := a.cat.ProdutoPorEAN(it.EAN)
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
	a.sugerirClassificacao(&c)
	id, err := a.comp.Criar(c)
	if err != nil {
		return compras.Compra{}, err
	}
	return a.comp.Obter(id)
}

// sugerirClassificacao pede à IA (só texto, sem foto) categoria e produto para os itens
// desconhecidos. É sugestão: vai marcada para a revisão e só vira aprendizado ao confirmar.
// Se falhar, a importação segue sem sugestões — a extração já deu certo.
func (a *App) sugerirClassificacao(c *compras.Compra) {
	cl, ok := a.extrator().(extracao.Classificador)
	if !ok {
		return
	}
	var desconhecidos []string
	for _, it := range c.Itens {
		if it.ProdutoID == 0 {
			desconhecidos = append(desconhecidos, it.NomeBruto)
		}
	}
	if len(desconhecidos) == 0 {
		return
	}
	cats, err := a.cat.ListarCategorias()
	if err != nil {
		return
	}
	prods, err := a.cat.ListarProdutos("")
	if err != nil {
		return
	}
	pedido := extracao.PedidoClassificacao{Itens: desconhecidos}
	catValidas := map[int64]bool{}
	for _, ct := range cats {
		pedido.Categorias = append(pedido.Categorias, extracao.CategoriaRef{ID: ct.ID, Nome: ct.Nome})
		catValidas[ct.ID] = true
	}
	prodValidos := map[int64]bool{}
	for _, p := range prods {
		pedido.Produtos = append(pedido.Produtos, extracao.ProdutoRef{ID: p.ID, Nome: p.Nome})
		prodValidos[p.ID] = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sugestoes, err := cl.Classificar(ctx, pedido)
	if err != nil {
		return
	}
	porNome := map[string]extracao.Sugestao{}
	for _, s := range sugestoes {
		porNome[catalogo.Normalizar(s.Nome)] = s
	}
	for i := range c.Itens {
		it := &c.Itens[i]
		if it.ProdutoID != 0 {
			continue
		}
		s, ok := porNome[catalogo.Normalizar(it.NomeBruto)]
		if !ok {
			continue
		}
		// Só aceita ids que existem no catálogo: a IA não pode inventar produto/categoria.
		if s.ProdutoID > 0 && prodValidos[s.ProdutoID] {
			it.ProdutoID = s.ProdutoID
			it.SugestaoIA = true
		}
		if s.CategoriaID > 0 && catValidas[s.CategoriaID] && it.CategoriaID == 0 {
			it.CategoriaID = s.CategoriaID
			it.SugestaoIA = true
		}
	}
}

// ---- Catálogo ----

func (a *App) ListarCategorias() ([]catalogo.Categoria, error) { return a.cat.ListarCategorias() }

func (a *App) SalvarCategoria(c catalogo.Categoria) (int64, error) { return a.cat.SalvarCategoria(c) }

func (a *App) ExcluirCategoria(id int64) error { return a.cat.ExcluirCategoria(id) }

func (a *App) ListarMercados() ([]catalogo.Mercado, error) { return a.cat.ListarMercados() }

func (a *App) SalvarMercado(m catalogo.Mercado) (int64, error) { return a.cat.SalvarMercado(m) }

func (a *App) ListarProdutos(busca string) ([]catalogo.Produto, error) { return a.cat.ListarProdutos(busca) }

func (a *App) SalvarProduto(p catalogo.Produto) (int64, error) { return a.cat.SalvarProduto(p) }

func (a *App) ExcluirProduto(id int64) error { return a.cat.ExcluirProduto(id) }