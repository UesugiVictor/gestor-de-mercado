package banco

import (
	"os"
	"path/filepath"
	"testing"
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
	if versao != 3 {
		t.Fatalf("user_version = %d, esperava 3", versao)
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