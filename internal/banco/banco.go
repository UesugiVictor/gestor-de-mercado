// Package banco cuida do SQLite: abre o arquivo, aplica as migrations embutidas e guarda o
// formato em PRAGMA user_version. O dinheiro é sempre em centavos inteiros.
package banco

import (
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migracoes
var arquivosDeMigracao embed.FS

type DB struct {
	Path string
	C    *sql.DB
}

// Abrir abre (ou cria) o banco e aplica as migrations que faltam, numa transação.
func Abrir(caminho string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(caminho), 0700); err != nil {
		return nil, err
	}
	// MkdirAll não corrige a permissão de uma pasta que já existia. Best-effort: a pasta
	// pode ser escolhida pelo usuário e não ser dele.
	_ = os.Chmod(filepath.Dir(caminho), 0700)
	c, err := sql.Open("sqlite", caminho)
	if err != nil {
		return nil, err
	}
	// Uma conexão só: app local, escritas serializadas, sem SQLITE_BUSY.
	c.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 5000",
	} {
		if _, err := c.Exec(pragma); err != nil {
			c.Close()
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}
	// Integridade antes de migrar: migration (e o backup que a precede) sobre um banco
	// corrompido espalharia o estrago; melhor parar e pedir a restauração.
	var integridade string
	if err := c.QueryRow("PRAGMA quick_check").Scan(&integridade); err != nil {
		c.Close()
		return nil, err
	}
	if integridade != "ok" {
		c.Close()
		return nil, fmt.Errorf("banco corrompido (quick_check: %s); restaure uma cópia de backups/", integridade)
	}
	d := &DB{Path: caminho, C: c}
	if err := d.migrar(); err != nil {
		c.Close()
		return nil, err
	}
	// Best-effort: falha de backup não pode trancar o app.
	_ = d.backupPeriodico()
	// O banco guarda dados de compras: só o dono do computador lê.
	if err := os.Chmod(caminho, 0600); err != nil {
		c.Close()
		return nil, err
	}
	return d, nil
}

func (d *DB) Fechar() error { return d.C.Close() }

// CopiarPara gera uma cópia consistente do banco (VACUUM INTO), segura mesmo com o app em uso
// e WAL ativo. A cópia não leva a chave de API (que vive em config.json, fora do banco).
func (d *DB) CopiarPara(destino string) error {
	if err := os.MkdirAll(filepath.Dir(destino), 0700); err != nil {
		return err
	}
	// VACUUM INTO recusa destino existente; quem chama já confirmou a sobrescrita.
	if err := os.Remove(destino); err != nil && !os.IsNotExist(err) {
		return err
	}
	if _, err := d.C.Exec("VACUUM INTO ?", destino); err != nil {
		return err
	}
	return os.Chmod(destino, 0600)
}

func passos() ([]string, error) {
	nomes, err := fs.Glob(arquivosDeMigracao, "migracoes/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(nomes)
	for i, nome := range nomes {
		if !strings.HasPrefix(filepath.Base(nome), fmt.Sprintf("%03d_", i+1)) {
			return nil, fmt.Errorf("migrations fora de ordem: esperava %03d_, achei %s", i+1, filepath.Base(nome))
		}
	}
	return nomes, nil
}

func (d *DB) migrar() error {
	nomes, err := passos()
	if err != nil {
		return err
	}
	var atual int
	if err := d.C.QueryRow("PRAGMA user_version").Scan(&atual); err != nil {
		return err
	}
	if atual > len(nomes) {
		return fmt.Errorf("este banco foi criado por uma versão mais nova (formato %d; esta versão conhece até %d); nada foi alterado", atual, len(nomes))
	}
	if atual == len(nomes) {
		return nil
	}
	var tabelas int
	if err := d.C.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table'").Scan(&tabelas); err != nil {
		return err
	}
	if tabelas > 0 {
		if err := d.backupAntesDeMigrar(); err != nil {
			return fmt.Errorf("backup antes de migrar falhou: %w; nada foi alterado", err)
		}
	}
	tx, err := d.C.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i := atual; i < len(nomes); i++ {
		conteudo, err := fs.ReadFile(arquivosDeMigracao, nomes[i])
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(conteudo)); err != nil {
			return fmt.Errorf("migration %s falhou: %w; nada foi alterado", filepath.Base(nomes[i]), err)
		}
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(nomes))); err != nil {
		return err
	}
	return tx.Commit()
}

// pastaDeBackups cria (ou corrige) a pasta de backups com 0700: as cópias têm as compras
// do usuário, e MkdirAll não muda a permissão de uma pasta que já existia.
func (d *DB) pastaDeBackups() (string, error) {
	pasta := filepath.Join(filepath.Dir(d.Path), "backups")
	if err := os.MkdirAll(pasta, 0700); err != nil {
		return "", err
	}
	if err := os.Chmod(pasta, 0700); err != nil {
		return "", err
	}
	return pasta, nil
}

// copiaPrivada grava uma cópia consistente (VACUUM INTO, seguro com WAL ativo) legível só
// pelo dono: VACUUM INTO cria o arquivo com a umask (em geral 0644).
func (d *DB) copiaPrivada(destino string) error {
	if _, err := d.C.Exec("VACUUM INTO ?", destino); err != nil {
		return err
	}
	return os.Chmod(destino, 0600)
}

func (d *DB) backupAntesDeMigrar() error {
	pasta, err := d.pastaDeBackups()
	if err != nil {
		return err
	}
	destino := filepath.Join(pasta, fmt.Sprintf("antes-de-migrar-%s.db", time.Now().Format("2006-01-02-150405")))
	return d.copiaPrivada(destino)
}

// backupPeriodico guarda uma cópia semanal (VACUUM INTO) e mantém as 4 mais recentes:
// migrations não são o único risco aos dados do usuário.
func (d *DB) backupPeriodico() error {
	pasta, err := d.pastaDeBackups()
	if err != nil {
		return err
	}
	antigos, err := filepath.Glob(filepath.Join(pasta, "periodico-*.db"))
	if err != nil {
		return err
	}
	sort.Strings(antigos)
	if len(antigos) > 0 {
		if info, err := os.Stat(antigos[len(antigos)-1]); err == nil && time.Since(info.ModTime()) < 7*24*time.Hour {
			return nil
		}
	}
	destino := filepath.Join(pasta, fmt.Sprintf("periodico-%s.db", time.Now().Format("2006-01-02-150405")))
	if err := d.copiaPrivada(destino); err != nil {
		return err
	}
	antigos = append(antigos, destino)
	if len(antigos) > 4 {
		for _, velho := range antigos[:len(antigos)-4] {
			_ = os.Remove(velho)
		}
	}
	return nil
}
