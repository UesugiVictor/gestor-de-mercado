# Plano Técnico de Evolução — Gestor de Mercado (v0.5.2 → v0.9.0)

> **Audiência deste documento:** especificação técnica fechada para execução fase a fase por um agente/modelo de linguagem. **Não improvise arquitetura, nomes de tabelas, fórmulas ou atalhos fora do especificado.** Em caso de dúvida, siga estritamente os contratos abaixo e as convenções existentes do repositório.
>
> **Documento histórico preservado:** `PLANO.md` permanece intacto como registro da v0.1–v0.5.2.

---

## 0. Regras Inegociáveis do Repositório (Leia Antes de Qualquer Edição)

1. **Stack fechada:** Go (`go.mod` atual), Wails v2, SQLite via `modernc.org/sqlite` (sem cgo no banco), frontend HTML/CSS/JS vanilla em `internal/tela/dist/` (embutido por `go:embed`). **NÃO** adicione npm, bundler, React/Vue/Tailwind, bibliotecas JS externas nem novas dependências Go desnecessárias (a biblioteca padrão `net/http`, `crypto/subtle`, `crypto/rand`, `math`, `sort` cobre tudo).
2. **Idioma e estilo:** pacotes, tipos, métodos e comentários em **português**; nomes de tabelas e colunas SQL em **inglês `snake_case`** (padrão de `001_inicial.sql`–`007_unidades_e_preco_base.sql`).
3. **Dinheiro sempre em centavos (`int64` / `INTEGER`):** nunca usar `float64` para armazenar ou somar valores monetários. `float64` só é permitido em quantidades (`quantity`, `pack_size`), preços unitários derivados (`base_unit_price_cents`) e percentuais (`indice_pct`, `variacao_pct`).
4. **Regra crítica de SQLite (`MaxOpenConns(1)`):** em `internal/banco/banco.go`, o pool tem **1 única conexão**. Dentro de uma transação (`tx := s.C.Begin()`), **NUNCA** chame métodos que usam `s.C` (`*sql.DB`) — isso causa deadlock imediato. Use sempre funções `...Com(ex catalogo.Executor, ...)` passando `tx`.
5. **Regra crítica do Wails v2:**
   - Todo método público em `*janelas.App` exposto ao JS deve retornar **no máximo `(T, error)` ou `error`**. Nunca retorne `(A, B, error)` — agrupe num `struct` se precisar de mais de um campo.
   - Todo slice retornado ao JS deve ser inicializado como slice vazio não-nulo (`lista := []Tipo{}`), nunca `var lista []Tipo` (que serializa como `null` e quebra `.length`/`.map` no JS).
6. **Segurança e integridade:**
   - **NUNCA** tente automatizar, contornar ou burlar o Cloudflare Turnstile da SEFAZ-MG. O usuário sempre resolve o desafio manualmente no navegador.
   - A URL de consulta SEFAZ continua restrita a `*.gov.br` (`extracao.URLConsultaPermitida`).
   - Segredos (`chave_api`, `token_captura`) vivem **exclusivamente** em `config.json` (permissão `0600`), **nunca** no SQLite nem em exportações.
   - A invariante do dashboard (`Σ barras − desconto = total pago`) definida em `internal/analises/invariante_test.go` deve continuar passando em todos os testes.
7. **Ordem de migrations:** `internal/banco/banco.go:passos()` exige numeração contínua `001_`, `002_`, ..., `007_`. Novas migrations devem começar obrigatoriamente em **`008_`** e **`009_`**.
8. **Escopo explicitamente CORTADO (NÃO IMPLEMENTAR):**
   - **NÃO** implementar F4 (servidor LAN na rede Wi-Fi para upload pelo celular). O servidor local da Fase 1 escuta **exclusivamente em `127.0.0.1`**.
   - **NÃO** implementar F6 (tela/lógica de lista de compras ou sugestão por frequência).
   - **NÃO** implementar desconto por item nem rateio de desconto no preço unitário dos itens. O desconto permanece no cabeçalho da compra (`purchases.discount_cents`) e é analisado no nível de compra/mercado.
   - **NÃO** implementar integração ou exportação específica para o Orby.
   - **NÃO** reintroduzir visão/OCR de fotos por IA. A IA continua sendo usada exclusivamente em texto para classificação.
9. **Portão de validação obrigatório ao final de CADA fase:**
   ```sh
   gofmt -w .
   go vet ./...
   go test -race ./...
   ```
   Não avance para a fase seguinte enquanto qualquer teste existente ou novo falhar.

---

## Mapa de Fases

| Fase | Objetivo | Arquivos novos | Arquivos modificados principais |
|---|---|---|---|
| **Fase 1** | Captura sem atrito (1 clique do navegador + botões diretos), revisão rápida (autocomplete + edição inline) e mesclagem de duplicatas | `internal/captura/servidor.go`, `internal/captura/servidor_test.go` | `internal/config/config.go`, `internal/janelas/app.go`, `internal/catalogo/catalogo.go`, `internal/tela/dist/index.html`, `js/compras.js`, `js/catalogo.js`, `js/configuracoes.js`, `js/comum.js`, `style.css` |
| **Fase 2** | Modelo em 2 níveis (`item_groups` + `pack_size`/`pack_unit`), preço base universal e fim do limite alfabético de 300 produtos na IA | `internal/banco/migracoes/008_grupos_e_embalagens.sql` | `internal/catalogo/catalogo.go`, `internal/compras/compras.go`, `internal/extracao/classificar.go`, `internal/janelas/app.go`, `js/compras.js`, `js/catalogo.js`, `js/comum.js`, `index.html` |
| **Fase 3** | Comparador real de mercados (índice de cesta equivalente, melhor mercado por categoria, comparativo por item genérico, % desconto médio e apelidos em tudo) | `internal/analises/mercados.go`, `internal/analises/mercados_test.go` | `internal/analises/analises.go`, `internal/compras/compras.go`, `internal/janelas/app.go`, `index.html`, `js/catalogo.js`, `style.css` |
| **Fase 4** | Padrões de gasto (evolução mensal + médias móveis, metas, drill-down por categoria, Pareto, essencial vs extra, inflação pessoal, formato de compras) | `internal/banco/migracoes/009_metas_gasto.sql`, `internal/analises/padroes.go`, `internal/analises/padroes_test.go`, `internal/tela/dist/js/analises.js` | `internal/analises/analises.go`, `internal/janelas/app.go`, `index.html`, `js/principal.js`, `js/comum.js`, `style.css` |

---

# FASE 1 — Captura Sem Atrito, Revisão Rápida e Mesclagem

**Objetivo:** eliminar a fricção de importar cupons da SEFAZ-MG, tornar rápida a revisão de compras de 30–40 itens e permitir corrigir duplicatas de produtos/mercados no catálogo.

## 1.1 Configuração do listener local (`internal/config/config.go`)

Adicionar dois campos à struct `Config` em `internal/config/config.go`:

```go
type Config struct {
    // ... campos existentes preservados ...
    PortaCaptura int    `json:"porta_captura"` // padrão 47821; 0 usa padrão
    TokenCaptura string `json:"token_captura"` // 32 bytes hex aleatório; gerado na 1ª abertura
}
```

Regras em `config.go`:
- Em `Padrao()`: definir `PortaCaptura: 47821`.
- Em `Carregar(pasta)`:
  - Se `c.PortaCaptura <= 0 || c.PortaCaptura > 65535`, definir `c.PortaCaptura = 47821`.
  - Se `c.TokenCaptura == ""`, gerar 32 bytes aleatórios via `crypto/rand` codificados em hex (`64` caracteres) e salvar atomicamente em `config.json` (se `config.json` não existia ou não tinha token). **Atenção:** não falhar o `Carregar` se não conseguir persistir o token em diretório read-only; manter em memória.
- Em `janelas.App.SalvarConfig(c config.Config)`:
  - Validar `c.PortaCaptura`: se `0`, manter o valor atual de `a.cfg.PortaCaptura`; se fora de `1024..65535`, retornar erro claro.
  - Se `c.TokenCaptura == ""` (porque a tela de configurações não envia esse campo ou veio vazio), **preservar** `a.cfg.TokenCaptura` — nunca apagar o token acidentalmente ao salvar outras configurações.
- Adicionar método em `App`: `RegenerarTokenCaptura() (string, error)` que gera novo token de 32 bytes hex, salva atomicamente sob `a.cfgMu.Lock()`, atualiza o servidor de captura em execução e devolve o novo token.

## 1.2 Listener HTTP estritamente local (`internal/captura/servidor.go`)

Criar o pacote `internal/captura` com um servidor HTTP mínimo e seguro que recebe o HTML enviado pelo bookmarklet do navegador do usuário.

