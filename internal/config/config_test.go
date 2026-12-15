package config

import (
	"bytes"
	"errors"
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

func TestSalvarAtomicoSemSobraDeTemp(t *testing.T) {
	pasta := t.TempDir()
	if err := Salvar(pasta, Padrao()); err != nil {
		t.Fatal(err)
	}
	entradas, err := os.ReadDir(pasta)
	if err != nil {
		t.Fatal(err)
	}
	if len(entradas) != 1 || entradas[0].Name() != "config.json" {
		t.Fatalf("sobrou arquivo na pasta: %v", entradas)
	}
	c, err := Carregar(pasta)
	if err != nil || c.Modelo != Padrao().Modelo {
		t.Fatalf("roundtrip falhou: %+v %v", c, err)
	}
}

func TestCarregarCorrompidoPreservaCopiaEAbreComPadroes(t *testing.T) {
	pasta := t.TempDir()
	caminho := filepath.Join(pasta, "config.json")
	truncado := []byte(`{"provedor": "gemini", "chave_api": "chave-velha"`)
	if err := os.WriteFile(caminho, truncado, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Carregar(pasta)
	var cor *ErrConfigCorrompido
	if !errors.As(err, &cor) {
		t.Fatalf("esperava ErrConfigCorrompido, veio %v", err)
	}
	if c.ChaveAPI != "" || c.OrcamentoMensalUSD != 2.0 {
		t.Fatalf("não voltou aos padrões: %+v", c)
	}
	dados, err := os.ReadFile(cor.Backup)
	if err != nil || !bytes.Equal(dados, truncado) {
		t.Fatalf("cópia .bak não preservou os bytes: %v", err)
	}
	if _, err := os.Stat(caminho); !os.IsNotExist(err) {
		t.Fatalf("config.json corrompido deveria ter saído do caminho: %v", err)
	}
	// O app segue vivo: salvar recria o config e a próxima abertura é limpa.
	if err := Salvar(pasta, c); err != nil {
		t.Fatal(err)
	}
	if _, err := Carregar(pasta); err != nil {
		t.Fatalf("abertura seguinte falhou: %v", err)
	}
}
