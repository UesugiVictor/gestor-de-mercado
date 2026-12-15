package banco

import (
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
	if versao != 2 {
		t.Fatalf("user_version = %d, esperava 2", versao)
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