### Contrato exato
```go
package captura

type ReceptorFunc func(html, urlOrigem string) (compraID int64, aviso string, err error)

type Servidor struct { ... }

// Iniciar sobe o listener exclusivamente em 127.0.0.1:<porta>.
// Se a porta estiver ocupada, tenta 127.0.0.1:0 (porta efêmera) ou retorna erro —
// ESCOLHA FECHADA: retornar erro se a porta configurada estiver ocupada?
// NÃO derrubar o app: retornar (*Servidor, error) e no App registrar avisoInicial sem impedir abrir o app.
func Iniciar(porta int, token string, aoReceber ReceptorFunc) (*Servidor, error)
func (s *Servidor) AtualizarToken(token string)
func (s *Servidor) Porta() int
func (s *Servidor) Fechar(ctx context.Context) error
```

### Regras obrigatórias de implementação
1. **Bind exclusivo em loopback:** `net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", porta))`. Nunca usar `":porta"` nem `"0.0.0.0"`.
2. **Única rota aceita:** `/api/captura`. Qualquer outra rota retorna `404 Not Found`.
3. **CORS + Private Network Access (obrigatório para bookmarklet em página HTTPS `*.gov.br`):**
   - Em toda resposta de `/api/captura`:
     - `Access-Control-Allow-Origin: *` (a autenticação real é feita pelo header `X-Gestor-Token`; sem o token nada é aceito)
     - `Access-Control-Allow-Methods: POST, OPTIONS`
     - `Access-Control-Allow-Headers: Content-Type, X-Gestor-Token`
     - `Access-Control-Allow-Private-Network: true`
   - Se `r.Method == http.MethodOptions`: retornar `204 No Content`.
   - Se `r.Method != http.MethodPost`: retornar `405 Method Not Allowed`.
4. **Autenticação:**
   - Ler header `X-Gestor-Token`.
   - Comparar usando `subtle.ConstantTimeCompare([]byte(enviado), []byte(tokenAtual)) == 1` (protegido por `sync.RWMutex`).
   - Se inválido ou vazio: retornar `401 Unauthorized` com JSON `{"erro":"token inválido"}`.
5. **Corpo da requisição:**
   - Limitar leitura com `http.MaxBytesReader(w, r.Body, 8<<20)` (8 MB).
   - Decodificar JSON:
     ```go
     type payloadCaptura struct {
         HTML string `json:"html"`
         URL  string `json:"url"`
     }
     ```
   - Se `strings.TrimSpace(p.HTML) == ""`: retornar `400 Bad Request` com `{"erro":"HTML vazio"}`.
   - Se `p.URL != ""` e `!extracao.URLConsultaPermitida(p.URL)`: limpar `p.URL = ""` (não rejeitar o HTML, mas nunca gravar URL fora de `.gov.br`).
6. **Processamento e resposta:**
   - Chamar `compraID, aviso, err := aoReceber(p.HTML, p.URL)`.
   - Se `err != nil`: retornar `422 Unprocessable Entity` com `{"erro": err.Error()}`.
   - Se sucesso: retornar `200 OK` com `{"ok": true, "compra_id": compraID, "aviso": aviso}`.
7. **Timeouts no `http.Server`:** `ReadHeaderTimeout: 5 * time.Second`, `ReadTimeout: 15 * time.Second`, `WriteTimeout: 75 * time.Second` (classificação por IA pode levar até 60s).

### Integração em `internal/janelas/app.go`
- Adicionar campo `cap *captura.Servidor` em `App`.
- Em `App.startup(ctx)`:
  - Iniciar `captura.Iniciar(cfg.PortaCaptura, cfg.TokenCaptura, a.receberCapturaLocal)`.
  - Se falhar (ex.: porta ocupada), anexar mensagem em `a.avisoInicial` (sem travar o app).
- Em `App.shutdown(ctx)`:
  - Se `a.cap != nil`, chamar `a.cap.Fechar(shutdownCtx)` com timeout de 3 segundos antes de fechar o banco.
- `receberCapturaLocal(html, urlOrigem string) (int64, string, error)`:
  - Chama `a.ImportarHTML(html, "", urlOrigem)`.
  - Se erro, devolve `0, "", err`.
  - Se `imp.Compra == nil`, devolve `0, imp.Aviso, fmt.Errorf("%s", imp.Aviso)`.
  - Se `a.ctx != nil`:
    - `runtime.WindowUnminimise(a.ctx)`
    - `runtime.Show(a.ctx)`
    - `runtime.EventsEmit(a.ctx, "nota:importada", imp)` (passando o struct `Importacao` inteiro para o frontend abrir direto o editor com `aviso_ia`!).
  - Devolve `imp.Compra.ID, imp.Aviso, nil`.
- Expor método Wails:
  ```go
  type InfoCaptura struct {
      Ativo       bool   `json:"ativo"`
      Porta       int    `json:"porta"`
      Token       string `json:"token"`
      Bookmarklet string `json:"bookmarklet"`
  }
  func (a *App) ObterInfoCaptura() InfoCaptura
  ```
- **Código exato do `Bookmarklet`** gerado por `ObterInfoCaptura()` (minificado numa única linha `javascript:...`):
  - Deve tentar `fetch('http://127.0.0.1:<PORTA>/api/captura', {method:'POST', headers:{'Content-Type':'application/json','X-Gestor-Token':'<TOKEN>'}, body:JSON.stringify({html:document.documentElement.outerHTML, url:location.href})})`.
  - Se `res.ok`: mostrar banner discreto no topo da página (`"Nota enviada ao Gestor de Mercado!"`) por 3 segundos.
  - Se `!res.ok`: ler `json().erro` e mostrar `alert("Gestor de Mercado: " + erro)`.
  - No `.catch(...)` (ex.: Safari bloqueou mixed-content, CSP do portal bloqueou `fetch`, ou o app está fechado): copiar `document.documentElement.outerHTML` com `navigator.clipboard.writeText(...)` e exibir `alert("Não consegui conectar ao app (está aberto? Safari bloqueia envio direto). O HTML foi copiado — abra o Gestor de Mercado e aperte ⌘V na tela Compras.")`.

## 1.3 Entradas diretas na tela Compras e Configurações

### Em `internal/janelas/app.go`
Adicionar método:
```go
// ImportarTextoEntrada aceita uma URL de QR (.gov.br) OU uma chave de 44 dígitos.
// Decide automaticamente pelo conteúdo: se começar com http:// ou https://, usa ParsearPayload +
// urlDeConsulta + consultarSEFAZ; caso contrário tenta ImportarPorChave.
func (a *App) ImportarTextoEntrada(texto string) (Importacao, error)
```

### Em `internal/tela/dist/index.html` e `js/compras.js`
1. Na barra `.acoes` de `#page-compras`:
   - Manter: seletor de mês, `+ Nova compra manual`, `📷 Foto`, `🔑 Chave / URL` (renomear o botão atual e atualizar o modal `#modal-chave` para aceitar tanto chave de 44 dígitos quanto URL completa do QR).
   - **Adicionar botão direto:** `<button class="btn btn-accent" onclick="abrirColarHTML()">📋 Colar HTML</button>` (chama `abrirColarHTML()`, limpando `estado.falhaQR = null` antes).
2. No listener global `document.addEventListener('paste', ...)` em `js/comum.js`:
   - Quando `#page-compras` está ativa e o foco **não** está em `INPUT`/`TEXTAREA`/`SELECT`:
     - Se há imagem no clipboard → fluxo atual (`importarArquivo`).
     - Se há texto no clipboard (`text/plain`):
       - Se o texto contém `<html` ou `<!doctype` ou `Qtde total de` ou `id="tabResult"` (case-insensitive) e tem `length > 300` → chamar `importarHTMLDireto(texto)` imediatamente com overlay de carregamento!
3. Registrar listener de evento Wails no `DOMContentLoaded` de `index.html`:
   ```js
   if (window.runtime && typeof window.runtime.EventsOn === 'function') {
     window.runtime.EventsOn('nota:importada', async (imp) => {
       if (imp && imp.compra) {
         await recarregarBase();
         abrirEditor(imp.compra, imp.aviso_ia);
         toast('Nota recebida do navegador! Revise e confirme.', 'info');
         if (imp.aviso) toast(imp.aviso, 'info', 9000);
       }
     });
   }
   ```
4. Na tela `#page-configuracoes` (`index.html` + `js/configuracoes.js`):
   - Adicionar painel **"Captura rápida no navegador (1 clique)"**:
     - Mostra status (`Ativo em 127.0.0.1:<porta>` ou erro).
     - Link arrastável para a barra de favoritos: `<a id="cfg-bookmarklet" class="btn btn-accent" href="#">📥 Enviar nota p/ Gestor</a>` (com `onclick="event.preventDefault(); toast('Arraste este botão para a barra de favoritos do navegador.', 'info');"`).
     - Botão **"Copiar código do bookmarklet"** e botão **"Gerar novo token"** (chama `RegenerarTokenCaptura`, exige confirmação pois invalida o favorito antigo).
     - Instrução em 2 linhas: *"Abra a nota no navegador, passe o desafio da SEFAZ e clique no favorito. No Chrome/Edge/Firefox envia direto; no Safari copia o HTML automaticamente para você colar com ⌘V."*

