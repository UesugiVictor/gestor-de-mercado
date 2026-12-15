package janelas

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNovoAppAbreComConfigCorrompido(t *testing.T) {
	pasta := t.TempDir()
	if err := os.WriteFile(filepath.Join(pasta, "config.json"), []byte(`{"provedor":`), 0600); err != nil {
		t.Fatal(err)
	}
	app, err := NovoApp(pasta, filepath.Join(pasta, "dados.db"), "teste")
	if err != nil {
		t.Fatalf("app trancou para fora com config corrompido: %v", err)
	}
	t.Cleanup(func() { app.db.Fechar() })
	if app.AvisoInicial() == "" {
		t.Fatal("abertura com config corrompido deveria deixar aviso visível")
	}
	if app.cfg.ChaveAPI != "" {
		t.Fatal("config corrompido não pode vazar chave parcial")
	}
}
