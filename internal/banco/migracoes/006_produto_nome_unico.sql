-- Nome canônico único: duas confirmações simultâneas não criam mais produto duplicado.
-- Duplicatas exatas pré-existentes são fundidas no menor id (itens, aliases e lista de
-- compras reapontados para o sobrevivente antes da exclusão).
UPDATE items SET product_id = (
    SELECT MIN(p.id) FROM products p
    WHERE p.canonical_name = (SELECT canonical_name FROM products d WHERE d.id = items.product_id))
  WHERE product_id IS NOT NULL
    AND product_id NOT IN (SELECT MIN(id) FROM products GROUP BY canonical_name);

UPDATE product_aliases SET product_id = (
    SELECT MIN(p.id) FROM products p
    WHERE p.canonical_name = (SELECT canonical_name FROM products d WHERE d.id = product_aliases.product_id))
  WHERE product_id NOT IN (SELECT MIN(id) FROM products GROUP BY canonical_name);

UPDATE shopping_list_items SET product_id = (
    SELECT MIN(p.id) FROM products p
    WHERE p.canonical_name = (SELECT canonical_name FROM products d WHERE d.id = shopping_list_items.product_id))
  WHERE product_id IS NOT NULL
    AND product_id NOT IN (SELECT MIN(id) FROM products GROUP BY canonical_name);

DELETE FROM products WHERE id NOT IN (SELECT MIN(id) FROM products GROUP BY canonical_name);

CREATE UNIQUE INDEX uq_products_canonical_name ON products(canonical_name);
