package banco

import (
	"fmt"
	"os"
	"path/filepath"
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