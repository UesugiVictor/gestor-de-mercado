-- Schema inicial (PLANO.md §6). Dinheiro em centavos (INTEGER); quantidades REAL (pesados).

CREATE TABLE stores (
  id         INTEGER PRIMARY KEY,
  name       TEXT NOT NULL,
  cnpj       TEXT UNIQUE,
  nickname   TEXT,
  address    TEXT,
  created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE categories (
  id        INTEGER PRIMARY KEY,
  name      TEXT NOT NULL UNIQUE,
  color     TEXT NOT NULL DEFAULT '#64748b',
  icon      TEXT,
  parent_id INTEGER REFERENCES categories(id)
);

CREATE TABLE products (
  id             INTEGER PRIMARY KEY,
  canonical_name TEXT NOT NULL,
  category_id    INTEGER REFERENCES categories(id),
  ean            TEXT UNIQUE,
  default_unit   TEXT NOT NULL DEFAULT 'un',
  created_at     TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE product_aliases (
  id         INTEGER PRIMARY KEY,
  alias      TEXT NOT NULL UNIQUE,
  product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  source     TEXT NOT NULL DEFAULT 'manual'
);

CREATE TABLE purchases (
  id                 INTEGER PRIMARY KEY,
  store_id           INTEGER REFERENCES stores(id),
  purchased_at       TEXT NOT NULL,
  total_cents        INTEGER NOT NULL,
  discount_cents     INTEGER NOT NULL DEFAULT 0,
  payment_method     TEXT,
  access_key         TEXT UNIQUE,
  source             TEXT NOT NULL CHECK (source IN ('qrcode','llm','manual')),
  status             TEXT NOT NULL DEFAULT 'review' CHECK (status IN ('review','confirmed')),
  receipt_image_path TEXT,
  raw_extraction     TEXT,
  notes              TEXT,
  created_at         TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE items (
  id               INTEGER PRIMARY KEY,
  purchase_id      INTEGER NOT NULL REFERENCES purchases(id) ON DELETE CASCADE,
  product_id       INTEGER REFERENCES products(id),
  raw_name         TEXT NOT NULL,
  quantity         REAL NOT NULL DEFAULT 1,
  unit             TEXT NOT NULL DEFAULT 'un',
  unit_price_cents INTEGER NOT NULL,
  total_cents      INTEGER NOT NULL,
  category_id      INTEGER REFERENCES categories(id)
);
CREATE INDEX idx_items_purchase ON items(purchase_id);
CREATE INDEX idx_items_product  ON items(product_id);
CREATE INDEX idx_purchases_data ON purchases(purchased_at);

CREATE TABLE shopping_list_items (
  id         INTEGER PRIMARY KEY,
  product_id INTEGER REFERENCES products(id),
  name       TEXT,
  quantity   REAL NOT NULL DEFAULT 1,
  unit       TEXT NOT NULL DEFAULT 'un',
  checked    INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

-- Gastos por categoria/mês (só compras confirmadas).
CREATE VIEW v_monthly_category AS
SELECT strftime('%Y-%m', p.purchased_at)       AS month,
       COALESCE(i.category_id, pr.category_id) AS category_id,
       SUM(i.total_cents)                      AS total_cents
FROM items i
JOIN purchases p   ON p.id = i.purchase_id AND p.status = 'confirmed'
LEFT JOIN products pr ON pr.id = i.product_id
GROUP BY month, COALESCE(i.category_id, pr.category_id);

-- Histórico de preços por produto/mercado, normalizado para unidade base (kg/L/un).
CREATE VIEW v_price_history AS
SELECT pr.id AS product_id, pr.canonical_name,
       s.id  AS store_id,   s.name AS store_name,
       p.purchased_at, i.unit_price_cents,
       CASE i.unit WHEN 'g'  THEN i.unit_price_cents * 1000.0
                   WHEN 'ml' THEN i.unit_price_cents * 1000.0
                   ELSE i.unit_price_cents * 1.0 END AS base_unit_price_cents,
       CASE i.unit WHEN 'g' THEN 'kg' WHEN 'ml' THEN 'L' ELSE i.unit END AS base_unit
FROM items i
JOIN purchases p   ON p.id = i.purchase_id AND p.status = 'confirmed'
JOIN products pr   ON pr.id = i.product_id
LEFT JOIN stores s ON s.id = p.store_id;