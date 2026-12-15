-- Uso de IA por mês: portão de orçamento. custo em micro-US$ (1e-6 USD).
CREATE TABLE ia_uso (
  mes             TEXT PRIMARY KEY,
  chamadas        INTEGER NOT NULL DEFAULT 0,
  tokens_entrada  INTEGER NOT NULL DEFAULT 0,
  tokens_saida    INTEGER NOT NULL DEFAULT 0,
  custo_micro_usd INTEGER NOT NULL DEFAULT 0
);

-- Última tentativa de IA: status/erro visíveis na tela (nada falha em silêncio).
CREATE TABLE ia_status (
  id     INTEGER PRIMARY KEY CHECK (id = 1),
  status TEXT NOT NULL DEFAULT '',
  erro   TEXT NOT NULL DEFAULT '',
  quando TEXT NOT NULL DEFAULT ''
);