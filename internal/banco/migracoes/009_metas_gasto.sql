-- Fase 4: metas mensais de gasto por categoria (a meta mensal total fica em settings['meta_mensal_centavos']).
CREATE TABLE category_budgets (
  category_id INTEGER PRIMARY KEY REFERENCES categories(id) ON DELETE CASCADE,
  limit_cents INTEGER NOT NULL CHECK (limit_cents >= 0)
);