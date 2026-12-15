-- Produto novo sugerido pela IA: nome canônico proposto, criado só ao confirmar a compra.
ALTER TABLE items ADD COLUMN novo_produto_nome TEXT NOT NULL DEFAULT '';