# Gestor de Mercado

Compras de mercado a partir da **foto da nota fiscal**: extração dos itens por IA (Gemini ou
DeepSeek/Qwen/OpenAI via chave de API), revisão obrigatória, classificação por categorias que
**aprende com suas correções** (dicionário de aliases), dashboards de gasto e histórico de preços.

App desktop **Go + Wails v2 + SQLite** (puro Go, sem cgo no banco), frontend HTML/CSS/JS embutido
(sem framework, sem build Node) — um executável fechado, no padrão do Orby. Plano completo em
[PLANO.md](PLANO.md).

## Rodar em desenvolvimento

```sh
go run ./cmd/gestor            # janela com os assets embutidos
go run ./cmd/gestor -banco /tmp/teste.db   # banco alternativo para testes
```

## Gerar o .app

```sh
scripts/build.sh v0.1.0        # testes + vet + ícone + dist/Gestor de Mercado.app
```

## Como a nota é lida (v0.3.0)

1. **QR local** (gozxing, puro Go): sem IA, sem rede, custo zero. A foto é convertida para PNG
   no navegador do app (resolve HEIC do iPhone).
2. **SEFAZ-MG** pela URL do QR (HTTP puro, sem credenciais): itens exatos com EAN.
3. **Se não der dados** (sem QR, Cloudflare/captcha, layout): o app avisa e oferece
   **abrir a consulta no navegador + colar o HTML** (parser local), **usar a chave de 44 dígitos
   impressa na nota** (botão 🔑) ou **entrada manual**.
   *Nota: a SEFAZ-MG exige desafio Cloudflare para consultas automatizadas (confirmado com nota
   real); o caminho navegador + colar HTML é o que funciona sem IA.*
4. **Gemini (ou outro provedor) só classifica**: sugestão de categoria/produto por texto,
   com selo "IA" na revisão. **Nenhuma IA lê suas fotos.**

## Configurar a IA

Em **Configurações** no app:
- **Gemini** (padrão): chave em [aistudio.google.com](https://aistudio.google.com); modelo
  `gemini-flash-latest`. Tier pago/créditos não usa seus dados para treinamento.
- **OpenAI-compatível**: DeepSeek (`https://api.deepseek.com`, modelo `deepseek-flash`),
  Qwen/DashScope, OpenAI etc.

Sem chave, o app funciona normalmente com entrada manual de compras.

### Orçamento e limites de IA (v0.4.0)

- A IA é usada **só para classificar/padronizar nomes** (texto): no máximo **1 chamada por
  importação**, 60 nomes, 300 produtos e 8192 tokens de saída por chamada (~3× o pior caso).
- **Orçamento mensal em US$** (padrão 2,00) com uso real registrado (tokens reportados pela API);
  estourou → sugestões pausadas até o mês seguinte. Exibição em **US$ e R$** (cotação configurável;
  a conta Google cobra em BRL na taxa dela + impostos — nosso número é estimativa de orçamento).
- **Kill switch** "Desligar IA completamente" e painel de uso (chamadas/tokens/custo/último erro).
- O status da IA aparece na revisão e em Configurações: **nada falha em silêncio**.
- Botão **🤖 Sugerir com IA** re-roda a classificação numa compra já salva com o modelo atual
  das Configurações (reavaliação: troque o modelo e aperte de novo; sugestões de IA anteriores
  são limpas, links manuais preservados).
- Botão **♻️ Reprocessar HTML** re-extrai a compra do HTML bruto salvo com o parser atual
  (conserta compras importadas por versões antigas, sem reimportar).

## Onde ficam os dados

`~/Library/Application Support/GestorDeMercado/` — `dados.db` (SQLite), `config.json` (0600,
contém a chave de API) e `notas/` (fotos originais). Backups automáticos antes de migrations em
`backups/`.

## Estado do roadmap (PLANO.md §8)

- **F0–F2 implementados + classificação por IA (v0.2.0) + hardening/exportação (v0.2.1)**:
  schema/migrations/seed, catálogo (mercados/categorias/produtos/aliases), compra manual,
  importação de foto com IA + revisão + confirmação com aprendizado de aliases,
  **sugestão de categoria e produto por IA para itens desconhecidos (selo "IA" na revisão)**,
  dashboard mensal por categoria, histórico de preços, estatísticas por mercado, configurações,
  **exportação de cópia do banco (.db)** e proteção da chave de API (https obrigatório,
  sem seguir redirects, config 0600).
- **Próximos**: F3 QR NFC-e + SEFAZ-MG (spike com nota real), F4 servidor LAN para upload pelo
  celular, F5 ranking de mercados por produto, F6 lista de compras por frequência.