## 1.4 Revisão rápida no editor (`js/compras.js`, `js/comum.js`, `style.css`)

Substituir o `<select>` plano de produto na coluna `.col-produto` de `#ed-itens` por um **combobox pesquisável em JS puro** + **edição inline do nome proposto pela IA**:

### Comportamento obrigatório do combobox de produto
1. Helper de normalização sem acento em `js/comum.js`:
   ```js
   function normBusca(s) {
     return String(s || '').normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase().trim();
   }
   ```
2. Em cada linha `idx` de `#ed-itens`:
   - Renderizar um contêiner `.combo-wrap` contendo:
     - `<input type="text" class="input combo-input" ...>` mostrando:
       - Se `it.produto_id > 0`: nome canônico do produto selecionado.
       - Senão, se `it.novo_produto_nome`: `"✨ " + it.novo_produto_nome` (editável diretamente: se o usuário editar o texto e sair sem escolher produto existente, atualiza `it.novo_produto_nome` removendo o prefixo `"✨ "`!).
       - Senão: vazio com placeholder `"Buscar produto ou criar..."`.
     - Dropdown `.combo-lista` (posicionado `position: absolute`, `z-index: 40`, `max-height: 240px; overflow-y: auto`) aberto no `focus`/`input`:
       - Filtra `estado.produtos` por `normBusca(p.nome)` e também por `p.aliases` (máximo 30 resultados renderizados por performance).
       - Sempre mostra no topo (se texto digitado não bater 100% com produto existente): opção `✨ Criar "<texto digitado>" ao confirmar` (define `it.produto_id = 0`, `it.novo_produto_nome = textoDigitado`, `it.sugestao_ia = false`).
       - Sempre mostra opção `— sem produto —` (limpa `produto_id` e `novo_produto_nome`).
       - Sempre mostra opção `＋ Criar produto completo (modal)…` (abre `#modal-produto` preenchido).
       - Suporte a teclado: `ArrowDown`, `ArrowUp`, `Enter` (seleciona ativo), `Escape` (fecha).
   - **Atenção:** evitar perder o clique do dropdown por causa do `blur` do input — usar `onmousedown="event.preventDefault(); ..."` nos itens da lista.

## 1.5 Mesclar Produtos e Mesclar Mercados (`internal/catalogo/catalogo.go`, `internal/janelas/app.go`, `js/catalogo.js`)

### Backend (`internal/catalogo/catalogo.go`)
Adicionar dois métodos transacionais:

1. **`MesclarProdutos(origemID, destinoID int64) error`**
   - Valida `origemID > 0 && destinoID > 0 && origemID != destinoID`.
   - Abre transação `tx := s.C.Begin()`.
   - Confirma que ambos existem em `products` (senão erro claro).
   - Se o destino tem `ean IS NULL` e a origem tem `ean IS NOT NULL`: salvar `origemEAN` em memória, limpar `UPDATE products SET ean=NULL WHERE id=?` (origem) antes de atualizar o destino (senão viola `UNIQUE` no `ean` durante o UPDATE!).
   - Reapontar `UPDATE items SET product_id=? WHERE product_id=?` (`destinoID, origemID`).
   - Reapontar `UPDATE shopping_list_items SET product_id=? WHERE product_id=?` (`destinoID, origemID`).
   - Reapontar aliases: `UPDATE product_aliases SET product_id=? WHERE product_id=?` (`destinoID, origemID`). (Como `alias` é `UNIQUE` globalmente, não haverá conflito de chave única ao trocar `product_id`!)
   - Aprender o nome canônico antigo da origem como alias do destino: `AprenderAliasCom(tx, destinoID, origemNome, "manual")`.
   - Se destino não tinha `ean` e origem tinha: `UPDATE products SET ean=? WHERE id=?` (`origemEAN, destinoID`).
   - Apagar origem: `DELETE FROM products WHERE id=?` (`origemID`).
   - `tx.Commit()`.

2. **`MesclarMercados(origemID, destinoID int64) error`**
   - Valida `origemID > 0 && destinoID > 0 && origemID != destinoID`.
   - Abre transação `tx := s.C.Begin()`.
   - Confirma que ambos existem em `stores`.
   - Se destino tem `cnpj IS NULL` e origem tem `cnpj IS NOT NULL`: guardar `origemCNPJ`, zerar na origem (`SET cnpj=NULL`) e copiar para o destino.
   - Reapontar `UPDATE purchases SET store_id=? WHERE store_id=?` (`destinoID, origemID`).
   - Apagar origem: `DELETE FROM stores WHERE id=?` (`origemID`).
   - `tx.Commit()`.

### Ponte Wails (`internal/janelas/app.go`)
- `MesclarProdutos(origemID, destinoID int64) error`
- `MesclarMercados(origemID, destinoID int64) error`

### Frontend (`index.html`, `js/catalogo.js`)
- Na tabela de Produtos: botão `⇄` ("Mesclar em...") que abre um modal `#modal-mesclar` perguntando qual produto vai **permanecer** (select pesquisável ou select com todos menos a origem) com aviso claro: *"Todos os itens de compras e aliases de X serão movidos para Y, e X será excluído."*
- Na tabela de Mercados: mesmo botão `⇄` ("Mesclar em...") reusando `#modal-mesclar`.

## 1.6 Testes obrigatórios da Fase 1
- `internal/captura/servidor_test.go`:
  - Rejeita token ausente/inválido (`401`), aceita `OPTIONS` com headers CORS + `Access-Control-Allow-Private-Network: true` (`204`), rejeita método `GET` (`405`), rejeita corpo > 8 MB, rejeita HTML vazio (`400`), aceita POST válido e chama callback (`200`), descarta URL fora de `.gov.br`.
- `internal/catalogo/catalogo_test.go`:
  - `TestMesclarProdutos`: move itens, move aliases, copia EAN se destino não tinha, não sobrescreve EAN do destino se já tinha, rejeita `origem == destino`, remove origem.
  - `TestMesclarMercados`: move compras, copia CNPJ se destino não tinha, remove origem.
- `internal/janelas/config_test.go`:
  - Token gerado automaticamente na 1ª carga e preservado quando `SalvarConfig` é chamado com `TokenCaptura: ""`.

---

# FASE 2 — Modelo em 2 Níveis (`item_groups` + Embalagem) e Correção da IA

**Objetivo:** separar o **item genérico** (ex.: *Leite Integral*, *Café Torrado*) do **SKU/marca** (ex.: *Café Pilão 500g*), guardar peso/volume da embalagem no SKU para calcular `R$/kg`, `R$/L` e `R$/un` em todos os produtos, marcar `essencial` vs `extra` no item genérico e acabar com o truncamento alfabético de 300 produtos na IA.

## 2.1 Migration `internal/banco/migracoes/008_grupos_e_embalagens.sql`

Criar o arquivo **exatamente** com este SQL:

