-- Unidades no vocabulário canônico (espelha unidades.Normalizar): "KG", "Kg" e "kg" eram
-- unidades diferentes, e a view não convertia "G"/"ML" para kg/L. Vazio vira "un";
-- desconhecidas (pct, cx, fd…) ficam em minúsculas.
UPDATE items SET unit = CASE lower(trim(unit))
    WHEN ''        THEN 'un'
    WHEN 'un'      THEN 'un'
    WHEN 'und'     THEN 'un'
    WHEN 'unid'    THEN 'un'
    WHEN 'unidade' THEN 'un'
    WHEN 'u'       THEN 'un'
    WHEN 'kg'      THEN 'kg'
    WHEN 'kgs'     THEN 'kg'
    WHEN 'quilo'   THEN 'kg'
    WHEN 'g'       THEN 'g'
    WHEN 'gr'      THEN 'g'
    WHEN 'grs'     THEN 'g'
    WHEN 'l'       THEN 'L'
    WHEN 'lt'      THEN 'L'
    WHEN 'lts'     THEN 'L'
    WHEN 'litro'   THEN 'L'
    WHEN 'ml'      THEN 'ml'
    ELSE lower(trim(unit)) END;

UPDATE products SET default_unit = CASE lower(trim(default_unit))
    WHEN ''        THEN 'un'
    WHEN 'un'      THEN 'un'
    WHEN 'und'     THEN 'un'
    WHEN 'unid'    THEN 'un'
    WHEN 'unidade' THEN 'un'
    WHEN 'u'       THEN 'un'
    WHEN 'kg'      THEN 'kg'
    WHEN 'kgs'     THEN 'kg'
    WHEN 'quilo'   THEN 'kg'
    WHEN 'g'       THEN 'g'
    WHEN 'gr'      THEN 'g'
    WHEN 'grs'     THEN 'g'
    WHEN 'l'       THEN 'L'
    WHEN 'lt'      THEN 'L'
    WHEN 'lts'     THEN 'L'
    WHEN 'litro'   THEN 'L'
    WHEN 'ml'      THEN 'ml'
    ELSE lower(trim(default_unit)) END;

-- Preço por unidade-base calculado de total/quantidade, não de unit_price_cents: o preço
-- unitário é centavo inteiro por grama/ml, e o arredondamento explode ao multiplicar por
-- 1000 (350 g por R$ 7,99 guardava 2 ¢/g → R$ 20,00/kg em vez de R$ 22,83/kg).
-- Quantidade 0 (dado antigo/incompleto) cai no preço unitário para não dividir por zero.
DROP VIEW IF EXISTS v_price_history;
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
