# Gestor de Mercado — Plano do App

> Data: 2026-12-14 · Atualizado: 2026-12-15 · Status: **v0.5.2 — segunda auditoria (cálculos, estabilidade, robustez; §8)** — F0–F3 (QR local + SEFAZ-MG + chave impressa + colar HTML; parser validado com HTML real) + F5 parcial (histórico de preços + estatísticas por mercado) + classificação por IA com **orçamento mensal honesto (thinking incluso), tetos por chamada e status visível** + hardening da chave + exportação do banco. **Gemini só para raciocínio; nenhuma IA lê fotos.** Próximas: F4, F6, ranking por produto.

## 1. Visão

App desktop para registrar compras de mercado a partir da **foto da nota fiscal**, com
classificação automática dos itens em categorias e análises de gasto e preço.
Independente do app financeiro pessoal por ora (exportação CSV/JSON deixa a porta aberta).

**Fluxo principal:**
foto da nota → extração dos itens (QR NFC-e/SEFAZ; alternativas: chave impressa, colar HTML,
manual) → tela de revisão → confirmação → dashboards, histórico de preços e lista de compras.

Decisões tomadas:
- **Integração:** app independente por ora.
- **Extração:** QR Code da NFC-e (dados exatos da SEFAZ); sem QR/dados: chave impressa, colar
  HTML ou manual. **LLM com visão removido na v0.3.0** (decisão do usuário): IA só classifica texto.
- **Captura:** desktop Wails + servidor HTTP local opcional (upload pelo celular no mesmo Wi-Fi).
- **Análises:** gastos por categoria/mês, evolução de preços, lista de compras, ranking de mercados.
- **UF das notas:** Minas Gerais (spike SEFAZ-MG na F0).
- **Nome:** Gestor de Mercado.
- **Frontend:** HTML/CSS/JS puro embutido, seguindo o padrão do **Orby** (app financeiro do usuário, em `../Financas pessoais`) — sem framework JS, sem build Node.
- **IA:** via API com chave própria (assinaturas de chat não cobrem API); app agnóstico de provedor (ver §4.1). **Padrão: Gemini Flash no tier pago** — o usuário tem créditos de API Gemini na conta (descoberto em 2026-12-14).

## 2. Stack (verificada na máquina em 2026-12-14)

| Camada | Escolha | Observação |
|---|---|---|
| Linguagem | Go 1.27.3 | já instalado |
| Desktop | Wails **v2.17.1** | já instalado (em `GOPATH/bin`); v2 estável, não v3 alpha |
| Banco | SQLite via `modernc.org/sqlite` | puro Go, sem cgo; WAL + foreign keys; arquivo único |
| QR Code | `github.com/makiuchi-d/gozxing` | puro Go, decodifica QR da imagem |
| HTML SEFAZ | `github.com/PuerkitoBio/goquery` | parsing da consulta NFC-e |
| IA (classificação) | **Gemini Flash (padrão)** — créditos de API existentes; DeepSeek `deepseek-flash` como alternativa | só texto, sem fotos; adaptador Gemini nativo + OpenAI-compatível (DeepSeek/Qwen/OpenAI); comparativo em §4.1 |
| Frontend | HTML/CSS/JS puro, sem framework e sem build Node | mesmo padrão do Orby (`internal/tela/dist` via `go:embed`); gráficos em CSS/canvas; reaproveitar paleta e tokens visuais do Orby |
| Servidor LAN | `net/http` + página mobile via `go:embed` | mesmo binário, sem dependência nova |
| Chave de API | `config.json` 0600 na pasta de dados (escrita atômica) | nunca no banco/export/git; Keychain ficou como ideia não implementada |

Resultado: **um executável fechado** (frontend, página mobile e migrations embutidos via `go:embed`).
Dados em `~/Library/Application Support/GestorDeMercado/` (`dados.db` + `notas/` com as fotos +
`config.json` 0600 + `backups/`).