```sql
-- Fase 2: itens genéricos (famílias de produtos) + embalagem nos SKUs + preço base universal.

CREATE TABLE item_groups (
  id          INTEGER PRIMARY KEY,
  name        TEXT NOT NULL UNIQUE,           -- ex.: "Leite Integral", "Café Torrado", "Peito de Frango"
  category_id INTEGER REFERENCES categories(id),
  base_unit   TEXT NOT NULL DEFAULT 'un',     -- un | kg | L
  essential   INTEGER NOT NULL DEFAULT 1,     -- 1 = essencial (básico da casa), 0 = extra/supérfluo
  created_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

ALTER TABLE products ADD COLUMN group_id  INTEGER REFERENCES item_groups(id) ON DELETE SET NULL;
ALTER TABLE products ADD COLUMN pack_size REAL NOT NULL DEFAULT 0;   -- 0 = não informado; ex.: 500, 1, 12
ALTER TABLE products ADD COLUMN pack_unit TEXT NOT NULL DEFAULT '';  -- '' | un | kg | g | L | ml

CREATE INDEX idx_products_group ON products(group_id);

-- Propostas da IA em rascunhos (nascem só ao confirmar a compra):
ALTER TABLE items ADD COLUMN novo_grupo_nome TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN novo_pack_size  REAL NOT NULL DEFAULT 0;
ALTER TABLE items ADD COLUMN novo_pack_unit  TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN novo_essencial  INTEGER NOT NULL DEFAULT 1;

-- View de histórico de preços atualizada:
-- 1. Usa apelido do mercado quando existir: COALESCE(NULLIF(s.nickname,''), s.name).
-- 2. Expõe group_id, group_name, essential e category_id efetiva.
-- 3. Calcula base_unit_price_cents e base_unit cobrindo:
--    (a) itens pesados/medidos na linha (kg, g, L, ml);
--    (b) itens vendidos por unidade/embalagem cujo SKU tem pack_size > 0 e pack_unit válida;
--    (c) fallback por unidade da linha quando não há pack_size.
DROP VIEW IF EXISTS v_price_history;
CREATE VIEW v_price_history AS
SELECT pr.id                                        AS product_id,
       pr.canonical_name                            AS canonical_name,
       pr.group_id                                  AS group_id,
       COALESCE(g.name, '')                         AS group_name,
       COALESCE(g.essential, 1)                     AS essential,
       COALESCE(i.category_id, pr.category_id, g.category_id) AS category_id,
       s.id                                         AS store_id,
       COALESCE(NULLIF(s.nickname, ''), s.name)     AS store_name,
       p.id                                         AS purchase_id,
       p.purchased_at                               AS purchased_at,
       i.quantity                                   AS quantity,
       i.unit                                       AS unit,
       i.unit_price_cents                           AS unit_price_cents,
       i.total_cents                                AS total_cents,
       CASE
         -- Caso A: item já pesado/medido na nota (g/kg/ml/L)
         WHEN i.unit IN ('kg', 'g', 'L', 'ml') THEN
           (CASE WHEN i.quantity > 0 THEN i.total_cents * 1.0 / i.quantity
                 ELSE i.unit_price_cents * 1.0 END)
           * (CASE i.unit WHEN 'g' THEN 1000.0 WHEN 'ml' THEN 1000.0 ELSE 1.0 END)
         -- Caso B: item em 'un'/embalagem com pack_size > 0 no produto
         WHEN pr.pack_size > 0 AND pr.pack_unit IN ('kg', 'g', 'L', 'ml', 'un') THEN
           (CASE WHEN i.quantity > 0 THEN i.total_cents * 1.0 / (i.quantity * pr.pack_size)
                 ELSE i.unit_price_cents * 1.0 / pr.pack_size END)
           * (CASE pr.pack_unit WHEN 'g' THEN 1000.0 WHEN 'ml' THEN 1000.0 ELSE 1.0 END)
         -- Caso C: sem embalagem conhecida → preço por unidade da linha
         ELSE
           (CASE WHEN i.quantity > 0 THEN i.total_cents * 1.0 / i.quantity
                 ELSE i.unit_price_cents * 1.0 END)
       END AS base_unit_price_cents,
       CASE
         WHEN i.unit = 'g'  THEN 'kg'
         WHEN i.unit = 'ml' THEN 'L'
         WHEN i.unit IN ('kg', 'L') THEN i.unit
         WHEN pr.pack_size > 0 AND pr.pack_unit = 'g'  THEN 'kg'
         WHEN pr.pack_size > 0 AND pr.pack_unit = 'ml' THEN 'L'
         WHEN pr.pack_size > 0 AND pr.pack_unit IN ('kg', 'L', 'un') THEN pr.pack_unit
         ELSE i.unit
       END AS base_unit
FROM items i
JOIN purchases p       ON p.id = i.purchase_id AND p.status = 'confirmed'
JOIN products pr       ON pr.id = i.product_id
LEFT JOIN item_groups g ON g.id = pr.group_id
LEFT JOIN stores s     ON s.id = p.store_id;

-- Também atualizar v_monthly_category para herdar categoria do item_group se o produto não tiver categoria própria:
DROP VIEW IF EXISTS v_monthly_category;
CREATE VIEW v_monthly_category AS
SELECT strftime('%Y-%m', p.purchased_at)                       AS month,
       COALESCE(i.category_id, pr.category_id, g.category_id)  AS category_id,
       SUM(i.total_cents)                                      AS total_cents
FROM items i
JOIN purchases p        ON p.id = i.purchase_id AND p.status = 'confirmed'
LEFT JOIN products pr   ON pr.id = i.product_id
LEFT JOIN item_groups g ON g.id = pr.group_id
GROUP BY month, COALESCE(i.category_id, pr.category_id, g.category_id);
```

> **Verificação matemática obrigatória para `v_price_history`:**
> - 2 pacotes de Café 500g (`quantity=2`, `unit='un'`, `total_cents=3600`, `pack_size=500`, `pack_unit='g'`):
>   `3600 / (2 * 500) * 1000 = 3600` (R$ 36,00/kg), `base_unit='kg'`.
> - 1 pacote de Café 250g (`quantity=1`, `unit='un'`, `total_cents=1990`, `pack_size=250`, `pack_unit='g'`):
>   `1990 / (1 * 250) * 1000 = 7960` (R$ 79,60/kg), `base_unit='kg'`.
> - 1 fardo de Papel Higiênico 12 rolos (`quantity=1`, `unit='un'`, `total_cents=2400`, `pack_size=12`, `pack_unit='un'`):
>   `2400 / (1 * 12) * 1 = 200` (R$ 2,00/un), `base_unit='un'`.
> - 0,350 kg de Queijo (`quantity=0.35`, `unit='kg'`, `total_cents=1750`, `pack_size=0`, `pack_unit=''`):
>   `1750 / 0.35 * 1 = 5000` (R$ 50,00/kg), `base_unit='kg'`.

## 2.2 Catálogo (`internal/catalogo/catalogo.go`)

### Novas structs e campos
```go
type GrupoItem struct {
    ID            int64  `json:"id"`
    Nome          string `json:"nome"`
    CategoriaID   int64  `json:"categoria_id"`
    CategoriaNome string `json:"categoria_nome"`
    Cor           string `json:"cor"`
    UnidadeBase   string `json:"unidade_base"` // un | kg | L
    Essencial     bool   `json:"essencial"`
    NumProdutos   int    `json:"num_produtos"`
}

type Produto struct {
    ID            int64    `json:"id"`
    Nome          string   `json:"nome"`
    CategoriaID   int64    `json:"categoria_id"`
    CategoriaNome string   `json:"categoria_nome"`
    GrupoID       int64    `json:"grupo_id"`
    GrupoNome     string   `json:"grupo_nome"`
    Essencial     bool     `json:"essencial"`
    EAN           string   `json:"ean"`
    Unidade       string   `json:"unidade"`
    PackSize      float64  `json:"pack_size"`
    PackUnit      string   `json:"pack_unit"`
    Aliases       []string `json:"aliases"`
}
```

### Novos métodos obrigatórios em `catalogo.Servico`
1. `ListarGrupos(busca string) ([]GrupoItem, error)` — retorna todos os grupos (sempre inicializado como `[]GrupoItem{}`), com `COUNT(p.id)` para `NumProdutos`, ordenados por `g.name`.
2. `SalvarGrupo(g GrupoItem) (int64, error)`:
   - Valida `Nome != ""`, normaliza `UnidadeBase` para `"kg"`, `"L"` ou `"un"` (usando `unidades.Base(unidades.Normalizar(g.UnidadeBase))`).
   - Traduz violação UNIQUE de `item_groups.name` para `"já existe um item genérico com o nome %q"`.
3. `ExcluirGrupo(id int64) error`:
   - Bloqueia se houver produtos vinculados (`SELECT COUNT(*) FROM products WHERE group_id=?`) retornando mensagem orientando a mesclar ou desvincular antes.
4. `MesclarGrupos(origemID, destinoID int64) error`:
   - Transacional: valida `origemID != destinoID`, move `UPDATE products SET group_id=? WHERE group_id=?`, apaga `DELETE FROM item_groups WHERE id=?`.
5. `GrupoPorNomeOuCriarCom(ex Executor, nome string, categoriaID int64, unidadeBase string, essencial bool) (int64, error)`:
   - Upsert idempotente com `ON CONFLICT(name) DO UPDATE SET name=excluded.name RETURNING id` (mesmo padrão de `ProdutoPorNomeOuCriarCom`).
   - Se `unidadeBase` for `g`→`kg`, `ml`→`L`, outros→`un`.
6. Atualizar `ProdutoPorNomeOuCriarCom` para aceitar/gravar `groupID int64, packSize float64, packUnit string` (ou criar `ProdutoPorNomeOuCriarComDetalhesCom` mantendo compatibilidade com os testes existentes!):
   - **Importante:** se o produto já existir pelo `canonical_name` (`ON CONFLICT`), preencher `group_id` se estiver `NULL` e preencher `pack_size`/`pack_unit` se `pack_size = 0`, sem sobrescrever edições manuais prévias.
