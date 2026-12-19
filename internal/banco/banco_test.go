package banco

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAbrirAplicaMigrationsESeed(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "dados.db")
	d, err := Abrir(caminho)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Fechar()

	var versao int
	if err := d.C.QueryRow("PRAGMA user_version").Scan(&versao); err != nil {
		t.Fatal(err)
	}
	nomes, err := passos()
	if err != nil {
		t.Fatal(err)
	}
	if versao != len(nomes) {
		t.Fatalf("user_version = %d, esperava %d", versao, len(nomes))
	}
	var categorias int
	if err := d.C.QueryRow("SELECT COUNT(*) FROM categories").Scan(&categorias); err != nil {
		t.Fatal(err)
	}
	if categorias != 11 {
		t.Fatalf("categorias = %d, esperava 11", categorias)
	}
	var fk int
	if err := d.C.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if fk != 1 {
		t.Fatal("foreign_keys deveria estar ligado")
	}
}

func TestCopiarPara(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "dados.db")
	d, err := Abrir(caminho)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Fechar()
	if _, err := d.C.Exec("INSERT INTO stores (name) VALUES ('Mercado Cópia')"); err != nil {
		t.Fatal(err)
	}
	destino := filepath.Join(t.TempDir(), "exportado.db")
	if err := d.CopiarPara(destino); err != nil {
		t.Fatal(err)
	}
	// Sobrescrita de destino existente também funciona.
	if err := d.CopiarPara(destino); err != nil {
		t.Fatalf("segunda cópia falhou: %v", err)
	}
	copia, err := Abrir(destino)
	if err != nil {
		t.Fatal(err)
	}
	defer copia.Fechar()
	var n int
	if err := copia.C.QueryRow("SELECT COUNT(*) FROM stores WHERE name='Mercado Cópia'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("cópia sem os dados: stores=%d", n)
	}
	info, err := os.Stat(destino)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("cópia com permissão %o, esperava 600", info.Mode().Perm())
	}
}

func TestAbrirDeNovoNaoMudaNada(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "dados.db")
	d, err := Abrir(caminho)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.C.Exec("INSERT INTO stores (name) VALUES ('Mercado Teste')"); err != nil {
		t.Fatal(err)
	}
	d.Fechar()

	d2, err := Abrir(caminho)
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Fechar()
	var n int
	if err := d2.C.QueryRow("SELECT COUNT(*) FROM stores").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("dados se perderam na reabertura: stores = %d", n)
	}
}