O Orby já usa exatamente **Wails v2.17 + `modernc.org/sqlite`**, frontend vanilla embutido e modo
servidor (`internal/servidor`, binário `orby-servidor`). Seguir a mesma estrutura e convenções:
pacotes em português, migrations embutidas, assets sem etapa de build, vendor de dependências.

## 3. Arquitetura

```
internal/
  banco/      conexão SQLite, migrations embutidas (PRAGMA user_version) — padrão Orby
  tela/       frontend vanilla: dist/index.html, style.css, js/ (go:embed all:dist) — padrão Orby
  janelas/    ponte Wails (window.go.janelas.App): importação, revisão, IA, config
  extracao/   qr.go · sefaz.go · classificar.go · gemini.go · openai.go · extracao.go
  catalogo/   stores, categories, products, product_aliases
  compras/    ciclo review → confirmed (confirmação atômica), totais/desconto, dedup por chave
  unidades/   vocabulário canônico de unidades (un/kg/g/L/ml) usado em toda entrada
  analises/   queries dos dashboards
  config/     config.json 0600 atômico + fallback de corrupção
  (servidor/ e lista/ chegam na F4/F6 — ainda não existem)
```

Telas (SPA vanilla com sidebar, como o Orby): Principal · Compras · Editor de revisão ·
Produtos · Mercados · Configurações. (Lista de compras chega na F6.)

## 4. Pipeline de extração

```
foto (drag-and-drop / colar / upload do celular)
  │  canvas no frontend: HEIC/WebP → PNG, reduz fotos gigantes
  ▼
[1] QR lido LOCALMENTE (gozxing, puro Go, sem IA, custo zero) → URL NFC-e + chave 44 díg.
  │        ├─ chave já existe no banco? → avisa duplicata
  │        └─ consulta SEFAZ pela URL do QR (HTTP puro, sem credenciais) → itens exatos
  │              │ falha (sem QR, captcha/Cloudflare, layout, timeout)
  │              ▼
  │        [2] AVISO + alternativas: abrir consulta no navegador (humano passa o desafio)
  │            → colar HTML da página (parser local, sem IA)  OU  entrada manual
  ▼
[3] Tela de revisão OBRIGATÓRIA: editar itens/qtd/preços, conferir soma vs total da nota,
    sugestões de categoria/produto por IA (só texto, selo "IA"), corrigir loja/data
  │ confirmar
  ▼
[4] SQLite (status confirmed) + aliases aprendem com as correções + analytics atualizados
```

Notas de implementação:
- **QR:** decoding local com gozxing (teste roundtrip com QR gerado no próprio teste).
  **Limitação medida com nota real (2026-12-14):** foto borrada/com vinco/perspectiva não decodifica
  nem com crop, upscale, stretch de contraste, unsharp mask e os dois binarizadores. Foto nítida
  do QR funciona; por isso existem as rotas alternativas (chave impressa, colar HTML, manual).
- **Chave impressa (v0.3.1):** toda NFC-e imprime a chave de 44 dígitos; `ImportarPorChave`
  consulta a SEFAZ por ela sem precisar ler o QR (botão 🔑 e opção no modal de falha).