7. Atualizar `ListarProdutos(busca string)` e `SalvarProduto(p Produto)`:
   - `ListarProdutos` faz `LEFT JOIN item_groups g ON g.id = p.group_id`, busca também por `g.name LIKE ?`, e carrega `group_id`, `group_name`, `pack_size`, `pack_unit`, `COALESCE(g.essential, 1)`.
   - `SalvarProduto` valida `p.PackSize >= 0`; se `p.PackSize > 0`, normaliza `p.PackUnit = unidades.Normalizar(p.PackUnit)` e exige que seja um de `un|kg|g|L|ml`; se `p.PackSize == 0`, grava `pack_unit = ""`.
   - Em `MesclarProdutos(origemID, destinoID)`: se destino tiver `group_id IS NULL` e origem tiver `group_id`, copiar `group_id`; se destino tiver `pack_size = 0` e origem tiver `pack_size > 0`, copiar `pack_size` e `pack_unit`.
   - Em `ExcluirCategoria(id)`: checar também `SELECT COUNT(*) FROM item_groups WHERE category_id=?` antes de excluir!
8. **`ListarProdutosParaIA(limite int) ([]Produto, error)`** (substitui o corte alfabético de `app.go:585`):
   - Query que ordena produtos por **relevância** (frequência de compra nos últimos 180 dias + data da última compra DESC, desempate por `p.id DESC`):
     ```sql
     SELECT p.id, p.canonical_name, COALESCE(p.group_id, 0), COALESCE(g.name, ''), p.pack_size, p.pack_unit
     FROM products p
     LEFT JOIN item_groups g ON g.id = p.group_id
     LEFT JOIN items i ON i.product_id = p.id
     LEFT JOIN purchases pu ON pu.id = i.purchase_id AND pu.status = 'confirmed'
       AND pu.purchased_at >= date('now', '-180 days')
     GROUP BY p.id
     ORDER BY COUNT(pu.id) DESC, MAX(pu.purchased_at) DESC, p.id DESC
     LIMIT ?
     ```
   - Sempre passar `limite = 200` (junto com todos os `item_groups`, até `300`).

## 2.3 Compras (`internal/compras/compras.go`)

1. Adicionar em `compras.Item`:
   ```go
   GrupoID         int64   `json:"grupo_id"`
   GrupoNome       string  `json:"grupo_nome"`
   NovoGrupoNome   string  `json:"novo_grupo_nome"`
   NovoPackSize    float64 `json:"novo_pack_size"`
   NovoPackUnit    string  `json:"novo_pack_unit"`
   NovoEssencial   bool    `json:"novo_essencial"`
   ```
2. Em `Criar` e `Obter`: ler/gravar `novo_grupo_nome`, `novo_pack_size`, `novo_pack_unit`, `novo_essencial`; no `Obter`, fazer `LEFT JOIN item_groups g ON g.id = pr.group_id` e herdar categoria com `COALESCE(i.category_id, pr.category_id, g.category_id, 0)`.
3. Em `Confirmar(c Compra)` (dentro da **mesma transação única**):
   - Antes de criar novos produtos propostos (`it.ProdutoID == 0 && it.NovoProdutoNome != ""`):
     - Se `it.GrupoID == 0 && strings.TrimSpace(it.NovoGrupoNome) != ""`:
       - Derivar `unidadeBase` via `unidades.Base(unidades.Normalizar(it.NovoPackUnit))` (se `NovoPackSize > 0`) ou `unidades.Base(it.Unidade)`.
       - Chamar `catalogo.GrupoPorNomeOuCriarCom(tx, it.NovoGrupoNome, it.CategoriaID, unidadeBase, it.NovoEssencial)` (com cache local `gruposCriados := map[string]int64{}`).
       - Atribuir `it.GrupoID = gid`.
     - Chamar `catalogo.ProdutoPorNomeOuCriarComDetalhesCom(tx, nome, it.CategoriaID, un, it.GrupoID, it.NovoPackSize, it.NovoPackUnit)`.
   - Ao gravar os itens confirmados, limpar `sugestao_ia=0, novo_produto_nome='', novo_grupo_nome='', novo_pack_size=0, novo_pack_unit=''`.

## 2.4 Classificador de IA (`internal/extracao/classificar.go` e `internal/janelas/app.go`)

1. Atualizar `PedidoClassificacao`:
   ```go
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
   ```
2. Atualizar `Sugestao` e `esquemaClassificacao()`:
   ```go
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
   ```
3. Atualizar `promptClassificacao` com regras cristalinas:
   - `grupo_id`: ID de um item genérico da lista `grupos` (ex.: "Leite Integral", "Café Torrado", "Arroz Branco", "Peito de Frango", "Sabão Líquido") — **sem marca e sem tamanho**. Se não existir em `grupos`, devolver `grupo_id: 0` e preencher `nome_grupo` com nome curto genérico em português (sem marca e sem peso/volume).
   - `essencial`: `true` para alimentação básica, hortifruti, carnes comuns, limpeza e higiene essenciais; `false` para doces, chocolates, salgadinhos, refrigerantes, bebidas alcoólicas, sobremesas, conveniências/indulgências.
   - `produto_id`: ID da lista `produtos` SOMENTE se for o mesmo produto (mesma marca, variante e tamanho). Caso contrário `0` e preencher `nome_produto`.
   - `pack_size` e `pack_unit`: se o item for vendido em embalagem com conteúdo líquido identificável no nome (ex.: `"CAFÉ PILÃO 500G"` → `pack_size: 500, pack_unit: "g"`; `"LEITE PIRAC 1L"` → `pack_size: 1, pack_unit: "L"`; `"PAPEL HIG 12UN"` → `pack_size: 12, pack_unit: "un"`). Para itens pesados na balança (`KG`) ou sem tamanho identificável, devolver `pack_size: 0, pack_unit: ""`.
4. Em `app.go:sugerirClassificacao`:
   - Carregar `grupos` (`ListarGrupos("")`, limitar em 300) e `prods` via `ListarProdutosParaIA(200)`.
   - Validar `s.GrupoID` contra `gruposValidos[s.GrupoID]`.
   - Validar `s.PackSize`: só aceitar se `s.PackSize > 0 && s.PackSize <= 100000` e `unidades.Normalizar(s.PackUnit)` pertencer a `{"un","kg","g","L","ml"}`.
   - Em `SugerirAgora(id)`: limpar também `GrupoID`, `NovoGrupoNome`, `NovoPackSize`, `NovoPackUnit` dos itens marcados com `SugestaoIA == true`.

## 2.5 Frontend da Fase 2 (`index.html`, `js/catalogo.js`, `js/compras.js`, `js/comum.js`)

1. Em `comum.js`: carregar `estado.grupos = await chamar('ListarGrupos', '')` dentro de `recarregarBase()`.
2. Na página **Produtos** (`#page-produtos`):
   - Adicionar abas simples no topo da página: **Itens Genéricos (Famílias)** | **Produtos (SKUs)**.
   - Na aba **Itens Genéricos**: tabela com Nome, Categoria, Unidade base (`kg`/`L`/`un`), Tipo (badge `Essencial` verde ou `Extra` amarelo — clicável para alternar rápido ou via modal), Nº de marcas/SKUs, e botões `📈` (abre histórico/comparativo unificado do grupo!), `Editar`, `⇄ Mesclar`, `✕`.
   - No modal de **Produto** (`#modal-produto`): adicionar campos `Item genérico` (`<select id="mp-grupo">`), `Conteúdo da embalagem` (`<input id="mp-pack-size" type="number" step="any" min="0">` + `<select id="mp-pack-unit">` com `""`, `g`, `kg`, `ml`, `L`, `un`).
3. No **Editor de Compra** (`#ed-itens` em `compras.js`):
   - Quando um item tem proposta de novo produto (`novo_produto_nome`), exibir logo abaixo do combobox uma micro-linha editável/resumo: `Grupo: <nome> · Emb.: 500g · Essencial/Extra` (com clique para ajustar rapidamente ou trocar essencial/extra antes de confirmar).

## 2.6 Testes obrigatórios da Fase 2
- `internal/banco/banco_test.go`: aplicar migration `008` sobre banco pré-populado na versão 7; verificar que dados antigos não quebram e `v_price_history` funciona com e sem `pack_size`.
- `internal/analises/analises_test.go`: testar os 4 casos matemáticos de `v_price_history` (balança `kg`/`g`, embalagem `500g` em `un`, embalagem `250g` em `un`, embalagem `12 un` em `un`, sem `pack_size`, e `quantity = 0`).
- `internal/catalogo/catalogo_test.go`: CRUD de `GrupoItem`, `MesclarGrupos`, `ListarProdutosParaIA` retorna os mais frequentes/recentes (e não ordem alfabética).
- `internal/compras/compras_test.go`: `Confirmar` cria `item_group` + `product` com `pack_size`/`pack_unit` numa transação única; rollback em erro não deixa grupo órfão.
- `internal/janelas/ia_test.go`: IA propondo `grupo_id`, `nome_grupo`, `pack_size`/`pack_unit` e `essencial` é validada e aplicada corretamente.

---

# FASE 3 — Comparador Real de Mercados

**Objetivo:** responder objetivamente *"qual mercado é mais barato para a minha cesta?"*, *"qual mercado compensa para cada categoria?"* e *"onde cada item genérico custou menos?"*, corrigindo também o uso de apelidos (`nickname`) em todo o app.

