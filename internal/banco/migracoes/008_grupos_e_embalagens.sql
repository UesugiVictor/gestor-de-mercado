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