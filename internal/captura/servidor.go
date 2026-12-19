// Package captura recebe o HTML da consulta SEFAZ enviado pelo bookmarklet do navegador.
// O listener escuta EXCLUSIVAMENTE em 127.0.0.1; a autenticação é o header X-Gestor-Token
// (segredo do config.json). O desafio anti-bot da SEFAZ é sempre resolvido pelo humano.
package captura

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"gestor/internal/extracao"
)

// ReceptorFunc processa o HTML recebido e devolve o id da compra criada (rascunho).
type ReceptorFunc func(html, urlOrigem string) (compraID int64, aviso string, err error)

type Servidor struct {
	mu        sync.RWMutex
	token     string
	aoReceber ReceptorFunc
	srv       *http.Server
	porta     int
}

// Iniciar sobe o listener só em 127.0.0.1:<porta>. Porta ocupada devolve erro — quem
// chama registra o aviso sem derrubar o app.
func Iniciar(porta int, token string, aoReceber ReceptorFunc) (*Servidor, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", porta))
	if err != nil {
		return nil, fmt.Errorf("não consegui escutar em 127.0.0.1:%d (porta ocupada?): %w", porta, err)
	}
	s := &Servidor{token: token, aoReceber: aoReceber, porta: ln.Addr().(*net.TCPAddr).Port}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/captura", s.tratar) // qualquer outra rota: 404 do ServeMux
	s.srv = &http.Server{
		Handler: mux,
		// WriteTimeout folgado: a classificação por IA pode levar até 60s.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      75 * time.Second,
	}
	go func() { _ = s.srv.Serve(ln) }()
	return s, nil
}

// AtualizarToken troca o token aceito sem reiniciar o listener.
func (s *Servidor) AtualizarToken(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = token
}

// Porta devolve a porta real em que o listener está escutando.
func (s *Servidor) Porta() int { return s.porta }

// Fechar derruba o listener esperando as requisições em andamento até o ctx expirar.
func (s *Servidor) Fechar(ctx context.Context) error { return s.srv.Shutdown(ctx) }

type payloadCaptura struct {
	HTML string `json:"html"`
	URL  string `json:"url"`
}

func (s *Servidor) tokenValido(enviado string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if enviado == "" || s.token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(enviado), []byte(s.token)) == 1
}

func responderJSON(w http.ResponseWriter, status int, corpo any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(corpo)
}

func (s *Servidor) tratar(w http.ResponseWriter, r *http.Request) {
	// CORS + Private Network Access: o bookmarklet roda em página HTTPS *.gov.br e
	// chama http://127.0.0.1. A segurança real é o token, não a origem.
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Content-Type, X-Gestor-Token")
	h.Set("Access-Control-Allow-Private-Network", "true")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		responderJSON(w, http.StatusMethodNotAllowed, map[string]string{"erro": "use POST"})
		return
	}
	if !s.tokenValido(r.Header.Get("X-Gestor-Token")) {
		responderJSON(w, http.StatusUnauthorized, map[string]string{"erro": "token inválido"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	var p payloadCaptura
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		responderJSON(w, http.StatusBadRequest, map[string]string{"erro": "JSON inválido ou maior que 8 MB: " + err.Error()})
		return
	}
	if strings.TrimSpace(p.HTML) == "" {
		responderJSON(w, http.StatusBadRequest, map[string]string{"erro": "HTML vazio"})
		return
	}
	// URL fora de .gov.br é descartada, mas o HTML continua válido.
	if p.URL != "" && !extracao.URLConsultaPermitida(p.URL) {
		p.URL = ""
	}
	compraID, aviso, err := s.aoReceber(p.HTML, p.URL)
	if err != nil {
		responderJSON(w, http.StatusUnprocessableEntity, map[string]string{"erro": err.Error()})
		return
	}
	responderJSON(w, http.StatusOK, map[string]any{"ok": true, "compra_id": compraID, "aviso": aviso})
}