## 3.1 Correção de apelidos em todo o backend
Substituir `COALESCE(s.name,'')` / `COALESCE(st.name,'')` por `COALESCE(NULLIF(s.nickname,''), s.name, '')` em:
- `internal/compras/compras.go` (`consultaCompra`, `Listar`)
- `internal/analises/analises.go` (`ultimasDoMes`, `RankingMercados`)
- `v_price_history` (já corrigido na migration `008`)

## 3.2 Novo arquivo `internal/analises/mercados.go`

Criar `internal/analises/mercados.go` com as structs e algoritmos **exatos** abaixo:

```go
package analises

type EstatMercado struct {
    MercadoID             int64   `json:"mercado_id"`
    MercadoNome           string  `json:"mercado_nome"`
    NumCompras            int     `json:"num_compras"`
    TotalCentavos         int64   `json:"total_centavos"`
    DescontoTotalCentavos int64   `json:"desconto_total_centavos"`
    DescontoMedioPct      float64 `json:"desconto_medio_pct"` // SUM(discount) / SUM(total + discount) * 100
    TicketMedio           int64   `json:"ticket_medio"`
}

type IndiceMercado struct {
    MercadoID       int64   `json:"mercado_id"`
    MercadoNome     string  `json:"mercado_nome"`
    IndicePct       float64 `json:"indice_pct"`       // ex.: -8.4 (8,4% abaixo da média) ou +5.2 (5,2% acima)
    ItensComparados int     `json:"itens_comparados"` // nº de item_groups em comum (≥2 mercados)
    NumObservacoes  int     `json:"num_observacoes"`  // total de linhas usadas no cálculo
    AmostraBaixa    bool    `json:"amostra_baixa"`    // true quando ItensComparados < 3
}

type MercadoNaCategoria struct {
    MercadoID       int64   `json:"mercado_id"`
    MercadoNome     string  `json:"mercado_nome"`
    IndicePct       float64 `json:"indice_pct"`
    ItensComparados int     `json:"itens_comparados"`
}

type RankingCategoriaMercados struct {
    CategoriaID   int64                `json:"categoria_id"`
    CategoriaNome string               `json:"categoria_nome"`
    Cor           string               `json:"cor"`
    Mercados      []MercadoNaCategoria `json:"mercados"` // ordenados por IndicePct ASC
}

type PrecoMercadoGrupo struct {
    MercadoID         int64   `json:"mercado_id"`
    MercadoNome       string  `json:"mercado_nome"`
    MenorBaseCentavos float64 `json:"menor_base_centavos"`
    MediaBaseCentavos float64 `json:"media_base_centavos"`
    UltimoBaseCentavos float64 `json:"ultimo_base_centavos"`
    UltimaData        string  `json:"ultima_data"`
    NumCompras        int     `json:"num_compras"`
}

type PontoPrecoGrupo struct {
    Data              string  `json:"data"`
    MercadoNome       string  `json:"mercado_nome"`
    ProdutoNome       string  `json:"produto_nome"` // marca/SKU específico
    PrecoBaseCentavos float64 `json:"preco_base_centavos"`
    UnidadeBase       string  `json:"unidade_base"`
    TotalCentavos     int64   `json:"total_centavos"`
}

type ComparativoGrupo struct {
    GrupoID     int64               `json:"grupo_id"`
    GrupoNome   string              `json:"grupo_nome"`
    UnidadeBase string              `json:"unidade_base"`
    PorMercado  []PrecoMercadoGrupo `json:"por_mercado"` // ordenado por MediaBaseCentavos ASC
    Historico   []PontoPrecoGrupo   `json:"historico"`   // ordenado por Data DESC
}
```

### Algoritmo exato de `IndiceCestaMercados(diasJanela int)`
1. Se `diasJanela <= 0`, usar `90`. Data de corte em Go: `corte := time.Now().AddDate(0, 0, -diasJanela).Format("2006-01-02")` (para facilitar testes determinísticos, criar helper interno `indiceCestaDesde(corteISO string)` que os testes chamam com data fixa!).
2. Buscar em `v_price_history`:
   ```sql
   SELECT v.group_id, v.store_id, v.store_name, v.base_unit, g.base_unit,
          AVG(v.base_unit_price_cents), COUNT(*), SUM(v.total_cents)
   FROM v_price_history v
   JOIN item_groups g ON g.id = v.group_id
   WHERE v.group_id IS NOT NULL
     AND v.store_id IS NOT NULL
     AND v.purchased_at >= ?
     AND v.base_unit = g.base_unit
   GROUP BY v.group_id, v.store_id
   ```
   > **Por que `v.base_unit = g.base_unit`?** Evita misturar um SKU ainda sem `pack_size` (`un`) com SKUs já normalizados em `kg` dentro do mesmo grupo.
3. Filtrar em Go: manter apenas `group_id` que apareçam em **≥ 2 mercados distintos**.
4. Para cada `group_id` comparável:
   - `precoRef[g]` = média aritmética simples dos `avgPrice` dos mercados que têm `g` (assim todos os mercados pesam igualmente na referência).
   - `peso[g]` = soma de `SUM(v.total_cents)` de `g` em todos os mercados na janela (se `0`, usar `1`).
5. Para cada mercado `m` presente nos grupos comparáveis:
   - `somaPonderada = Σ (peso[g] * (avgPrice(g, m) - precoRef[g]) / precoRef[g])`
   - `somaPesos = Σ peso[g]`
   - `IndicePct = math.Round((somaPonderada / somaPesos) * 1000) / 10` (1 casa decimal, ex.: `-8.4`).
   - `AmostraBaixa = ItensComparados < 3`.
6. Ordenar o resultado: primeiro os com `AmostraBaixa == false` por `IndicePct ASC`, depois os com `AmostraBaixa == true` por `IndicePct ASC` (desempate por `MercadoNome ASC`). Sempre inicializar slice como `[]IndiceMercado{}`.

### Algoritmo exato de `MelhorMercadoPorCategoria(diasJanela int)`
- Reutilizar exatamente a mesma lógica de `IndiceCestaMercados`, particionada por `g.category_id` (descartar categorias onde nenhum `group_id` apareceu em ≥ 2 mercados).
- Ordenar categorias pelo total gasto na janela DESC; dentro de cada categoria, ordenar `Mercados` por `IndicePct ASC`.

### Algoritmo exato de `ComparativoPorGrupo(groupID int64, diasJanela int)`
- `PorMercado`: filtra `v_price_history` por `group_id = ?` e `base_unit = g.base_unit` (e `purchased_at >= corte` se `diasJanela > 0`). Agrupa por `store_id` calculando `MIN`, `AVG`, `COUNT`, e pega o `UltimoBaseCentavos` + `UltimaData` da observação mais recente (`ORDER BY purchased_at DESC, purchase_id DESC`).
- `Historico`: lista todas as observações de `v_price_history` daquele `group_id` ordenadas por `purchased_at DESC` (incluindo `canonical_name` para o usuário ver qual marca foi comprada em cada dia).

### Atualização de `RankingMercados(diasJanela int)`
- Aceitar `diasJanela int` (`0` = todo o histórico).
- Retornar `MercadoID`, `MercadoNome` (apelido), `NumCompras`, `TotalCentavos`, `DescontoTotalCentavos`, `DescontoMedioPct` (`bruto = Total + Desconto`; se `bruto > 0`, `round(Desconto / bruto * 1000) / 10`), `TicketMedio`.

## 3.3 Ponte Wails e Frontend da Fase 3
- Expor em `internal/janelas/app.go`:
  - `RankingMercadosJanela(dias int) ([]analises.EstatMercado, error)` (manter `RankingMercados()` chamando `RankingMercadosJanela(0)` para não quebrar testes existentes!)
  - `IndiceCestaMercados(dias int) ([]analises.IndiceMercado, error)`
  - `MelhorMercadoPorCategoria(dias int) ([]analises.RankingCategoriaMercados, error)`
  - `ComparativoPorGrupo(grupoID int64, dias int) (analises.ComparativoGrupo, error)`
- Na página **Mercados** (`#page-mercados`):
  - Adicionar seletor de janela no cabeçalho: `Últimos 30 dias` / `90 dias (padrão)` / `180 dias` / `1 ano` / `Tudo`.
  - **Painel 1 — Índice de Cesta Equivalente ("Onde sai mais barato"):** tabela com Mercado, Diferença vs. média (badge verde se `< 0%`, vermelho se `> 0%`), Itens em comum (com aviso `"poucos itens"` se `< 3`) e Observações. Se vazio, explicar em 1 frase: *"Compre os mesmos itens genéricos em pelo menos 2 mercados nesta janela para ver o índice."*
  - **Painel 2 — Melhor mercado por categoria:** grade/tabela mostrando para cada categoria os mercados ordenados do mais barato ao mais caro com % e nº de itens comparados.
  - **Painel 3 — Volume e descontos:** tabela atual de mercados agora mostrando Compras, Total pago, Ticket médio e **Desconto médio (%)**.
  - **Painel 4 — Cadastro de mercados:** tabela atual com botões `Editar` e `⇄ Mesclar`.