- **SEFAZ-MG (spike 2026-12-14):** o host antigo `nfce.fazenda.mg.gov.br` tem HTTPS quebrado
  (handshake failure em todas as variantes TLS) e redireciona (302) para
  `https://portalsped.fazenda.mg.gov.br/portalnfce/sistema/qrcode.xhtml`, que responde 200.
  A página tem componente Cloudflare → consulta automatizada pode cair em desafio; por isso
  o fallback "abrir no navegador + colar HTML" existe e é gratuito. **Confirmado com chave real
  (2026-12-14):** mesmo com chave válida e UA de navegador, a resposta é o desafio Turnstile
  (`cf-turnstile` + `challenges.cloudflare.com`), sem dados — HTTP puro não passa. Parser cobre
  layout de spans (#tabResult), tabelas com cabeçalho e o **layout real MG validado com HTML
  pós-desafio (v0.3.2: 37 itens, total 541,47)**. HTML bruto salvo na coluna `raw_extraction`
  para reprocessar com o parser atual (botão ♻️).
- **IA (v0.3.0, decisão do usuário):** nenhuma IA lê fotos. O provedor configurado (Gemini por
  padrão, com os créditos dele) é usado **só na classificação** — chamada de texto com os nomes
  desconhecidos + categorias + produtos conhecidos. Extração por visão foi removida do código.
- **Chave de acesso (v0.5.2):** 44 dígitos **com DV módulo 11 conferido** (digitação errada é
  barrada antes de consultar); chave de outra UF não é consultada no portal de MG (aviso +
  colar HTML/manual).
- **URL do QR (v0.5.2):** só é buscada se for `http(s)` de host `*.gov.br`, inclusive em cada
  redirect (máx. 5) — um QR forjado não faz o app requisitar a rede local. QR de MG com URL
  estranha mas chave válida usa a URL oficial montada da chave.
- **Dedup:** `access_key UNIQUE` (avisa nota já importada). Heurística sem chave
  (mesma loja + data + total) **não implementada**.
- **Valores:** sempre em centavos (INTEGER). Nada de float para dinheiro.
- **Revisão nunca é pulada:** extração entra como `status='review'`; só vira `confirmed` com clique.

### 4.1 Provedores de IA (preços verificados em 2026-12-14)

**Como funciona (desde v0.3.0):** o app faz uma chamada HTTP **só de texto** (nomes crus +
categorias + produtos conhecidos) com schema JSON, e recebe sugestões de categoria/produto.
É pay-per-use por token — independente de assinaturas. A tabela abaixo compara capacidade de
**visão** dos provedores como referência histórica/futura: nenhuma IA lê fotos no app hoje.

**Assinaturas ≠ API:** ChatGPT Plus/Pro, Claude Pro/Max e Google AI Pro/Ultra dão acesso aos apps
de chat (e ferramentas como Claude Code/Gemini CLI), **não incluem a API** — a API é cobrada à
parte por token. Os logins OAuth de Gemini CLI/Qwen Code são presos a essas ferramentas e não
devem ser reaproveitados no app. Mas todos os quatro provedores (Google, Anthropic, OpenAI,
DeepSeek/Qwen) têm API, e o app aceita qualquer uma delas via configuração.

| Provedor / modelo | Visão | Custo estimado por nota* | Observações |
|---|---|---|---|
| **DeepSeek `deepseek-flash`** (V4.1 Flash) | sim (desde 21/08/2026) | **~US$ 0,001** off-peak (~US$ 0,002 peak) | OpenAI-compatível; imagem ≤ 1024 tokens; input $0,15/M + output $0,60/M (off-peak, metade nos fins de semana); tem API de OCR dedicada a avaliar na F2 |
| **Gemini Flash** (ex.: `gemini-3.8-flash`) | sim | **US$ 0 no free tier**; pago ~US$ 0,005–0,01 | free tier sem cartão, mas **usa dados p/ melhoria dos produtos** e tem limite diário por projeto (conferir no AI Studio); pago: $0,75/M input + $3,75/M output (promo até 31/12/2026, dobra em 01/01/2027); tier pago não usa dados |
| OpenAI (modelos mini) | sim | centavos por foto | funciona via adaptador OpenAI-compatível; mais caro que DeepSeek |
| Anthropic (Haiku) | sim | centavos por foto | adaptador nativo `/messages`; mais caro que DeepSeek |
| Qwen-VL (Model Studio/DashScope) | sim | competitivo (não verificado hoje) | endpoint OpenAI-compatível; mesma chave serve outros modelos Qwen |

*Estimativa: 1 foto (~1000–1600 tokens de imagem) + prompt (~300) + JSON de saída (~1000–1500 tokens).

**Decisão de arquitetura:** interface `Classificador` com adaptadores:
1. **Gemini nativo** (`generateContent` + `responseSchema`; thinking tokens entram no uso);
2. **OpenAI-compatível** (`base_url` + `model` + chave configuráveis) → cobre DeepSeek, Qwen, OpenAI e qualquer outro compatível;
3. **Anthropic nativo** (opcional, não implementado).

**Padrão definido (2026-12-14):** **Gemini Flash no tier pago**, usando os créditos de API que o
usuário já tem na conta — sem custo adicional, sem treinamento com os dados e sem os limites do
free tier. DeepSeek `deepseek-flash` fica como alternativa configurável (~US$ 0,001/nota).
Se os créditos forem de trial do Google Cloud, conferir a validade (créditos de trial expiram,
tipicamente em 90 dias). A escolha fica em Configurações e não bloqueia a F0.

Fontes: api-docs.deepseek.com/quick_start/pricing · api-docs.deepseek.com/guides/vision ·
aistudio.google.com/docs/pricing · aistudio.google.com/docs/rate-limits ·
support.claude.com/en/articles/9876003

## 5. Classificação e aprendizado

Cascata para classificar cada item:
1. **Alias exato** do nome cru da nota (normalizado: maiúsculas, espaços colapsados) → produto.
2. **EAN** (8–14 díg. extraídos do "Código:" da SEFAZ; código interno de 7 díg. não conta)
   → produto; **CNPJ** da nota deduplica/completa o mercado (`MercadoPorNota`).
3. **LLM em lote** (1 chamada barata por nota, só texto) para nomes desconhecidos → categoria
   sugerida, **casamento semântico com produto existente** (ex.: "LEITE PIRACANJUBA INT 1L" →
   "Leite Integral 1L") **e proposta de produto novo** (nome canônico + categoria).
   **Implementado (v0.2.0/v0.5.0)**: sugestões vão marcadas com selo "IA" na revisão; ids são
   validados contra o catálogo; o produto proposto aparece como "✨ criar: …" e **só nasce ao
   confirmar a compra** (aprovação humana protege o catálogo de alucinação/duplicatas);
   nome exato já existente vira vínculo, não duplicata; ao confirmar, o selo some e o alias
   é aprendido. Se a chamada falhar, a importação segue sem sugestões (status visível).
4. **Manual** na revisão → cria alias + define categoria do produto → **aprende para sempre**.
   **Correção vence (auditoria 2026-12-15):** alias é upsert — reapontar um nome cru para outro
   produto vale para todas as próximas notas (antes o primeiro vínculo era eterno).

**Orçamento de IA (v0.4.0):** único ponto de chamada = classificação (texto). Tetos: 1 chamada por
importação, 60 nomes, 300 produtos, 8192 tokens de saída (~3× o pior caso); truncamento
(MAX_TOKENS/length) vira erro explícito. Uso real (tokens reportados pela API × preço por token)
registrado em `ia_uso` por mês; orçamento mensal em US$ (padrão 2,00) com portão: estourou →
sugestões pausadas até o mês seguinte. Exibição em US$ **e** R$ (cotação configurável, só estimativa —
a conta Google cobra em BRL na taxa dela + impostos). Kill switch "Desligar IA completamente".
Status da última tentativa (`ia_status`) aparece na revisão e em Configurações — nada falha em
silêncio. Botão "🤖 Sugerir com IA" re-roda a classificação em compra já salva (sugestões não
persistidas até o usuário confirmar). **Uso honesto (2026-12-15):** thinking tokens do Gemini
somam à saída orçada; chamadas sem usage reportado são estimadas (~4 bytes/token) e toda
chamada conta no `ia_uso`.

Categorias seed (editáveis, com cor/ícone):
Hortifruti · Carnes e Peixes · Laticínios e Frios · Mercearia e Grãos · Padaria · Bebidas ·
Limpeza · Higiene Pessoal · Pet · Bebê · Outros.

O dicionário `products` + `product_aliases` é o coração do app: transforma
"LEIT INT PIRAC 1L" e "LEITE PIRACANJUBA INTEGRAL 1000ML" no mesmo produto,
habilitando histórico de preços e ranking entre mercados.

## 6. Schema (SQLite)

```sql
PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;

CREATE TABLE stores (
  id         INTEGER PRIMARY KEY,
  name       TEXT NOT NULL,              -- nome como vem na nota
  cnpj       TEXT UNIQUE,
  nickname   TEXT,                       -- apelido ("mercado da esquina")
  address    TEXT,
  created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE categories (
  id        INTEGER PRIMARY KEY,
  name      TEXT NOT NULL UNIQUE,
  color     TEXT NOT NULL DEFAULT '#64748b',
  icon      TEXT,
  parent_id INTEGER REFERENCES categories(id)   -- hierarquia opcional
);

CREATE TABLE products (
  id             INTEGER PRIMARY KEY,
  canonical_name TEXT NOT NULL,          -- "Leite Integral 1L"
  category_id    INTEGER REFERENCES categories(id),
  ean            TEXT UNIQUE,            -- código de barras (SEFAZ)
  default_unit   TEXT NOT NULL DEFAULT 'un',  -- un | kg | L
  created_at     TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE product_aliases (
  id         INTEGER PRIMARY KEY,
  alias      TEXT NOT NULL UNIQUE,       -- nome cru normalizado da nota
  product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  source     TEXT NOT NULL DEFAULT 'manual'  -- manual | llm | sefaz
);

CREATE TABLE purchases (
  id                 INTEGER PRIMARY KEY,
  store_id           INTEGER REFERENCES stores(id),
  purchased_at       TEXT NOT NULL,      -- ISO-8601 local, data/hora da nota
  total_cents        INTEGER NOT NULL,
  discount_cents     INTEGER NOT NULL DEFAULT 0,
  payment_method     TEXT,
  access_key         TEXT UNIQUE,        -- chave NFC-e (44 díg.) → dedup
  source             TEXT NOT NULL CHECK (source IN ('qrcode','llm','manual')),
  status             TEXT NOT NULL DEFAULT 'review' CHECK (status IN ('review','confirmed')),
  receipt_image_path TEXT,
  raw_extraction     TEXT,               -- JSON/HTML bruto p/ auditoria e reprocessamento
  notes              TEXT,
  created_at         TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE items (
  id               INTEGER PRIMARY KEY,
  purchase_id      INTEGER NOT NULL REFERENCES purchases(id) ON DELETE CASCADE,
  product_id       INTEGER REFERENCES products(id),   -- NULL até normalizar
  raw_name         TEXT NOT NULL,
  quantity         REAL NOT NULL DEFAULT 1,            -- REAL p/ pesados (0,35 kg)
  unit             TEXT NOT NULL DEFAULT 'un',         -- un | kg | g | L | ml
  unit_price_cents INTEGER NOT NULL,
  total_cents      INTEGER NOT NULL,
  category_id      INTEGER REFERENCES categories(id)   -- override; senão herda do produto
);
CREATE INDEX idx_items_purchase ON items(purchase_id);
CREATE INDEX idx_items_product  ON items(product_id);

-- Migrations posteriores (003–006, embutidas em internal/banco/migracoes):
-- 003: items.sugestao_ia INTEGER NOT NULL DEFAULT 0      (selo IA até confirmar)
-- 004: ia_uso(mes PK, chamadas, tokens_entrada, tokens_saida, custo_micro_usd)
--      ia_status(id=1, status, erro, quando)             (nada falha em silêncio)
-- 005: items.novo_produto_nome TEXT NOT NULL DEFAULT ''  (proposta da IA; nasce ao confirmar)
-- 006: UNIQUE INDEX uq_products_canonical_name (funde duplicatas exatas pré-existentes)

CREATE TABLE shopping_list_items (
  id         INTEGER PRIMARY KEY,
  product_id INTEGER REFERENCES products(id),
  name       TEXT,                       -- item livre, sem produto cadastrado
  quantity   REAL NOT NULL DEFAULT 1,
  unit       TEXT NOT NULL DEFAULT 'un',
  checked    INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL                    -- sem segredos aqui (chave de API vai p/ config.json 0600)
);
```

### Views de análise

```sql
-- gastos por categoria/mês (só compras confirmadas)
CREATE VIEW v_monthly_category AS
SELECT strftime('%Y-%m', p.purchased_at)              AS month,
       COALESCE(i.category_id, pr.category_id)        AS category_id,
       SUM(i.total_cents)                             AS total_cents
FROM items i
JOIN purchases p  ON p.id = i.purchase_id AND p.status = 'confirmed'
LEFT JOIN products pr ON pr.id = i.product_id
GROUP BY month, category_id;

-- histórico de preços por produto/mercado, normalizado p/ unidade base (kg/L/un).
-- Migration 007: preço base = total ÷ quantidade (× 1000 para g/ml). unit_price_cents é
-- centavo inteiro por grama e perdia até ~10% (350 g por R$ 7,99 → R$ 20,00/kg em vez de
-- R$ 22,83/kg). Quantidade 0 cai no preço unitário. Unidades já canônicas (un/kg/g/L/ml).
CREATE VIEW v_price_history AS
SELECT pr.id AS product_id, pr.canonical_name,
       s.id  AS store_id,   s.name AS store_name,
       p.purchased_at, i.unit_price_cents,
       (CASE WHEN i.quantity > 0 THEN i.total_cents * 1.0 / i.quantity
             ELSE i.unit_price_cents * 1.0 END)
       * (CASE i.unit WHEN 'g' THEN 1000 WHEN 'ml' THEN 1000 ELSE 1 END) AS base_unit_price_cents,
       CASE i.unit WHEN 'g' THEN 'kg' WHEN 'ml' THEN 'L' ELSE i.unit END AS base_unit
FROM items i
JOIN purchases p   ON p.id = i.purchase_id AND p.status = 'confirmed'
JOIN products pr   ON pr.id = i.product_id
LEFT JOIN stores s ON s.id = p.store_id;
```

- **Ranking de mercados:** sobre `v_price_history`, menor preço médio/recente por produto e
  por categoria, com nº de observações (evitar concluir com 1 compra só).
- **Sugestão de lista de compras:** por produto com ≥3 compras, intervalo médio entre compras
  vs. dias desde a última; sugerir quando `dias_desde_ultima ≥ 0,8 × intervalo_médio`:

```sql
WITH datas AS (
  SELECT DISTINCT i.product_id, p.purchased_at
  FROM items i JOIN purchases p ON p.id = i.purchase_id AND p.status = 'confirmed'
  WHERE i.product_id IS NOT NULL
), intervalos AS (
  SELECT product_id, purchased_at,
         LAG(purchased_at) OVER (PARTITION BY product_id ORDER BY purchased_at) AS anterior
  FROM datas
)
SELECT product_id,
       AVG(julianday(purchased_at) - julianday(anterior)) AS intervalo_medio_dias,
       julianday('now') - MAX(julianday(purchased_at))    AS dias_desde_ultima
FROM intervalos
GROUP BY product_id
HAVING COUNT(*) >= 3;
```

## 7. Servidor LAN (captura pelo celular)

- **Desligado por padrão**; toggle em Configurações. Porta fixa (ex.: 8787).
- Pareamento: desktop mostra um QR com `http://<ip-local>:8787/?token=<aleatório>`;
  o celular escaneia e abre a página de upload (embutida no binário via `go:embed`).
- Token obrigatório em todo request; só rede local, **sem exposição à internet**.
  (Token trafega em HTTP puro no Wi-Fi de casa — aceitável; documentar.)
- Foto enviada cai na mesma fila de importação (`status='review'`); desktop mostra badge/notificação.
- Mesmo binário, mesmo banco — nenhuma instalação extra no celular.
- **Segurança:** os endpoints de configuração (chave de API) NUNCA podem ser expostos no servidor
  LAN — só a página de upload e a fila de importação. Exportações CSV/JSON também nunca incluem a chave.
- O Orby já tem esse padrão resolvido (`internal/servidor` + páginas web embarcadas, binário
  `orby-servidor`) — reaproveitar a abordagem de pareamento, token e página mobile.

## 8. Roadmap (cada fase é utilizável)

| Fase | Entrega | Valor |
|---|---|---|
| **F0** | Scaffold Wails v2 espelhando a estrutura do Orby + schema/migrations + seed de categorias + **spike SEFAZ-MG com nota real** + teste de visão (DeepSeek/Gemini) com foto de cupom térmico | valida os riscos nº 1 e nº 2 cedo |
| **F1** | Entrada manual de compra + catálogo (produtos/aliases/categorias/mercados) + dashboard mensal por categoria | app já útil sem IA |
| **F2** | Extração por LLM (foto → JSON → revisão → confirmar) + import drag-and-drop/colar | o fluxo "foto da nota" funcionando |
| **F3** | QR (gozxing) + consulta SEFAZ + parsers por UF + dedup por chave — **implementado v0.3.x; layout MG real validado com HTML pós-desafio (37 itens)** | extração grátis e exata quando possível |
| **F4** | Servidor LAN + página mobile + pareamento por QR/token | captura sem cabo/WhatsApp |
| **F5** | Evolução de preços por produto + ranking de mercados — **histórico de preços e estatísticas por mercado prontos; ranking por produto pendente** | decisões de compra |
| **F6** | Lista de compras + sugestões por frequência | fecha o ciclo |

Ordem F2 antes de F3 é proposital: o LLM funciona com qualquer nota imediatamente;
parsers SEFAZ são a parte mais trabalhosa e dependente do estado. A arquitetura final
continua sendo QR-primeiro; a IA entrou só como classificação de texto (v0.3.0, sem visão).

Exportação CSV/JSON (compras + itens) entra na F1 — barato e mantém a ponte futura
com o app financeiro. **Exportação de cópia do banco (.db via VACUUM INTO, diálogo de salvar)
implementada na v0.2.1** em Configurações; a cópia não inclui fotos nem a chave de API.

**Hardening da auditoria (2026-12-15, v0.5.1):** alias reaponta com a
correção; total derivado dos itens preparados + negativos rejeitados; config atômico com
fallback de corrupção e aviso; total pago preservado + `discount_cents` registrado (itens
intactos) + desconto do mês no dashboard; heurística do milhar; cache de busca separado do
editor; guard de duplo clique; `canonical_name` único (006); orçamento de IA com thinking e
sem chamadas invisíveis; recover no leitor de QR, fim dos órfãos em `notas/`, data de
emissão ancorada + aviso, EAN/CNPJ no parser, mês sem truncamento, confirmação antes de
descartar edições, FK de categoria em itens, quantidade zero respeitada, backup periódico
semanal (4 cópias) + quick_check na abertura, cosméticos; 56 testes.

**Segunda auditoria (2026-12-15, v0.5.2):**
- *Cálculos:* preço base do histórico por total ÷ quantidade (fim da perda de precisão em
  g/ml); unidades canônicas em toda entrada (`internal/unidades`) e migration 007 normalizando
  o histórico ("KG"/"LT"/"l" → kg/L); dashboard com barra **"Não detalhado"** quando os itens
  somam menos que o pago — vale sempre **Σ barras − desconto = total**; ticket médio
  arredondado (não truncado); `centavosBR` com `math.Round`.
- *Estabilidade:* `Confirmar` atômica (produto sugerido + itens + aliases numa só tx; falha
  não deixa produto órfão nem alias pela metade); origem lida do banco, não da tela;
  compra manual que falha na confirmação é desfeita (retry não duplica); `cfg` protegido por
  mutex (Wails chama métodos em goroutines); trava de instância única; `quick_check` antes
  de migrar; `SalvarProduto`/`ExcluirProduto` em tx; erros UNIQUE viram mensagens claras.
- *Robustez/segurança:* DV da chave de acesso; allowlist `.gov.br` para a URL do QR e seus
  redirects; `AbrirConsulta` só abre portal SEFAZ; chave de outra UF avisada; data inválida
  da nota vira "hoje + aviso" em vez de derrubar a importação; mapeamento de colunas do
  layout 2 determinístico; regex pré-compiladas; backups 0600; nomes repetidos deduplicados
  antes da IA e aviso quando o teto de 60 nomes corta itens.
- *Testes:* 56 → 112 (inclui `-race` na ponte do app); `gofmt` em todo o código.

## 9. Riscos

| Risco | Mitigação |
|---|---|
| SEFAZ com captcha/anti-bot em alguns estados | spike na F0 com nota real; alternativas chave impressa/colar HTML/manual; guardar bruto p/ reprocessar |
| Foto ruim (papel térmico, QR pequeno, amassado) | revisão obrigatória; modo "foto do QR"; LLM lê até cupom amassado razoavelmente |
| Nomes abreviados diferentes entre mercados | dicionário de aliases que aprende com cada correção; EAN quando disponível |
| Privacidade/custo do LLM | **foto nunca sai da máquina** (QR local); IA só recebe nomes em texto, com kill switch e orçamento mensal; modelo flash é barato |
| Free tier do Gemini treina com os dados e tem limite diário por projeto | resolvido: tier pago com os créditos do usuário; DeepSeek flash como alternativa |
| Visão do DeepSeek é recente (ago/2026); qualidade em cupom térmico não comprovada | spike na F0 com foto real; Gemini como plano B; avaliar API de OCR dedicada do DeepSeek |
| Normalização de unidades (kg vs g, pack vs un) | vocabulário canônico (`internal/unidades`) aplicado na extração, no editor e no histórico (migration 007); unidades base kg/L/un na view de preços; revisão mostra unidade editável |
| Wails v3 (alpha) vs v2 | ficar no v2.17.1 já instalado |

## 10. Decisões fechadas (2026-12-14)

1. **UF:** Minas Gerais → spike do portal NFC-e da SEFAZ-MG na F0.
2. **IA:** via API com chave própria (assinaturas de chat não cobrem API — ver §4.1). App
   agnóstico de provedor: adaptador Gemini nativo + OpenAI-compatível (DeepSeek/Qwen/OpenAI) +
   Anthropic opcional. **Padrão: Gemini Flash no tier pago com os créditos de API que o usuário
   já possui** (descoberto em 2026-12-14); DeepSeek flash como alternativa. Escolha em Configurações.
3. **Frontend:** vanilla HTML/CSS/JS embutido, padrão Orby (verificado em `../Financas pessoais`):
   sem framework, sem Node, gráficos CSS, temas via `data-tema`, sidebar escura. Reaproveitar
   tokens visuais (paleta `--bg-app: #262c38`, `--accent: #3b82f6` etc.).
4. **Nome:** Gestor de Mercado (binário `gestor-de-mercado`).
5. **Semântica do dinheiro (2026-12-15):** compra importada preserva o total pago da nota;
   `discount_cents` = soma dos itens − pago (itens intactos); manual segue a soma dos itens;
   aviso persistente só quando os itens somam menos que o pago.
6. **Alias e catálogo (2026-12-15):** a correção humana mais recente vence (upsert); nome
   canônico exato já existente vira vínculo, nunca duplicata (índice único, migration 006).
7. **Orçamento de IA (2026-12-15):** thinking tokens contam como saída; chamada sem usage
   reportado é estimada e conta; `thinkingConfig` mantido no padrão do modelo (campos variam
   por geração; risco de 400 não compensa centavos).
8. **Config (2026-12-15):** escrita atômica (temp+rename+sync); corrupção preserva `.bak` e
   abre com padrões + aviso visível, em vez de trancar o app.
9. **Invariante do dashboard (2026-12-15, v0.5.2):** barras = valores dos itens por categoria
   + "Não detalhado" (pago − itens, quando os itens somam menos); desconto = itens − pago
   (quando somam mais). Sempre Σ barras − desconto = total pago do mês.
10. **Atomicidade da confirmação (2026-12-15, v0.5.2):** tudo que nasce da confirmação
    (produto sugerido, itens, aliases) entra numa única transação; o catálogo expõe variantes
    `…Com(Executor)` para rodar dentro da tx sem travar a conexão única.
