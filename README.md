# Gestor de Mercado

Compras de mercado a partir da **foto da nota fiscal**: QR lido localmente + consulta SEFAZ
(sem IA na extração), revisão obrigatória, classificação por categorias que **aprende com suas
correções** (dicionário de aliases), dashboards de gasto e histórico de preços. A IA (Gemini ou
OpenAI-compatível via chave de API) só sugere categoria/produto dos itens — nunca lê fotos.

App desktop **Go + Wails v2 + SQLite** (puro Go, sem cgo no banco), frontend HTML/CSS/JS embutido
(sem framework, sem build Node) — um executável fechado, no padrão do Orby. Plano original em
[PLANO.md](PLANO.md); evolução v0.5.2 → v0.9.0 em [PLANO_EVOLUCAO.md](PLANO_EVOLUCAO.md).

## Rodar em desenvolvimento

```sh
go run ./cmd/gestor            # janela com os assets embutidos
go run ./cmd/gestor -banco /tmp/teste.db   # banco alternativo para testes
```

## Gerar o .app

```sh
scripts/build.sh v0.9.0        # testes + vet + ícone + dist/Gestor de Mercado.app
```

## Como a nota é lida (v0.3.x)

1. **QR local** (gozxing, puro Go): sem IA, sem rede, custo zero. A foto é convertida para PNG
   no navegador do app (resolve HEIC do iPhone).
2. **SEFAZ-MG** pela URL do QR (HTTP puro, sem credenciais; só hosts `*.gov.br`, inclusive nos
   redirects — um QR forjado não faz o app acessar a rede local): itens exatos da consulta
   (nome, quantidade, unidade, valores), com EAN (8–14 dígitos) e CNPJ quando o portal os expõe.
   Código interno de 7 dígitos não vira EAN.
3. **Se não der dados** (sem QR, Cloudflare/captcha, layout): o app avisa e oferece
   **abrir a consulta no navegador + colar o HTML** (parser local), **usar a chave de 44 dígitos
   impressa na nota** (botão 🔑; o dígito verificador é conferido e chave de outro estado é
   avisada, pois só a consulta de MG está automatizada) ou **entrada manual**.
   *Nota: a SEFAZ-MG exige desafio Cloudflare para consultas automatizadas (confirmado com nota
   real); o caminho navegador + colar HTML é o que funciona sem IA.*
4. **Gemini (ou outro provedor) só classifica**: sugestão de categoria, vínculo com produto
   existente e **proposta de produto novo** ("✨ criar: …" na revisão) — o produto só nasce
   quando você confirma a compra. Selo "IA" marca o que é sugestão. **Nenhuma IA lê suas fotos.**

## Configurar a IA