func TestMigracao006FundeDuplicatasDeNome(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "dados.db")
	d, err := Abrir(caminho)
	if err != nil {
		t.Fatal(err)
	}
	// Volta ao formato 5 e cria duplicatas exatas, como uma corrida antiga teria deixado.
	reverter008(t, d)
	if _, err := d.C.Exec("DROP INDEX uq_products_canonical_name"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.C.Exec("PRAGMA user_version = 5"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.C.Exec(`INSERT INTO products (id, canonical_name) VALUES (1, 'Leite X'), (2, 'Leite X')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.C.Exec(`INSERT INTO product_aliases (alias, product_id) VALUES ('ALIAS A', 1), ('ALIAS B', 2)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.C.Exec(`INSERT INTO purchases (id, purchased_at, total_cents, source, status)
		VALUES (1, '2026-12-10T10:00', 200, 'manual', 'confirmed')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.C.Exec(`INSERT INTO items (purchase_id, product_id, raw_name, unit_price_cents, total_cents)
		VALUES (1, 1, 'A', 100, 100), (1, 2, 'B', 100, 100)`); err != nil {
		t.Fatal(err)
	}
	d.Fechar()

	d2, err := Abrir(caminho)
	if err != nil {
		t.Fatalf("migration 006 falhou com duplicatas pré-existentes: %v", err)
	}
	defer d2.Fechar()
	var n int
	if err := d2.C.QueryRow("SELECT COUNT(*) FROM products").Scan(&n); err != nil || n != 1 {
		t.Fatalf("produtos após fusão = %d (%v), esperava 1", n, err)
	}
	if err := d2.C.QueryRow("SELECT COUNT(*) FROM items WHERE product_id=1").Scan(&n); err != nil || n != 2 {
		t.Fatalf("itens não reapontados para o sobrevivente: %d (%v)", n, err)
	}
	if err := d2.C.QueryRow("SELECT COUNT(*) FROM product_aliases WHERE product_id=1").Scan(&n); err != nil || n != 2 {
		t.Fatalf("aliases não reapontados: %d (%v)", n, err)
	}
	if _, err := d2.C.Exec("INSERT INTO products (canonical_name) VALUES ('Leite X')"); err == nil {
		t.Fatal("índice único não impede duplicata nova")
	}
}

func TestBackupPeriodicoSemanalERetencao(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "dados.db")
	d, err := Abrir(caminho)
	if err != nil {
		t.Fatal(err)
	}
	pasta := filepath.Join(filepath.Dir(caminho), "backups")
	periodicos, _ := filepath.Glob(filepath.Join(pasta, "periodico-*.db"))
	if len(periodicos) != 1 {
		t.Fatalf("primeira abertura deveria criar 1 backup periódico: %d", len(periodicos))
	}
	d.Fechar()
	d2, err := Abrir(caminho)
	if err != nil {
		t.Fatal(err)
	}
	periodicos, _ = filepath.Glob(filepath.Join(pasta, "periodico-*.db"))
	if len(periodicos) != 1 {
		t.Fatalf("abertura seguida não deveria criar outro backup: %d", len(periodicos))
	}
	d2.Fechar()
	// Envelhece o existente e planta 3 antigos: a próxima abertura cria um e poda para 4.
	velho := time.Now().Add(-8 * 24 * time.Hour)
	for _, nome := range periodicos {
		if err := os.Chtimes(nome, velho, velho); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 3; i++ {
		f := filepath.Join(pasta, fmt.Sprintf("periodico-2020-01-0%d-000000.db", i+1))
		if err := os.WriteFile(f, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f, velho, velho); err != nil {
			t.Fatal(err)
		}
	}
	d3, err := Abrir(caminho)
	if err != nil {
		t.Fatal(err)
	}
	defer d3.Fechar()
	periodicos, _ = filepath.Glob(filepath.Join(pasta, "periodico-*.db"))
	if len(periodicos) != 4 {
		t.Fatalf("retenção deveria manter 4: %d", len(periodicos))
	}
}

// reverter009 desfaz a migration 009 (tabela de metas + chave da meta mensal) pelo mesmo
// motivo: CREATE TABLE não é idempotente.
func reverter009(t *testing.T, d *DB) {
	t.Helper()
	for _, q := range []string{
		"DROP TABLE IF EXISTS category_budgets",
		"DELETE FROM settings WHERE key='meta_mensal_centavos'",
	} {
		if _, err := d.C.Exec(q); err != nil {
			t.Fatalf("reverter 009 (%s): %v", q, err)
		}
	}
}

// reverter008 desfaz o esquema da migration 008 (colunas, índice, tabela e views) para
// que os testes possam reaplicá-la sobre dados plantados — ALTER ADD COLUMN não é
// idempotente, então voltar o user_version sozinho não basta.
func reverter008(t *testing.T, d *DB) {
	t.Helper()
	reverter009(t, d)
	for _, q := range []string{
		"DROP VIEW IF EXISTS v_price_history",
		"DROP VIEW IF EXISTS v_monthly_category",
		"DROP INDEX IF EXISTS idx_products_group",
		"ALTER TABLE products DROP COLUMN group_id",
		"ALTER TABLE products DROP COLUMN pack_size",
		"ALTER TABLE products DROP COLUMN pack_unit",
		"ALTER TABLE items DROP COLUMN novo_grupo_nome",
		"ALTER TABLE items DROP COLUMN novo_pack_size",
		"ALTER TABLE items DROP COLUMN novo_pack_unit",
		"ALTER TABLE items DROP COLUMN novo_essencial",
		"DROP TABLE item_groups",
	} {
		if _, err := d.C.Exec(q); err != nil {
			t.Fatalf("reverter 008 (%s): %v", q, err)
		}
	}
}

// abrirNoFormato6 cria um banco atual e o devolve ao formato 6, como se fosse de uma
// versão antiga: a próxima Abrir reaplica a 007 e a 008 sobre os dados que o teste plantar.
func abrirNoFormato6(t *testing.T) (*DB, string) {
	t.Helper()
	caminho := filepath.Join(t.TempDir(), "dados.db")
	d, err := Abrir(caminho)
	if err != nil {
		t.Fatal(err)
	}
	reverter008(t, d)
	if _, err := d.C.Exec("PRAGMA user_version = 6"); err != nil {
		t.Fatal(err)
	}
	return d, caminho
}

func TestMigracao007NormalizaUnidades(t *testing.T) {
	casos := []struct{ antes, depois string }{
		{"KG", "kg"},
		{" Kg ", "kg"},
		{"kgs", "kg"},
		{"LT", "L"},
		{"l", "L"},
		{"Litro", "L"},
		{"G", "g"},
		{"GR", "g"},
		{"ML", "ml"},
		{"UN", "un"},
		{"UND", "un"},
		{"", "un"},
		{"  ", "un"},
		{"pct", "pct"},
		{"CX", "cx"},
	}
	d, caminho := abrirNoFormato6(t)
	if _, err := d.C.Exec(`INSERT INTO purchases (id, purchased_at, total_cents, source, status)
		VALUES (1, '2026-12-10T10:00', 0, 'manual', 'confirmed')`); err != nil {
		t.Fatal(err)
	}
	for i, c := range casos {
		if _, err := d.C.Exec(`INSERT INTO items (id, purchase_id, raw_name, unit, unit_price_cents, total_cents)
			VALUES (?, 1, 'X', ?, 0, 0)`, i+1, c.antes); err != nil {
			t.Fatal(err)
		}
		if _, err := d.C.Exec(`INSERT INTO products (id, canonical_name, default_unit) VALUES (?, ?, ?)`,
			i+1, fmt.Sprintf("Produto %d", i), c.antes); err != nil {
			t.Fatal(err)
		}
	}
	d.Fechar()

	d2, err := Abrir(caminho)
	if err != nil {
		t.Fatalf("migration 007 falhou: %v", err)
	}
	defer d2.Fechar()
	for i, c := range casos {
		var item, produto string
		if err := d2.C.QueryRow("SELECT unit FROM items WHERE id=?", i+1).Scan(&item); err != nil {
			t.Fatal(err)
		}
		if err := d2.C.QueryRow("SELECT default_unit FROM products WHERE id=?", i+1).Scan(&produto); err != nil {
			t.Fatal(err)
		}
		if item != c.depois || produto != c.depois {
			t.Errorf("%q: item=%q produto=%q, esperava %q", c.antes, item, produto, c.depois)
		}
	}
}

// TestMigracao008 aplica a 008 sobre um banco pré-populado no formato 7: dados antigos
// não quebram, as colunas novas nascem com defaults e a view funciona com e sem pack_size.
func TestMigracao008GruposEEmbalagens(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "dados.db")
	d, err := Abrir(caminho)
	if err != nil {
		t.Fatal(err)
	}
	reverter008(t, d)
	if _, err := d.C.Exec("PRAGMA user_version = 7"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.C.Exec(`INSERT INTO stores (id, name, nickname) VALUES (1, 'SUPERMERCADOS BH S.A', 'BH')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.C.Exec(`INSERT INTO products (id, canonical_name, default_unit) VALUES (1, 'Café Pilão 500g', 'un'), (2, 'Queijo Minas', 'kg')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.C.Exec(`INSERT INTO purchases (id, store_id, purchased_at, total_cents, source, status)
		VALUES (1, 1, '2026-12-10T10:00', 5350, 'qrcode', 'confirmed')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.C.Exec(`INSERT INTO items (purchase_id, product_id, raw_name, quantity, unit, unit_price_cents, total_cents)
		VALUES (1, 1, 'CAFE PILAO 500G', 2, 'un', 1800, 3600), (1, 2, 'QUEIJO MINAS', 0.35, 'kg', 5000, 1750)`); err != nil {
		t.Fatal(err)
	}
	d.Fechar()

	d2, err := Abrir(caminho)
	if err != nil {
		t.Fatalf("migration 008 falhou sobre dados do formato 7: %v", err)
	}
	defer d2.Fechar()
	// Dados antigos intactos; colunas novas com defaults (sem grupo, sem embalagem).
	var n int
	var pack float64
	var packUnit, novoGrupo string
	if err := d2.C.QueryRow("SELECT COUNT(*), COALESCE(SUM(total_cents),0) FROM items").Scan(&n, &pack); err != nil || n != 2 || pack != 5350 {
		t.Fatalf("itens antigos alterados: n=%d soma=%v (%v)", n, pack, err)
	}
	if err := d2.C.QueryRow("SELECT pack_size, pack_unit FROM products WHERE id=1").Scan(&pack, &packUnit); err != nil || pack != 0 || packUnit != "" {
		t.Fatalf("defaults de embalagem errados: %v %q (%v)", pack, packUnit, err)
	}
	if err := d2.C.QueryRow("SELECT novo_grupo_nome FROM items LIMIT 1").Scan(&novoGrupo); err != nil || novoGrupo != "" {
		t.Fatalf("default de novo_grupo_nome errado: %q (%v)", novoGrupo, err)
	}
	// Sem pack_size: café cai no preço por unidade da linha (3600/2 = 1800/un).
	var base float64
	var unidade string
	if err := d2.C.QueryRow("SELECT base_unit_price_cents, base_unit FROM v_price_history WHERE product_id=1").Scan(&base, &unidade); err != nil || base != 1800 || unidade != "un" {
		t.Fatalf("sem pack: base=%v %q (%v), esperava 1800 un", base, unidade, err)
	}
	// Com pack_size 500 g: 3600/(2*500)*1000 = 3600 ¢/kg; apelido do mercado na view.
	if _, err := d2.C.Exec("UPDATE products SET pack_size=500, pack_unit='g' WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	var mercado string
	if err := d2.C.QueryRow("SELECT base_unit_price_cents, base_unit, store_name FROM v_price_history WHERE product_id=1").Scan(&base, &unidade, &mercado); err != nil || base != 3600 || unidade != "kg" || mercado != "BH" {
		t.Fatalf("com pack: base=%v %q mercado=%q (%v), esperava 3600 kg BH", base, unidade, mercado, err)
	}
	// Balança continua igual: 1750/0.35 = 5000 ¢/kg.
	if err := d2.C.QueryRow("SELECT base_unit_price_cents, base_unit FROM v_price_history WHERE product_id=2").Scan(&base, &unidade); err != nil || base != 5000 || unidade != "kg" {
		t.Fatalf("balança: base=%v %q (%v), esperava 5000 kg", base, unidade, err)
	}
}

func TestPrecoBaseUsaTotalSobreQuantidade(t *testing.T) {
	casos := []struct {
		nome        string
		quantidade  float64
		unidade     string
		unitario    int64
		total       int64
		base        float64
		unidadeBase string
	}{
		// 350 g por R$ 7,99: o unitário inteiro (2 ¢/g) daria R$ 20,00/kg.
		{"gramas", 350, "g", 2, 799, 799.0 / 350 * 1000, "kg"},
		{"mililitros", 200, "ml", 3, 549, 549.0 / 200 * 1000, "L"},
		{"quilo pesado", 0.512, "kg", 3990, 2043, 2043 / 0.512, "kg"},
		{"unidade", 3, "un", 450, 1350, 450, "un"},
		{"quantidade zero cai no unitário", 0, "un", 500, 0, 500, "un"},
		{"quantidade zero em gramas", 0, "g", 2, 0, 2000, "kg"},
	}
	d, err := Abrir(filepath.Join(t.TempDir(), "dados.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Fechar()
	if _, err := d.C.Exec(`INSERT INTO purchases (id, purchased_at, total_cents, source, status)
		VALUES (1, '2026-12-10T10:00', 0, 'manual', 'confirmed'), (2, '2026-12-11T10:00', 0, 'manual', 'review')`); err != nil {
		t.Fatal(err)
	}
	for i, c := range casos {
		if _, err := d.C.Exec(`INSERT INTO products (id, canonical_name) VALUES (?, ?)`, i+1, c.nome); err != nil {
			t.Fatal(err)
		}
		if _, err := d.C.Exec(`INSERT INTO items (purchase_id, product_id, raw_name, quantity, unit, unit_price_cents, total_cents)
			VALUES (1, ?, 'X', ?, ?, ?, ?), (2, ?, 'RASCUNHO', 1, 'un', 1, 1)`,
			i+1, c.quantidade, c.unidade, c.unitario, c.total, i+1); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			rows, err := d.C.Query(`SELECT base_unit_price_cents, base_unit, unit_price_cents
				FROM v_price_history WHERE product_id=?`, i+1)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			n := 0
			for rows.Next() {
				n++
				var base float64
				var unidade string
				var unitario int64
				if err := rows.Scan(&base, &unidade, &unitario); err != nil {
					t.Fatal(err)
				}
				if math.Abs(base-c.base) > 1e-6 || unidade != c.unidadeBase || unitario != c.unitario {
					t.Errorf("base=%v %s unit=%d, esperava %v %s unit=%d", base, unidade, unitario, c.base, c.unidadeBase, c.unitario)
				}
			}
			if n != 1 {
				t.Errorf("linhas = %d, esperava 1 (rascunho não entra)", n)
			}
		})
	}
}

// Banco corrompido não pode ser migrado (nem copiado como "antes-de-migrar"): o
// quick_check roda antes e nada é alterado.
func TestQuickCheckAntesDeMigrar(t *testing.T) {
	d, caminho := abrirNoFormato6(t)
	if _, err := d.C.Exec("CREATE TABLE lastro (x TEXT)"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 400; i++ {
		if _, err := d.C.Exec("INSERT INTO lastro VALUES (?)", fmt.Sprintf("%0200d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.C.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
	var raiz int
	if err := d.C.QueryRow("SELECT rootpage FROM sqlite_master WHERE name='lastro'").Scan(&raiz); err != nil {
		t.Fatal(err)
	}
	var tamPagina int
	if err := d.C.QueryRow("PRAGMA page_size").Scan(&tamPagina); err != nil {
		t.Fatal(err)
	}
	d.Fechar()
	pasta := filepath.Join(filepath.Dir(caminho), "backups")
	antes, _ := filepath.Glob(filepath.Join(pasta, "antes-de-migrar-*.db"))

	// Lixo na página-raiz da tabela: o cabeçalho (página 1, sqlite_master) fica intacto.
	f, err := os.OpenFile(caminho, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	lixo := make([]byte, tamPagina)
	for i := range lixo {
		lixo[i] = 0xA5
	}
	if _, err := f.WriteAt(lixo, int64(raiz-1)*int64(tamPagina)); err != nil {
		t.Fatal(err)
	}
	f.Close()

	d2, err := Abrir(caminho)
	if err == nil {
		d2.Fechar()
		t.Fatal("banco corrompido abriu sem erro")
	}
	if !strings.Contains(err.Error(), "banco corrompido") {
		t.Fatalf("erro = %v, esperava a mensagem de banco corrompido", err)
	}
	depois, _ := filepath.Glob(filepath.Join(pasta, "antes-de-migrar-*.db"))
	if len(depois) != len(antes) {
		t.Fatalf("backup antes-de-migrar criado para banco corrompido: %v", depois)
	}
	cabecalho := make([]byte, 64)
	f, err = os.Open(caminho)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.ReadAt(cabecalho, 0); err != nil {
		t.Fatal(err)
	}
	if versao := binary.BigEndian.Uint32(cabecalho[60:64]); versao != 6 {
		t.Fatalf("user_version = %d após recusa, esperava 6 (nada alterado)", versao)
	}
}

func TestBackupsSoParaODono(t *testing.T) {
	d, caminho := abrirNoFormato6(t)
	d.Fechar()
	pasta := filepath.Join(filepath.Dir(caminho), "backups")
	// Pasta pré-existente frouxa: Abrir precisa apertá-la, MkdirAll sozinho não aperta.
	if err := os.Chmod(pasta, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(caminho), 0755); err != nil {
		t.Fatal(err)
	}
	d2, err := Abrir(caminho)
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Fechar()
	for _, padrao := range []string{"antes-de-migrar-*.db", "periodico-*.db"} {
		arquivos, _ := filepath.Glob(filepath.Join(pasta, padrao))
		if len(arquivos) == 0 {
			t.Fatalf("nenhum backup %s", padrao)
		}
		for _, a := range arquivos {
			info, err := os.Stat(a)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0600 {
				t.Errorf("%s com permissão %o, esperava 600", filepath.Base(a), info.Mode().Perm())
			}
		}
	}
	for _, p := range []string{pasta, filepath.Dir(caminho)} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0700 {
			t.Errorf("pasta %s com permissão %o, esperava 700", p, info.Mode().Perm())
		}
	}
}