- Modal `#modal-precos`: quando aberto a partir de um **Item Genérico**, renderizar em cima o comparativo resumido por mercado (`PorMercado`: Menor / Médio / Último) e embaixo a tabela cronológica com a coluna extra **Marca/SKU**.

## 3.4 Testes obrigatórios da Fase 3
- `internal/analises/mercados_test.go`:
  - `TestIndiceCestaMercados`: 2 mercados com 3 itens genéricos em comum (um mercado 10% mais barato em todos → `IndicePct == -5.3` e `+5.3` aprox., verificar sinal, ordenação, ponderação por gasto e exclusão de itens exclusivos de 1 mercado).
  - `TestIndiceCestaIgnoraUnidadeIncompativel`: item sem `pack_size` (`un`) dentro de grupo `kg` não contamina o índice.
  - `TestIndiceCestaJanelaTempo`: compras fora da janela de 90 dias ficam de fora.
  - `TestMelhorMercadoPorCategoria`: Mercado A ganha em Hortifruti e Mercado B ganha em Limpeza.
  - `TestRankingMercadosDescontoEApelido`: verifica que `nickname` sobrescreve `name` e `DescontoMedioPct` é calculado corretamente.

---

# FASE 4 — Painel de Padrões de Gasto (Microscópio Mensal/Trimestral)

**Objetivo:** transformar o app num painel real de leitura de comportamento de compra — evolução mensal, metas, drill-down por categoria, Pareto de itens, Essencial vs. Extra, inflação pessoal e compras grandes vs. idas picadas.

## 4.1 Migration `internal/banco/migracoes/009_metas_gasto.sql`

Criar **exatamente** com este SQL:

```sql
-- Fase 4: metas mensais de gasto por categoria (a meta mensal total fica em settings['meta_mensal_centavos']).
CREATE TABLE category_budgets (
  category_id INTEGER PRIMARY KEY REFERENCES categories(id) ON DELETE CASCADE,
  limit_cents INTEGER NOT NULL CHECK (limit_cents >= 0)
);
```

## 4.2 Análises de padrões (`internal/analises/padroes.go`)

Criar `internal/analises/padroes.go` com as structs e regras **exatas**:

```go
package analises

type Metas struct {
    MensalCentavos int64            `json:"mensal_centavos"` // 0 = sem meta definida
    PorCategoria   map[int64]int64  `json:"por_categoria"`   // category_id → centavos (só > 0)
}

type QuebraEssencial struct {
    EssencialCentavos int64   `json:"essencial_centavos"`
    ExtraCentavos     int64   `json:"extra_centavos"`
    SemGrupoCentavos  int64   `json:"sem_grupo_centavos"`
    PctEssencial      float64 `json:"pct_essencial"` // sobre essencial + extra (0 se ambos 0)
    PctExtra          float64 `json:"pct_extra"`
}

type PontoMes struct {
    Mes               string `json:"mes"` // "2026-12"
    TotalCentavos     int64  `json:"total_centavos"`
    DescontoCentavos  int64  `json:"desconto_centavos"`
    NumCompras        int    `json:"num_compras"`
    EssencialCentavos int64  `json:"essencial_centavos"`
    ExtraCentavos     int64  `json:"extra_centavos"`
}

type Evolucao struct {
    Meses            []PontoMes `json:"meses"` // ordem cronológica ASC (últimos N meses com compras)
    Media3MCentavos  int64      `json:"media_3m_centavos"` // média dos até 3 meses ANTERIORES ao mesRef
    Media6MCentavos  int64      `json:"media_6m_centavos"` // média dos até 6 meses ANTERIORES ao mesRef
    MetaMensal       int64      `json:"meta_mensal_centavos"`
}

type ItemDrillDown struct {
    Nome           string  `json:"nome"`       // nome do grupo, ou produto, ou raw_name
    GrupoID        int64   `json:"grupo_id"`
    Essencial      *bool   `json:"essencial"`  // nil se sem grupo
    TotalCentavos  int64   `json:"total_centavos"`
    NumOcorrencias int     `json:"num_ocorrencias"`
    PctCategoria   float64 `json:"pct_categoria"`
}

type LancamentoDrillDown struct {
    CompraID      int64   `json:"compra_id"`
    Data          string  `json:"data"`
    MercadoNome   string  `json:"mercado_nome"`
    NomeBruto     string  `json:"nome_bruto"`
    Quantidade    float64 `json:"quantidade"`
    Unidade       string  `json:"unidade"`
    TotalCentavos int64   `json:"total_centavos"`
}

type DetalheCategoria struct {
    Mes           string                `json:"mes"`
    CategoriaID   int64                 `json:"categoria_id"`
    CategoriaNome string                `json:"categoria_nome"`
    TotalCentavos int64                 `json:"total_centavos"`
    PorItem       []ItemDrillDown       `json:"por_item"`    // ordenado por TotalCentavos DESC
    Lancamentos   []LancamentoDrillDown `json:"lancamentos"` // ordenado por Data DESC
}

type ItemPareto struct {
    Nome          string  `json:"nome"`
    GrupoID       int64   `json:"grupo_id"`
    CategoriaNome string  `json:"categoria_nome"`
    Cor           string  `json:"cor"`
    Essencial     *bool   `json:"essencial"`
    TotalCentavos int64   `json:"total_centavos"`
    PctTotal      float64 `json:"pct_total"`
    PctAcumulado  float64 `json:"pct_acumulado"`
    NumCompras    int     `json:"num_compras"`
}

type ItemInflacao struct {
    GrupoID             int64   `json:"grupo_id"`
    GrupoNome           string  `json:"grupo_nome"`
    UnidadeBase         string  `json:"unidade_base"`
    PrimeiroPrecoBase   float64 `json:"primeiro_preco_base"`
    PrimeiraData        string  `json:"primeira_data"`
    UltimoPrecoBase     float64 `json:"ultimo_preco_base"`
    UltimaData          string  `json:"ultima_data"`
    VariacaoPct         float64 `json:"variacao_pct"` // (ultimo - primeiro) / primeiro * 100
    NumCompras          int     `json:"num_compras"`
    GastoJanelaCentavos int64   `json:"gasto_janela_centavos"`
}

type ResumoInflacao struct {
    IndicePessoalPct float64        `json:"indice_pessoal_pct"` // média ponderada pelo gasto na janela
    Itens            []ItemInflacao `json:"itens"`              // ordenado por VariacaoPct DESC
}

type FaixaCompra struct {
    Faixa         string  `json:"faixa"` // "Pequena (< R$ 100)" | "Média (R$ 100–300)" | "Grande (≥ R$ 300)"
    NumCompras    int     `json:"num_compras"`
    TotalCentavos int64   `json:"total_centavos"`
    PctTotal      float64 `json:"pct_total"`
    TicketMedio   int64   `json:"ticket_medio"`
}

type PadraoFrequencia struct {
    TotalCompras       int           `json:"total_compras"`
    TotalCentavos      int64         `json:"total_centavos"`
    IntervaloMedioDias float64       `json:"intervalo_medio_dias"` // 0 se < 2 compras
    Faixas             []FaixaCompra `json:"faixas"`
}
```

### Regras exatas de cálculo (zero ambiguidade)
1. **`ObterMetas()` / `SalvarMetas(m Metas)`**:
   - `MensalCentavos` lido/gravado em `settings` na chave `'meta_mensal_centavos'` (string inteira; rejeitar `< 0`).
   - `PorCategoria` gravado em `category_budgets` dentro de uma transação: `DELETE FROM category_budgets` e insere cada par com `limit_cents > 0`.
   - Sempre inicializar `PorCategoria: map[int64]int64{}`.
2. **Estender `ResumoMes` em `internal/analises/analises.go`**:
   - Adicionar campos em `ResumoMes`:
     - `Essencial QuebraEssencial` (`json:"essencial"`)
     - `MetaMensalCentavos int64` (`json:"meta_mensal_centavos"`)
     - `Media3MCentavos int64` (`json:"media_3m_centavos"`)
   - Adicionar campo em `GastoCategoria`:
     - `MetaCentavos int64` (`json:"meta_centavos"`) — preenchido a partir de `category_budgets` (0 se não definida).
   - **ATENÇÃO:** NÃO alterar o valor de `Centavos` nas barras nem a barra `"Não detalhado"` — a invariante `Σ barras − desconto = total pago` deve permanecer intacta!