Em **Configurações** no app:
- **Gemini** (padrão): chave em [aistudio.google.com](https://aistudio.google.com); modelo
  `gemini-flash-latest`. Tier pago/créditos não usa seus dados para treinamento.
- **OpenAI-compatível**: DeepSeek (`https://api.deepseek.com`, modelo `deepseek-flash`),
  Qwen/DashScope, OpenAI etc.

Sem chave, o app funciona normalmente com entrada manual de compras.

### Orçamento e limites de IA (v0.4.0)

- A IA é usada **só para classificar/padronizar nomes** (texto): no máximo **1 chamada por
  importação**, 60 nomes, 200 produtos (os mais relevantes: frequência + recência de compra)
  e até 300 itens genéricos por chamada, 8192 tokens de saída (~3× o pior caso).
- **Orçamento mensal em US$** (padrão 2,00) com uso real registrado (tokens reportados pela API);
  estourou → sugestões pausadas até o mês seguinte. Exibição em **US$ e R$** (cotação configurável;
  a conta Google cobra em BRL na taxa dela + impostos — nosso número é estimativa de orçamento).
- **Uso honesto (auditoria 2026-12-15)**: thinking tokens do Gemini entram na saída orçada
  (são cobrados como saída); chamadas cujo endpoint não reporta usage são estimadas
  (~4 bytes/token) e **toda chamada conta** no orçamento — nada fica invisível.
- **Kill switch** "Desligar IA completamente" e painel de uso (chamadas/tokens/custo/último erro).
- O status da IA aparece na revisão e em Configurações: **nada falha em silêncio**.
- Botão **🤖 Sugerir com IA** re-roda a classificação numa compra já salva com o modelo atual
  das Configurações (reavaliação: troque o modelo e aperte de novo; sugestões de IA anteriores
  são limpas, links manuais preservados).
- Botão **♻️ Reprocessar HTML** re-extrai a compra do HTML bruto salvo com o parser atual
  (conserta compras importadas por versões antigas, sem reimportar).

## Evolução v0.5.2 → v0.9.0 (PLANO_EVOLUCAO.md, Fases 1–4)

### Fase 1 — Captura sem atrito, revisão rápida e mesclagem
- **Bookmarklet de 1 clique** no navegador (abaixo) + botões diretos na tela Compras:
  `📷 Foto`, `🔑 Chave / URL` (aceita os 44 dígitos **ou** a URL do QR) e `📋 Colar HTML`.
  Colar HTML da consulta direto na tela Compras (⌘V fora de campos) importa na hora.
- **Revisão rápida**: combobox de produto pesquisável sem acento (busca também por aliases),
  com `✨ Criar "…" ao confirmar` inline e edição do nome proposto pela IA.
- **Mesclar duplicatas** (⇄) de produtos, mercados e itens genéricos: itens, aliases e
  compras são movidos para o sobrevivente; EAN/CNPJ/grupo/embalagem só o completam.

### Passo a passo do bookmarklet (1 clique)
1. Abra o app e vá em **Configurações → Captura rápida no navegador (1 clique)**.
2. **Arraste o botão azul "📥 Enviar nota p/ Gestor"** para a barra de favoritos do navegador
   (ou use "Copiar código do bookmarklet" e cole na URL de um favorito novo).
3. Abra a nota fiscal no portal da SEFAZ no navegador e **passe o desafio anti-bot manualmente**
   (o app nunca automatiza nem burla o Cloudflare/Turnstile).
4. Clique no favorito. No **Chrome/Edge/Firefox** a página é enviada direto ao app
   (listener local em `127.0.0.1:47821`, autenticado por token) e a janela abre direto na
   revisão da compra. No **Safari** (que bloqueia envio direto de página HTTPS para localhost),
   o HTML é **copiado automaticamente**: abra o app e aperte **⌘V na tela Compras**.
5. O token vive só no `config.json` (0600). "Gerar novo token" invalida o favorito antigo —
   arraste o botão de novo depois de regenerar.

### Fase 2 — Modelo em 2 níveis e preço base universal
- **Item genérico (família)** sem marca/tamanho ("Leite Integral", "Café Torrado") separado do
  **SKU/marca** ("Café Pilão 500g"), com **conteúdo da embalagem** (`pack_size`/`pack_unit`) e
  marcação **Essencial vs. Extra** na família (migration 008).
- **R$/kg, R$/L e R$/un em tudo**: itens pesados na balança, vendidos por embalagem
  (total ÷ (quantidade × conteúdo)) ou fallback por unidade da linha.
- A IA passa a propor **grupo, embalagem e essencial**, e recebe os **200 produtos mais
  relevantes** (frequência + recência nos últimos 180 dias) — fim do corte alfabético.
- Abas **Itens Genéricos | Produtos (SKUs)** na página Produtos; micro-linha editável
  `Grupo · Emb. · Essencial/Extra` sob cada proposta no editor.

### Fase 3 — Comparador real de mercados
- Página **Mercados** com seletor de janela (30/90/180/365 dias/Tudo) e 4 painéis:
  **índice de cesta equivalente** (mesmos itens genéricos, mesma unidade-base, ponderado pelo
  gasto; negativo = mais barato que a média), **melhor mercado por categoria**,
  **volume e descontos** (desconto médio %) e cadastro.
- **Apelidos** de mercado em todo o app (histórico, listas, comparativos).
- Comparativo por item genérico: menor/médio/último por mercado + histórico com marca/SKU.

### Fase 4 — Padrões de gasto
- **Metas** (🎯): mensal total + por categoria; % da meta nos cards e barras (vermelho se
  estourada), linha tracejada no gráfico (migration 009).
- Dashboard: cards **Total vs meta/média 3m**, **Essencial vs. Extra**, **Compras + intervalo
  médio entre idas**, **Ticket médio + descontos**; barras clicáveis com **drill-down**
  (itens da categoria + lançamentos que abrem a compra); **evolução mensal** em gráfico de
  colunas CSS puro com tooltips.
- Nova tela **Análises**: **Pareto** (Top 20 itens sobre o gasto total da janela, % acumulado),
  **inflação pessoal** (1º → último preço por família, ≥2 compras e ≥14 dias de intervalo,
  índice ponderado pelo gasto) e **formato das compras** (faixas < R$ 100 / R$ 100–300 /
  ≥ R$ 300, ticket e intervalo médio).

## Como os números são calculados

- **Dinheiro** sempre em centavos inteiros. Compra importada guarda o **total pago** da nota;
  se os itens somam mais, a diferença vira **desconto** (itens intactos). Compra manual: total =
  soma dos itens.
- **Dashboard do mês**: barras = itens por categoria + **"Não detalhado"** (quando os itens de
  uma nota somam menos que o pago — item faltando). Vale sempre
  **Σ barras − desconto = total pago**. Ticket médio arredondado ao centavo.
- **Unidades** canônicas em toda entrada (`un`, `kg`, `g`, `L`, `ml`; "KG", "LT", "l" etc. são
  normalizados). **Histórico de preços** por unidade-base (kg/L/un) calculado de
  total ÷ quantidade (× 1000 para g/ml) — sem perda de precisão em itens pesados em gramas.

## Onde ficam os dados

`~/Library/Application Support/GestorDeMercado/` — `dados.db` (SQLite), `config.json` (0600,
contém a chave de API) e `notas/` (fotos originais). Backups automáticos antes de migrations em
`backups/` (arquivos 0600; cópia semanal, 4 mantidas; integridade conferida antes de migrar).
Só uma instância do app abre por vez (trava de instância única). O `config.json` é gravado atomicamente (temp + rename); se corromper, o app abre com
os padrões, preserva a cópia em `config.json.corrompido-*.bak` e avisa na tela.

## Estado do roadmap (PLANO.md §8)

- **F0–F3 implementados** (v0.2.x–v0.3.x): schema/migrations/seed, catálogo, compra manual,
  QR local + SEFAZ-MG + chave impressa + colar HTML (parser validado com HTML real de 37 itens),
  revisão obrigatória com aprendizado de aliases, sugestão de categoria/produto por IA
  (selo "IA", produto novo só ao confirmar), dashboard mensal por categoria, histórico de
  preços, estatísticas por mercado, configurações, exportação de cópia do banco (.db).
- **F5 parcial**: evolução de preços por produto e estatísticas por mercado prontos;
  ranking de mercados **por produto** pendente.
- **Hardening da auditoria (2026-12-15, v0.5.1)**: correção de alias
  reaponta o produto (upsert); total da compra derivado dos itens preparados e negativos
  rejeitados; config atômico + fallback de corrupção; total pago da nota preservado com
  desconto registrado (itens intactos) e desconto do mês visível no dashboard; "1.234"
  interpretado como milhar; busca de produtos não contamina os selects do editor; duplo
  clique guardado; `canonical_name` único (migration 006 funde duplicatas antigas);
  orçamento de IA inclui thinking e chamadas sem usage; recover no leitor de QR, fim dos
  arquivos órfãos, data de emissão ancorada com aviso, EAN/CNPJ no parser, mês sem truncamento,
  confirmação antes de descartar edições, FK de categoria, quantidade zero respeitada,
  backup periódico semanal + quick_check; 56 testes.
- **Segunda auditoria (2026-12-15, v0.5.2)**: preço base do histórico por total ÷ quantidade
  (corrige até ~10% de erro em itens em g/ml), unidades canônicas + migration 007, barra
  "Não detalhado" no dashboard, ticket médio arredondado; confirmação de compra atômica (uma
  transação) com origem lida do banco, compra manual sem duplicata no retry, mutex na
  configuração, instância única, quick_check antes de migrar; DV da chave de acesso, allowlist
  `.gov.br` para a URL do QR, aviso de UF fora de MG, data inválida não derruba a importação,
  erros de duplicidade legíveis, backups 0600; 112 testes. Detalhes em PLANO.md §8.
- **Evolução v0.9.0 (2026-12-19, PLANO_EVOLUCAO.md Fases 1–4)**: captura sem atrito
  (bookmarklet de 1 clique em listener só-127.0.0.1 com token, botões diretos, ⌘V de HTML),
  revisão rápida (combobox sem acento + criação inline), mesclagem de produtos/mercados/grupos,
  modelo em 2 níveis (item_groups + embalagem) com preço base universal, IA com grupos/embalagem/
  essencial e produtos por relevância, comparador real de mercados (índice de cesta equivalente,
  melhor por categoria, comparativo por família, apelidos em tudo), metas mensais/por categoria,
  drill-down por categoria, evolução mensal com médias móveis, tela Análises (Pareto, inflação
  pessoal, formato das compras); 190 testes.
- **Escopo cortado de propósito** (PLANO_EVOLUCAO.md §0): servidor LAN para upload pelo celular
  (o listener é só loopback), tela de lista de compras/sugestão por frequência, desconto por item
  (o desconto fica no cabeçalho da compra) e visão/OCR de fotos por IA (a IA é só texto).