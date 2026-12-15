package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSalvarSempre0600(t *testing.T) {
	pasta := t.TempDir()
	// Simula um config.json pré-existente com permissão frouxa.
	caminho := filepath.Join(pasta, "config.json")
	if err := os.WriteFile(caminho, []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Salvar(pasta, Config{Provedor: "gemini", ChaveAPI: "chave-secreta"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(caminho)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("permissão = %o, esperava 600", info.Mode().Perm())
	}
	c, err := Carregar(pasta)
	if err != nil || c.ChaveAPI != "chave-secreta" {
		t.Fatalf("roundtrip falhou: %+v %v", c, err)
	}
}