3. **`EvolucaoMensal(mesRef string, numMeses int)`**:
   - Padrão `numMeses = 12`.
   - Seleciona os últimos `numMeses` meses distintos com compras confirmadas (`<= mesRef` se `mesRef != ""`), ordenados cronologicamente `ASC`.
   - `Media3MCentavos`: média arredondada (`mediaArredondada`) dos até 3 meses **estritamente anteriores** a `mesRef` que possuem compras confirmadas. Mesmo critério para `Media6MCentavos` (até 6 meses anteriores).
4. **`DetalheCategoriaNoMes(mes string, categoriaID int64)`**:
   - Filtra `items` de compras confirmadas em `mes` onde `COALESCE(i.category_id, pr.category_id, g.category_id, 0) = categoriaID`.
   - `PorItem`: agrupa por `COALESCE(g.id, 0)` quando tem grupo; se não tem grupo, agrupa por `COALESCE(pr.canonical_name, i.raw_name)`. Calcula `PctCategoria = round(itemTotal / catTotal * 1000) / 10`.
   - `Lancamentos`: retorna todas as linhas individuais daquela categoria no mês (limite 200) para auditoria e clique direto na compra.
5. **`ParetoItens(diasJanela int, limite int)`**:
   - Se `limite <= 0`, usar `20`. Se `diasJanela > 0`, filtrar `p.purchased_at >= corte`.
   - Agrupa `items.total_cents` de compras confirmadas por chave de agrupamento: `group_id` (se existir) → senão `product_id` → senão `UPPER(TRIM(raw_name))`.
   - `PctTotal` é calculado sobre a soma total de TODOS os itens na janela (não só dos Top 20!), e `PctAcumulado` acumula na ordem `TotalCentavos DESC`.
6. **`InflacaoPessoal(diasJanela int)`**:
   - Padrão `diasJanela = 180`.
   - Consulta `v_price_history` onde `group_id IS NOT NULL`, `base_unit = g.base_unit`, `purchased_at >= corte`, `base_unit_price_cents > 0`.
   - Agrupa por `group_id` em ordem cronológica (`purchased_at ASC, purchase_id ASC`).
   - Manter apenas grupos com **≥ 2 observações** E intervalo de pelo menos **14 dias** entre a primeira e a última data na janela (evita ruído de 2 compras na mesma semana).
   - `VariacaoPct = math.Round(((ultimo - primeiro) / primeiro) * 1000) / 10`.
   - `IndicePessoalPct`: média ponderada de `VariacaoPct` pelo `GastoJanelaCentavos` de cada grupo elegível.
7. **`PadraoFrequencia(diasJanela int)`** (aceita também filtro por mês via `mes string` opcional — se `mes != ""`, filtra `strftime('%Y-%m', purchased_at) = mes`; senão usa `diasJanela`):
   - Faixas fixas e exatas:
     - Pequena: `total_cents < 10000` (`< R$ 100,00`)
     - Média: `10000 <= total_cents && total_cents < 30000` (`R$ 100–R$ 299,99`)
     - Grande: `total_cents >= 30000` (`≥ R$ 300,00`)
   - `IntervaloMedioDias`: sobre as datas distintas ordenadas das compras confirmadas no período, média das diferenças em dias consecutivos (arredondado para 1 casa decimal; `0` se `< 2` datas distintas).

## 4.3 Ponte Wails e Frontend da Fase 4

### Ponte Wails (`internal/janelas/app.go`)
- `ObterMetas() (analises.Metas, error)`
- `SalvarMetas(m analises.Metas) error`
- `EvolucaoMensal(mesRef string, numMeses int) (analises.Evolucao, error)`
- `DetalheCategoriaNoMes(mes string, categoriaID int64) (analises.DetalheCategoria, error)`
- `ParetoItens(diasJanela, limite int) ([]analises.ItemPareto, error)`
- `InflacaoPessoal(diasJanela int) (analises.ResumoInflacao, error)`
- `PadraoFrequencia(mes string, diasJanela int) (analises.PadraoFrequencia, error)`

### Tela **Principal** (`index.html`, `js/principal.js`)
1. **Cards no topo (4 cards):**
   - **Total no mês:** valor + subtítulo comparando com Meta (barra fina ou `% da meta`, vermelho se `> 100%`) e com Média 3m (ex.: `+8% vs média 3m`).
   - **Essencial vs. Extra:** mostra `% Essencial` e valor em `Extra` (com aviso discreto se houver itens sem grupo).
   - **Compras confirmadas:** nº de compras + intervalo médio entre idas no mês (ex.: `a cada 4,2 dias`).
   - **Ticket médio:** valor + total de descontos no mês (se `> 0`).
2. **Gastos por categoria:**
   - Cada `.barra-linha` (exceto `"Não detalhado"`) ganha classe `.clicavel` e `onclick="abrirDrillDownCategoria(c.categoria_id, c.nome)"` → abre modal `#modal-drilldown` com os itens genéricos da categoria + lançamentos (clicar no lançamento abre o editor da compra!).
   - Se a categoria tiver `meta_centavos > 0`, exibir junto ao valor: `R$ 420 / R$ 500 (84%)` (em vermelho se estourada).
   - Botão `🎯 Metas` no cabeçalho do painel abrindo `#modal-metas` (edita meta mensal total + metas opcionais por categoria).
3. **Painel Evolução Mensal (últimos 6–12 meses):**
   - Gráfico de colunas verticais em **CSS puro** (sem biblioteca JS): uma coluna por mês com tooltip (`title`) mostrando mês, total, nº de compras e essencial vs extra; linha horizontal tracejada indicando a Meta Mensal (quando definida) ou Média 3m.

### Nova tela **Análises** na sidebar (`index.html`, novo arquivo `js/analises.js`)
- Adicionar item de menu `Análises` entre `Principal` e `Compras` (e chamar `carregarAnalises()` em `switchPage('analises')`).
- Seletor de janela único no topo: `Últimos 30 dias` / `90 dias (padrão)` / `180 dias` / `1 ano` / `Tudo`.
- **Painel 1 — Pareto (Top 20 itens que mais puxam seu gasto):** tabela com Item, Categoria, Tipo (`Essencial`/`Extra`), Compras, Total, `% do gasto`, `% acumulado` (com mini-barra CSS). Clicar no item (se tiver `grupo_id`) abre o comparativo de preços `#modal-precos`.
- **Painel 2 — Inflação Pessoal:** card resumo (`Sua cesta variou +X,X% nos últimos N dias`) + tabela dos itens recorrentes ordenados da maior alta para a maior queda (`1º preço` → `último preço`, variação `%` verde/vermelha).
- **Painel 3 — Formato das Compras (Grandes vs. Picadas):** tabela/barras das 3 faixas (`< R$ 100`, `R$ 100–300`, `≥ R$ 300`) mostrando nº de idas, total, `% do gasto` e ticket médio + intervalo médio em dias.

## 4.4 Testes obrigatórios da Fase 4
- `internal/analises/padroes_test.go`:
  - `TestMetasSalvarECarregar`: persiste meta mensal + categorias, limpa categoria zerada, rejeita negativo.
  - `TestEvolucaoEMediasMoveis`: 5 meses de dados confirmados → verifica `Media3MCentavos` usando exatamente os 3 meses anteriores (excluindo o mês de referência e rascunhos).
  - `TestDetalheCategoriaNoMes`: verifica agregação por grupo, fallback sem grupo e percentuais somando ~100%.
  - `TestParetoItens`: verifica `PctTotal` sobre o universo inteiro (não só Top N) e `PctAcumulado` monotônico crescente.
  - `TestEssencialVsExtra`: verifica os 3 buckets (`essencial`, `extra`, `sem_grupo`).
  - `TestInflacaoPessoal`: ignora grupos com intervalo `< 14 dias`, calcula `VariacaoPct` e `IndicePessoalPct` ponderado por gasto.
  - `TestPadraoFrequencia`: testa as fronteiras exatas `9999` (Pequena), `10000` (Média), `29999` (Média), `30000` (Grande) e `IntervaloMedioDias`.
- `internal/analises/invariante_test.go`: garantir que todos os testes de invariante continuam passando sem alteração na matemática do dashboard.

---

## Checklist Final de Entrega (Antes de Encerrar)

1. `gofmt -l .` retorna saída vazia.
2. `go vet ./...` passa sem avisos.
3. `go test -race ./...` passa 100% (todos os 112 testes originais + todos os novos testes das Fases 1–4).
4. `scripts/build.sh` compila o binário/app sem erro.
5. Conferência de segurança manual:
   - Listener local escuta **apenas** `127.0.0.1`.
   - `token_captura` e `chave_api` não aparecem em nenhuma tabela SQLite nem em `ExportarBanco()`.
   - Nenhum código tenta resolver ou burlar Cloudflare/Turnstile.
   - Nenhum pacote JS/Node foi adicionado ao repositório.
6. Atualizar `README.md` com o resumo das novas funcionalidades e o passo a passo do bookmarklet de 1 clique.
